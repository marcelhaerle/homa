package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"homa/internal/checks"
)

func TestCheckDisableShowsPausedSkipsRunAndAlertsAndRecordsGap(t *testing.T) {
	env := newChecksTestEnv(t)

	var hits atomic.Int32
	var shouldFail atomic.Bool
	targetSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if shouldFail.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer targetSrv.Close()

	// Subscribe to webhook alerts so we can verify no alerts are sent while paused.
	hookSrv, captured, mu := newCheckWebhookReceiver(t)
	rec := env.doJSON(t, http.MethodPost, "/api/v1/webhooks", map[string]any{
		"name":           "Pause Test Alerts",
		"url":            hookSrv.URL + "/hook",
		"payload_format": "generic_json",
		"events":         []string{"check.unhealthy", "check.recovered"},
	}, env.cookie, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("create webhook: expected 201, got %d: %s", rec.Code, rec.Body.String())
	}

	// Create a Check with failure_threshold=1 and run once to become Healthy.
	rec = env.doJSON(t, http.MethodPost, "/api/v1/checks", map[string]any{
		"name":              "Edge API",
		"type":              "http",
		"target":            targetSrv.URL,
		"interval_seconds":  60,
		"failure_threshold": 1,
		"success_threshold": 1,
	}, env.cookie, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("create check: expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var created checks.Check
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode check: %v", err)
	}

	rec = env.doJSON(t, http.MethodPost, "/api/v1/checks/"+created.ID+"/run", nil, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("initial run: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if hits.Load() != 1 {
		t.Fatalf("expected 1 probe hit before pause, got %d", hits.Load())
	}

	// Disable the Check at T1 and make target fail so any accidental run would alert.
	env.clock.Advance(2 * time.Minute)
	pauseStart := env.clock.Now()
	shouldFail.Store(true)

	rec = env.doJSON(t, http.MethodPatch, "/api/v1/checks/"+created.ID, map[string]any{
		"enabled": false,
	}, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("disable check: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var disabled checks.Check
	if err := json.Unmarshal(rec.Body.Bytes(), &disabled); err != nil {
		t.Fatalf("decode disabled check: %v", err)
	}
	if disabled.Enabled {
		t.Fatalf("expected enabled=false")
	}
	if disabled.Health != checks.HealthPaused {
		t.Fatalf("expected health=paused when disabled, got %q", disabled.Health)
	}

	// Filter by health=paused includes it.
	rec = env.doJSON(t, http.MethodGet, "/api/v1/checks?health=paused", nil, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list paused checks: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var pausedList checks.CheckListResult
	if err := json.Unmarshal(rec.Body.Bytes(), &pausedList); err != nil {
		t.Fatalf("decode paused list: %v", err)
	}
	if len(pausedList.Items) != 1 || pausedList.Items[0].ID != created.ID {
		t.Fatalf("expected disabled check in health=paused filter, got %+v", pausedList.Items)
	}

	// Attempting to run while disabled must not hit the target or send alerts.
	env.clock.Advance(5 * time.Minute)
	rec = env.doJSON(t, http.MethodPost, "/api/v1/checks/"+created.ID+"/run", nil, env.cookie, "")
	if rec.Code != http.StatusConflict {
		t.Fatalf("run while disabled: expected 409, got %d: %s", rec.Code, rec.Body.String())
	}
	if hits.Load() != 1 {
		t.Fatalf("expected disabled check not to probe target, got %d hits", hits.Load())
	}
	assertCapturedWebhookCount(t, mu, captured, 0, "disabled check must not send webhook alerts")

	// Re-enable after 20 minutes paused.
	env.clock.Advance(15 * time.Minute)
	pauseEnd := env.clock.Now()
	rec = env.doJSON(t, http.MethodPatch, "/api/v1/checks/"+created.ID, map[string]any{
		"enabled": true,
	}, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("re-enable check: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var resumed checks.Check
	if err := json.Unmarshal(rec.Body.Bytes(), &resumed); err != nil {
		t.Fatalf("decode resumed check: %v", err)
	}
	if !resumed.Enabled {
		t.Fatalf("expected enabled=true after resume")
	}
	if resumed.Health != checks.HealthHealthy {
		t.Fatalf("expected health=healthy after re-enabling, got %q", resumed.Health)
	}

	// Verify the paused period was recorded as a no-data gap.
	rec = env.doJSON(t, http.MethodGet, "/api/v1/checks/"+created.ID+"/history", nil, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get history: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var hist checks.CheckHistoryResult
	if err := json.Unmarshal(rec.Body.Bytes(), &hist); err != nil {
		t.Fatalf("decode history: %v", err)
	}
	if len(hist.Gaps) != 1 {
		t.Fatalf("expected 1 paused gap, got %d: %+v", len(hist.Gaps), hist.Gaps)
	}
	gap := hist.Gaps[0]
	if gap.Reason != checks.GapReasonPaused {
		t.Fatalf("expected gap reason=%q, got %q", checks.GapReasonPaused, gap.Reason)
	}
	if !gap.StartedAt.Equal(pauseStart) || !gap.EndedAt.Equal(pauseEnd) {
		t.Fatalf("expected gap [%s, %s], got [%s, %s]", pauseStart, pauseEnd, gap.StartedAt, gap.EndedAt)
	}
}

func TestCheckSnoozeAutoResumesOnExpiryAndRecordsGap(t *testing.T) {
	env := newChecksTestEnv(t)

	var hits atomic.Int32
	var shouldFail atomic.Bool
	targetSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if shouldFail.Load() {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer targetSrv.Close()

	hookSrv, captured, mu := newCheckWebhookReceiver(t)
	rec := env.doJSON(t, http.MethodPost, "/api/v1/webhooks", map[string]any{
		"name":           "Snooze Alerts",
		"url":            hookSrv.URL + "/hook",
		"payload_format": "generic_json",
		"events":         []string{"check.unhealthy", "check.recovered"},
	}, env.cookie, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("create webhook: expected 201, got %d: %s", rec.Code, rec.Body.String())
	}

	rec = env.doJSON(t, http.MethodPost, "/api/v1/checks", map[string]any{
		"name":              "Proxmox UI",
		"type":              "http",
		"target":            targetSrv.URL,
		"interval_seconds":  60,
		"failure_threshold": 1,
		"success_threshold": 1,
	}, env.cookie, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("create check: expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var created checks.Check
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode check: %v", err)
	}

	// Run once to become Healthy.
	rec = env.doJSON(t, http.MethodPost, "/api/v1/checks/"+created.ID+"/run", nil, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("initial run: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	// Snooze for 30 minutes.
	env.clock.Advance(1 * time.Minute)
	snoozeStart := env.clock.Now()
	snoozeUntil := snoozeStart.Add(30 * time.Minute)
	shouldFail.Store(true)

	rec = env.doJSON(t, http.MethodPatch, "/api/v1/checks/"+created.ID, map[string]any{
		"snooze_until": snoozeUntil.Format(time.RFC3339),
	}, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("snooze check: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var snoozed checks.Check
	if err := json.Unmarshal(rec.Body.Bytes(), &snoozed); err != nil {
		t.Fatalf("decode snoozed check: %v", err)
	}
	if !snoozed.Enabled {
		t.Fatalf("expected enabled=true while snoozed")
	}
	if snoozed.Health != checks.HealthPaused {
		t.Fatalf("expected health=paused while snoozed, got %q", snoozed.Health)
	}
	if snoozed.SnoozeUntil == nil || !snoozed.SnoozeUntil.Equal(snoozeUntil) {
		t.Fatalf("expected snooze_until=%s, got %v", snoozeUntil, snoozed.SnoozeUntil)
	}

	// Midway through snooze: Check must not run and must not alert.
	env.clock.Advance(10 * time.Minute)
	rec = env.doJSON(t, http.MethodPost, "/api/v1/checks/"+created.ID+"/run", nil, env.cookie, "")
	if rec.Code != http.StatusConflict {
		t.Fatalf("run while snoozed: expected 409, got %d: %s", rec.Code, rec.Body.String())
	}
	if hits.Load() != 1 {
		t.Fatalf("expected snoozed check not to probe target, got %d hits", hits.Load())
	}
	assertCapturedWebhookCount(t, mu, captured, 0, "snoozed check must not send webhook alerts")

	// Advance past snooze_until (35 minutes after snoozeStart).
	env.clock.Advance(25 * time.Minute)

	// GET automatically reconciles expiry and restores underlying Health without manual intervention.
	rec = env.doJSON(t, http.MethodGet, "/api/v1/checks/"+created.ID, nil, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get after snooze expiry: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var resumed checks.Check
	if err := json.Unmarshal(rec.Body.Bytes(), &resumed); err != nil {
		t.Fatalf("decode resumed check: %v", err)
	}
	if resumed.Health != checks.HealthHealthy {
		t.Fatalf("expected health=healthy after snooze expired, got %q", resumed.Health)
	}
	if resumed.SnoozeUntil != nil {
		t.Fatalf("expected snooze_until cleared after expiry, got %v", resumed.SnoozeUntil)
	}

	// Gap must be bounded by [snoozeStart, snoozeUntil] (not the later GET timestamp).
	rec = env.doJSON(t, http.MethodGet, "/api/v1/checks/"+created.ID+"/history", nil, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get history: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var hist checks.CheckHistoryResult
	if err := json.Unmarshal(rec.Body.Bytes(), &hist); err != nil {
		t.Fatalf("decode history: %v", err)
	}
	if len(hist.Gaps) != 1 {
		t.Fatalf("expected 1 paused gap after snooze expiry, got %d: %+v", len(hist.Gaps), hist.Gaps)
	}
	if hist.Gaps[0].Reason != checks.GapReasonPaused {
		t.Fatalf("expected gap reason=%q, got %q", checks.GapReasonPaused, hist.Gaps[0].Reason)
	}
	if !hist.Gaps[0].StartedAt.Equal(snoozeStart) || !hist.Gaps[0].EndedAt.Equal(snoozeUntil) {
		t.Fatalf("expected gap [%s, %s], got [%s, %s]", snoozeStart, snoozeUntil, hist.Gaps[0].StartedAt, hist.Gaps[0].EndedAt)
	}

	// Now that snooze expired, running the Check probes the failing target and fires check.unhealthy.
	rec = env.doJSON(t, http.MethodPost, "/api/v1/checks/"+created.ID+"/run", nil, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("run after snooze expiry: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if hits.Load() != 2 {
		t.Fatalf("expected 2 probe hits after snooze expiry, got %d", hits.Load())
	}
	deliveries := waitForCapturedWebhooks(t, mu, captured, 1)
	if len(deliveries) != 1 {
		t.Fatalf("expected 1 check.unhealthy delivery after snooze expiry, got %d", len(deliveries))
	}
}

func TestCheckSnoozeValidationAndEarlyClear(t *testing.T) {
	env := newChecksTestEnv(t)

	targetSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer targetSrv.Close()

	rec := env.doJSON(t, http.MethodPost, "/api/v1/checks", map[string]any{
		"name":             "NAS HTTP",
		"type":             "http",
		"target":           targetSrv.URL,
		"interval_seconds": 60,
	}, env.cookie, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("create check: expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var created checks.Check
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode check: %v", err)
	}

	// Past snooze_until must be rejected with 422.
	past := env.clock.Now().Add(-5 * time.Minute)
	rec = env.doJSON(t, http.MethodPatch, "/api/v1/checks/"+created.ID, map[string]any{
		"snooze_until": past.Format(time.RFC3339),
	}, env.cookie, "")
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("past snooze_until: expected 422, got %d: %s", rec.Code, rec.Body.String())
	}

	// Snooze for 1h, then clear early after 15m.
	snoozeStart := env.clock.Now()
	snoozeUntil := snoozeStart.Add(1 * time.Hour)
	rec = env.doJSON(t, http.MethodPatch, "/api/v1/checks/"+created.ID, map[string]any{
		"snooze_until": snoozeUntil.Format(time.RFC3339),
	}, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("snooze: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	env.clock.Advance(15 * time.Minute)
	clearTime := env.clock.Now()
	rec = env.doJSON(t, http.MethodPatch, "/api/v1/checks/"+created.ID, map[string]any{
		"clear_snooze": true,
	}, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("clear snooze: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var cleared checks.Check
	if err := json.Unmarshal(rec.Body.Bytes(), &cleared); err != nil {
		t.Fatalf("decode cleared check: %v", err)
	}
	if cleared.SnoozeUntil != nil {
		t.Fatalf("expected snooze_until nil after clear_snooze, got %v", cleared.SnoozeUntil)
	}
	if cleared.Health != checks.HealthUnknown {
		t.Fatalf("expected health=unknown after clearing snooze on unrun check, got %q", cleared.Health)
	}

	rec = env.doJSON(t, http.MethodGet, "/api/v1/checks/"+created.ID+"/history", nil, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get history: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var hist checks.CheckHistoryResult
	if err := json.Unmarshal(rec.Body.Bytes(), &hist); err != nil {
		t.Fatalf("decode history: %v", err)
	}
	if len(hist.Gaps) != 1 || !hist.Gaps[0].StartedAt.Equal(snoozeStart) || !hist.Gaps[0].EndedAt.Equal(clearTime) {
		t.Fatalf("expected 1 gap [%s, %s], got %+v", snoozeStart, clearTime, hist.Gaps)
	}
}

func TestBulkEntityChecksPauseSnoozeAndResume(t *testing.T) {
	env := newChecksTestEnv(t)

	targetSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer targetSrv.Close()

	createLinked := func(name, entityType, entityID string) checks.Check {
		t.Helper()
		rec := env.doJSON(t, http.MethodPost, "/api/v1/checks", map[string]any{
			"name":             name,
			"type":             "http",
			"target":           targetSrv.URL,
			"interval_seconds": 60,
			"entity_type":      entityType,
			"entity_id":        entityID,
		}, env.cookie, "")
		if rec.Code != http.StatusCreated {
			t.Fatalf("create linked check %s: expected 201, got %d: %s", name, rec.Code, rec.Body.String())
		}
		var chk checks.Check
		if err := json.Unmarshal(rec.Body.Bytes(), &chk); err != nil {
			t.Fatalf("decode check: %v", err)
		}
		rec = env.doJSON(t, http.MethodPost, "/api/v1/checks/"+chk.ID+"/run", nil, env.cookie, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("initial run %s: expected 200, got %d: %s", name, rec.Code, rec.Body.String())
		}
		return chk
	}

	c1 := createLinked("Node1 HTTP", "node", "node-alpha")
	c2 := createLinked("Node1 Admin", "node", "node-alpha")
	other := createLinked("Node2 HTTP", "node", "node-beta")

	// Bulk snooze requires snooze_until.
	rec := env.doJSON(t, http.MethodPost, "/api/v1/entities/node/node-alpha/checks/pause", map[string]any{
		"action": "snooze",
	}, env.cookie, "")
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("bulk snooze without snooze_until: expected 422, got %d: %s", rec.Code, rec.Body.String())
	}

	// Bulk snooze all Checks of node-alpha for 1 hour.
	env.clock.Advance(2 * time.Minute)
	pauseStart := env.clock.Now()
	snoozeUntil := pauseStart.Add(1 * time.Hour)

	rec = env.doJSON(t, http.MethodPost, "/api/v1/entities/node/node-alpha/checks/pause", map[string]any{
		"action":       "snooze",
		"snooze_until": snoozeUntil.Format(time.RFC3339),
	}, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("bulk snooze: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var snoozeRes checks.BulkEntityChecksPauseResult
	if err := json.Unmarshal(rec.Body.Bytes(), &snoozeRes); err != nil {
		t.Fatalf("decode bulk snooze result: %v", err)
	}
	if snoozeRes.Affected != 2 || len(snoozeRes.Items) != 2 {
		t.Fatalf("expected 2 affected checks, got %+v", snoozeRes)
	}
	for _, item := range snoozeRes.Items {
		if item.Health != checks.HealthPaused {
			t.Fatalf("expected paused health for %s, got %q", item.Name, item.Health)
		}
		if item.SnoozeUntil == nil || !item.SnoozeUntil.Equal(snoozeUntil) {
			t.Fatalf("expected snooze_until=%s for %s, got %v", snoozeUntil, item.Name, item.SnoozeUntil)
		}
	}

	// Unrelated Entity's Check must remain Healthy and runnable.
	rec = env.doJSON(t, http.MethodPost, "/api/v1/checks/"+other.ID+"/run", nil, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("other entity check should still run: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	// Transition from snoozed to indefinitely paused while already paused (continuous pause period).
	env.clock.Advance(10 * time.Minute)
	rec = env.doJSON(t, http.MethodPost, "/api/v1/entities/node/node-alpha/checks/pause", map[string]any{
		"action": "pause",
	}, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("bulk pause: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var pauseRes checks.BulkEntityChecksPauseResult
	if err := json.Unmarshal(rec.Body.Bytes(), &pauseRes); err != nil {
		t.Fatalf("decode bulk pause result: %v", err)
	}
	for _, item := range pauseRes.Items {
		if item.Enabled || item.Health != checks.HealthPaused {
			t.Fatalf("expected disabled+paused for %s, got enabled=%v health=%q", item.Name, item.Enabled, item.Health)
		}
	}

	// Resume all Checks on node-alpha 10 minutes later (20 minutes total paused).
	env.clock.Advance(10 * time.Minute)
	pauseEnd := env.clock.Now()
	rec = env.doJSON(t, http.MethodPost, "/api/v1/entities/node/node-alpha/checks/pause", map[string]any{
		"action": "resume",
	}, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("bulk resume: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var resumeRes checks.BulkEntityChecksPauseResult
	if err := json.Unmarshal(rec.Body.Bytes(), &resumeRes); err != nil {
		t.Fatalf("decode bulk resume result: %v", err)
	}
	for _, item := range resumeRes.Items {
		if !item.Enabled || item.Health != checks.HealthHealthy || item.SnoozeUntil != nil {
			t.Fatalf("expected active healthy check for %s after resume, got %+v", item.Name, item)
		}
	}

	// Both node-alpha Checks should have a single continuous paused gap [pauseStart, pauseEnd].
	for _, id := range []string{c1.ID, c2.ID} {
		rec = env.doJSON(t, http.MethodGet, "/api/v1/checks/"+id+"/history", nil, env.cookie, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("history %s: expected 200, got %d", id, rec.Code)
		}
		var hist checks.CheckHistoryResult
		if err := json.Unmarshal(rec.Body.Bytes(), &hist); err != nil {
			t.Fatalf("decode history: %v", err)
		}
		if len(hist.Gaps) != 1 {
			t.Fatalf("check %s: expected 1 continuous paused gap, got %d: %+v", id, len(hist.Gaps), hist.Gaps)
		}
		if hist.Gaps[0].Reason != checks.GapReasonPaused || !hist.Gaps[0].StartedAt.Equal(pauseStart) || !hist.Gaps[0].EndedAt.Equal(pauseEnd) {
			t.Fatalf("check %s: expected paused gap [%s, %s], got %+v", id, pauseStart, pauseEnd, hist.Gaps[0])
		}
	}

	// Filter list by entity_type + entity_id returns only node-alpha Checks.
	rec = env.doJSON(t, http.MethodGet, "/api/v1/checks?entity_type=node&entity_id=node-alpha", nil, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list by entity: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var filtered checks.CheckListResult
	if err := json.Unmarshal(rec.Body.Bytes(), &filtered); err != nil {
		t.Fatalf("decode filtered list: %v", err)
	}
	if filtered.Total != 2 {
		t.Fatalf("expected 2 checks for node-alpha, got %d", filtered.Total)
	}
}
