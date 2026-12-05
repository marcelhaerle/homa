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

func TestCheckRetentionSettingsDefaultsUpdateAndValidation(t *testing.T) {
	env := newChecksTestEnv(t)

	// Defaults: 48 hours raw, 90 days rollups, rollups enabled.
	rec := env.doJSON(t, http.MethodGet, "/api/v1/checks/retention", nil, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get retention defaults: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var defaults checks.RetentionSettings
	if err := json.Unmarshal(rec.Body.Bytes(), &defaults); err != nil {
		t.Fatalf("decode retention defaults: %v", err)
	}
	if defaults.RawRetentionHours != 48 || defaults.RollupRetentionDays != 90 || !defaults.RollupsEnabled {
		t.Fatalf("expected defaults (48h, 90d, enabled=true), got %+v", defaults)
	}

	// Update settings via PATCH.
	rec = env.doJSON(t, http.MethodPatch, "/api/v1/checks/retention", map[string]any{
		"raw_retention_hours":   24,
		"rollup_retention_days": 30,
		"rollups_enabled":       false,
	}, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("update retention settings: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var updated checks.RetentionSettings
	if err := json.Unmarshal(rec.Body.Bytes(), &updated); err != nil {
		t.Fatalf("decode updated retention: %v", err)
	}
	if updated.RawRetentionHours != 24 || updated.RollupRetentionDays != 30 || updated.RollupsEnabled {
		t.Fatalf("expected updated (24h, 30d, enabled=false), got %+v", updated)
	}

	// Verify persistence on subsequent GET.
	rec = env.doJSON(t, http.MethodGet, "/api/v1/checks/retention", nil, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("re-read retention settings: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var reread checks.RetentionSettings
	if err := json.Unmarshal(rec.Body.Bytes(), &reread); err != nil {
		t.Fatalf("decode reread retention: %v", err)
	}
	if reread.RawRetentionHours != 24 || reread.RollupRetentionDays != 30 || reread.RollupsEnabled {
		t.Fatalf("expected persisted (24h, 30d, enabled=false), got %+v", reread)
	}

	// Validation rejects non-positive raw_retention_hours or rollup_retention_days.
	rec = env.doJSON(t, http.MethodPatch, "/api/v1/checks/retention", map[string]any{
		"raw_retention_hours": 0,
	}, env.cookie, "")
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for raw_retention_hours=0, got %d: %s", rec.Code, rec.Body.String())
	}

	rec = env.doJSON(t, http.MethodPatch, "/api/v1/checks/retention", map[string]any{
		"rollup_retention_days": 0,
	}, env.cookie, "")
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for rollup_retention_days=0, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestCheckRollupAndPruningPreservesHealthAndTransitions(t *testing.T) {
	env := newChecksTestEnv(t)

	var shouldFail atomic.Bool
	targetSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if shouldFail.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer targetSrv.Close()

	// Create a Check with thresholds=1 so transitions occur immediately.
	rec := env.doJSON(t, http.MethodPost, "/api/v1/checks", map[string]any{
		"name":              "Retention API",
		"type":              "http",
		"target":            targetSrv.URL,
		"interval_seconds":  60,
		"failure_threshold": 1,
		"success_threshold": 1,
	}, env.cookie, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("create check: expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var chk checks.Check
	if err := json.Unmarshal(rec.Body.Bytes(), &chk); err != nil {
		t.Fatalf("decode check: %v", err)
	}

	// Run 2 passing probes and 1 failing probe in the same hour.
	for i := 0; i < 2; i++ {
		rec = env.doJSON(t, http.MethodPost, "/api/v1/checks/"+chk.ID+"/run", nil, env.cookie, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("passing run %d: expected 200, got %d: %s", i, rec.Code, rec.Body.String())
		}
		env.clock.Advance(2 * time.Minute)
	}
	shouldFail.Store(true)
	rec = env.doJSON(t, http.MethodPost, "/api/v1/checks/"+chk.ID+"/run", nil, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("failing run: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	// Advance 50 hours (past default 48h raw retention, within 90d rollup retention).
	env.clock.Advance(50 * time.Hour)

	rec = env.doJSON(t, http.MethodPost, "/api/v1/checks/retention/run", nil, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("run retention maintenance: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var runRes checks.RetentionRunResult
	if err := json.Unmarshal(rec.Body.Bytes(), &runRes); err != nil {
		t.Fatalf("decode retention run result: %v", err)
	}
	if runRes.RolledUpBuckets != 1 {
		t.Fatalf("expected 1 rolled_up_bucket, got %+v", runRes)
	}
	if runRes.PrunedRawResults != 3 {
		t.Fatalf("expected 3 pruned_raw_results, got %+v", runRes)
	}
	if runRes.PrunedRollups != 0 {
		t.Fatalf("expected 0 pruned_rollups, got %+v", runRes)
	}

	// Raw results are pruned.
	rec = env.doJSON(t, http.MethodGet, "/api/v1/checks/"+chk.ID+"/results", nil, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list results after prune: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var results checks.CheckResultListResult
	if err := json.Unmarshal(rec.Body.Bytes(), &results); err != nil {
		t.Fatalf("decode results: %v", err)
	}
	if results.Total != 0 {
		t.Fatalf("expected 0 raw results after prune, got %d", results.Total)
	}

	// Health state and transitions are NEVER pruned.
	rec = env.doJSON(t, http.MethodGet, "/api/v1/checks/"+chk.ID, nil, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get check after prune: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var afterPrune checks.Check
	if err := json.Unmarshal(rec.Body.Bytes(), &afterPrune); err != nil {
		t.Fatalf("decode check after prune: %v", err)
	}
	if afterPrune.Health != checks.HealthUnhealthy {
		t.Fatalf("expected health=unhealthy preserved after prune, got %q", afterPrune.Health)
	}

	rec = env.doJSON(t, http.MethodGet, "/api/v1/checks/"+chk.ID+"/history", nil, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get history after prune: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var hist checks.CheckHistoryResult
	if err := json.Unmarshal(rec.Body.Bytes(), &hist); err != nil {
		t.Fatalf("decode history: %v", err)
	}
	if len(hist.Transitions) != 2 {
		t.Fatalf("expected 2 preserved transitions (unknown->healthy, healthy->unhealthy), got %d", len(hist.Transitions))
	}

	// Advance 91 days past rollup retention -> rollup is pruned, transitions still kept.
	env.clock.Advance(91 * 24 * time.Hour)
	rec = env.doJSON(t, http.MethodPost, "/api/v1/checks/retention/run", nil, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("run rollup expiry maintenance: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &runRes); err != nil {
		t.Fatalf("decode second retention run result: %v", err)
	}
	if runRes.PrunedRollups != 1 {
		t.Fatalf("expected 1 pruned_rollup after 91 days, got %+v", runRes)
	}

	rec = env.doJSON(t, http.MethodGet, "/api/v1/checks/"+chk.ID+"/history", nil, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get history after rollup prune: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &hist); err != nil {
		t.Fatalf("decode history after rollup prune: %v", err)
	}
	if len(hist.Transitions) != 2 {
		t.Fatalf("expected transitions never pruned, got %d", len(hist.Transitions))
	}

	// Disable rollups and shorten raw retention to 1 hour; new raw result is pruned without creating a rollup.
	rec = env.doJSON(t, http.MethodPatch, "/api/v1/checks/retention", map[string]any{
		"raw_retention_hours": 1,
		"rollups_enabled":     false,
	}, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("disable rollups: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	shouldFail.Store(false)
	rec = env.doJSON(t, http.MethodPost, "/api/v1/checks/"+chk.ID+"/run", nil, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("run with rollups disabled: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	env.clock.Advance(2 * time.Hour)

	rec = env.doJSON(t, http.MethodPost, "/api/v1/checks/retention/run", nil, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("run maintenance with rollups disabled: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &runRes); err != nil {
		t.Fatalf("decode disabled-rollup run result: %v", err)
	}
	if runRes.RolledUpBuckets != 0 || runRes.PrunedRawResults != 1 {
		t.Fatalf("expected 0 rollups and 1 pruned raw result when rollups disabled, got %+v", runRes)
	}
}

func TestCheckMetricsUptimeAcrossRawAndRollupsAndSparkline(t *testing.T) {
	env := newChecksTestEnv(t)

	var shouldFail atomic.Bool
	targetSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if shouldFail.Load() {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer targetSrv.Close()

	rec := env.doJSON(t, http.MethodPost, "/api/v1/checks", map[string]any{
		"name":             "Core Web",
		"type":             "http",
		"target":           targetSrv.URL,
		"interval_seconds": 60,
	}, env.cookie, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("create check: expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var chk checks.Check
	if err := json.Unmarshal(rec.Body.Bytes(), &chk); err != nil {
		t.Fatalf("decode check: %v", err)
	}

	runProbe := func(fail bool) {
		t.Helper()
		shouldFail.Store(fail)
		r := env.doJSON(t, http.MethodPost, "/api/v1/checks/"+chk.ID+"/run", nil, env.cookie, "")
		if r.Code != http.StatusOK {
			t.Fatalf("run probe (fail=%v): expected 200, got %d: %s", fail, r.Code, r.Body.String())
		}
	}

	// T = 0 (will become 20 days ago): 2 pass, 2 fail -> 50%
	runProbe(false)
	env.clock.Advance(2 * time.Minute)
	runProbe(false)
	env.clock.Advance(2 * time.Minute)
	runProbe(true)
	env.clock.Advance(2 * time.Minute)
	runProbe(true)

	// Advance 16 days (will become 4 days ago): 3 pass, 1 fail -> 75%
	env.clock.Advance(16 * 24 * time.Hour)
	runProbe(false)
	env.clock.Advance(2 * time.Minute)
	runProbe(false)
	env.clock.Advance(2 * time.Minute)
	runProbe(false)
	env.clock.Advance(2 * time.Minute)
	runProbe(true)

	// Advance 4 days to "now" and run retention maintenance so both older periods are rolled up & pruned.
	env.clock.Advance(4 * 24 * time.Hour)
	rec = env.doJSON(t, http.MethodPost, "/api/v1/checks/retention/run", nil, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("retention run: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var maint checks.RetentionRunResult
	if err := json.Unmarshal(rec.Body.Bytes(), &maint); err != nil {
		t.Fatalf("decode maint: %v", err)
	}
	if maint.RolledUpBuckets != 2 || maint.PrunedRawResults != 8 {
		t.Fatalf("expected 2 rolled-up buckets and 8 pruned raw results, got %+v", maint)
	}

	// Now (within 24h raw retention): 4 pass, 0 fail -> 100%
	for i := 0; i < 4; i++ {
		runProbe(false)
		env.clock.Advance(1 * time.Minute)
	}

	// Query 30d metrics endpoint.
	rec = env.doJSON(t, http.MethodGet, "/api/v1/checks/"+chk.ID+"/metrics?window=30d", nil, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get metrics: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var metrics checks.CheckMetrics
	if err := json.Unmarshal(rec.Body.Bytes(), &metrics); err != nil {
		t.Fatalf("decode metrics: %v", err)
	}

	if metrics.Uptime24h.UptimePercent == nil || *metrics.Uptime24h.UptimePercent != 100.0 || metrics.Uptime24h.TotalCount != 4 {
		t.Fatalf("expected 24h uptime 100%% (4/4), got %+v", metrics.Uptime24h)
	}
	if metrics.Uptime7d.UptimePercent == nil || *metrics.Uptime7d.UptimePercent != 87.5 || metrics.Uptime7d.TotalCount != 8 {
		t.Fatalf("expected 7d uptime 87.5%% (7/8), got %+v", metrics.Uptime7d)
	}
	if metrics.Uptime30d.UptimePercent == nil || *metrics.Uptime30d.UptimePercent != 75.0 || metrics.Uptime30d.TotalCount != 12 {
		t.Fatalf("expected 30d uptime 75.0%% (9/12), got %+v", metrics.Uptime30d)
	}

	hasRollup := false
	hasRaw := false
	for i, pt := range metrics.LatencyPoints {
		if pt.Source == "rollup" {
			hasRollup = true
		}
		if pt.Source == "raw" {
			hasRaw = true
		}
		if i > 0 && pt.Timestamp.Before(metrics.LatencyPoints[i-1].Timestamp) {
			t.Fatalf("latency_points not sorted chronologically at index %d", i)
		}
	}
	if !hasRollup || !hasRaw {
		t.Fatalf("expected 30d latency_points to include both rollup and raw sources, got %+v", metrics.LatencyPoints)
	}

	// Verify Check list and detail include uptime summary and sparkline.
	rec = env.doJSON(t, http.MethodGet, "/api/v1/checks", nil, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list checks: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var listRes checks.CheckListResult
	if err := json.Unmarshal(rec.Body.Bytes(), &listRes); err != nil {
		t.Fatalf("decode list checks: %v", err)
	}
	if len(listRes.Items) != 1 {
		t.Fatalf("expected 1 check, got %d", len(listRes.Items))
	}
	listed := listRes.Items[0]
	if listed.Uptime == nil || listed.Uptime.Uptime24h == nil || *listed.Uptime.Uptime24h != 100.0 ||
		listed.Uptime.Uptime7d == nil || *listed.Uptime.Uptime7d != 87.5 ||
		listed.Uptime.Uptime30d == nil || *listed.Uptime.Uptime30d != 75.0 {
		t.Fatalf("expected uptime summary (100, 87.5, 75.0) on listed Check, got %+v", listed.Uptime)
	}
	if len(listed.Sparkline) == 0 {
		t.Fatalf("expected non-empty sparkline on listed Check")
	}
}

func TestCheckMetricsExcludesDowntimeAndPausedGapsFromUptime(t *testing.T) {
	env := newChecksTestEnv(t)

	var shouldFail atomic.Bool
	targetSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if shouldFail.Load() {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer targetSrv.Close()

	// Create two Checks: one with runs + gaps, one paused with 0 runs.
	rec := env.doJSON(t, http.MethodPost, "/api/v1/checks", map[string]any{
		"name":             "Gapped Service",
		"type":             "http",
		"target":           targetSrv.URL,
		"interval_seconds": 60,
	}, env.cookie, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("create check: expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var chk checks.Check
	if err := json.Unmarshal(rec.Body.Bytes(), &chk); err != nil {
		t.Fatalf("decode check: %v", err)
	}

	rec = env.doJSON(t, http.MethodPost, "/api/v1/checks", map[string]any{
		"name":             "Paused Only Check",
		"type":             "http",
		"target":           targetSrv.URL,
		"interval_seconds": 60,
		"enabled":          false,
	}, env.cookie, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("create paused check: expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var pausedOnly checks.Check
	if err := json.Unmarshal(rec.Body.Bytes(), &pausedOnly); err != nil {
		t.Fatalf("decode paused check: %v", err)
	}

	// Run 3 passing probes.
	for i := 0; i < 3; i++ {
		r := env.doJSON(t, http.MethodPost, "/api/v1/checks/"+chk.ID+"/run", nil, env.cookie, "")
		if r.Code != http.StatusOK {
			t.Fatalf("passing run %d: expected 200, got %d: %s", i, r.Code, r.Body.String())
		}
		env.clock.Advance(2 * time.Minute)
	}

	// Pause for 6 hours -> recorded as a paused gap.
	rec = env.doJSON(t, http.MethodPatch, "/api/v1/checks/"+chk.ID, map[string]any{
		"enabled": false,
	}, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("pause check: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	env.clock.Advance(6 * time.Hour)
	rec = env.doJSON(t, http.MethodPatch, "/api/v1/checks/"+chk.ID, map[string]any{
		"enabled": true,
	}, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("resume check: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	// Run 1 failing probe.
	shouldFail.Store(true)
	env.clock.Advance(1 * time.Minute)
	rec = env.doJSON(t, http.MethodPost, "/api/v1/checks/"+chk.ID+"/run", nil, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("failing run: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	// Simulate Homa downtime of 8 hours and restart -> recorded as a homa_downtime gap.
	env.checksSvc.Stop()
	env.clock.Advance(8 * time.Hour)
	restarted := openChecksTestEnv(t, env.dbPath, env.clock, false)
	restarted.cookie = env.cookie

	// Uptime must be 75.0% (3 passed / 4 observed runs), excluding both the 6h paused gap and 8h downtime gap.
	rec = restarted.doJSON(t, http.MethodGet, "/api/v1/checks/"+chk.ID+"/metrics?window=24h", nil, restarted.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get metrics after gaps: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var metrics checks.CheckMetrics
	if err := json.Unmarshal(rec.Body.Bytes(), &metrics); err != nil {
		t.Fatalf("decode metrics: %v", err)
	}
	if metrics.Uptime24h.UptimePercent == nil || *metrics.Uptime24h.UptimePercent != 75.0 {
		t.Fatalf("expected 75.0%% uptime excluding gaps, got %+v", metrics.Uptime24h)
	}
	if metrics.Uptime24h.TotalCount != 4 || metrics.Uptime24h.PassedCount != 3 || metrics.Uptime24h.FailedCount != 1 {
		t.Fatalf("expected 4 total (3 passed, 1 failed), got %+v", metrics.Uptime24h)
	}
	expectedMinGapSeconds := int64((6 + 8) * 3600)
	if metrics.Uptime24h.GapSeconds < expectedMinGapSeconds {
		t.Fatalf("expected at least %d excluded gap seconds (6h paused + 8h downtime), got %d", expectedMinGapSeconds, metrics.Uptime24h.GapSeconds)
	}

	// Check with only a paused gap (0 runs) reports nil uptime (no data), not 0% or 100%.
	rec = restarted.doJSON(t, http.MethodGet, "/api/v1/checks/"+pausedOnly.ID+"/metrics?window=24h", nil, restarted.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get paused-only metrics: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var pausedMetrics checks.CheckMetrics
	if err := json.Unmarshal(rec.Body.Bytes(), &pausedMetrics); err != nil {
		t.Fatalf("decode paused-only metrics: %v", err)
	}
	if pausedMetrics.Uptime24h.UptimePercent != nil {
		t.Fatalf("expected nil uptime when only gap exists, got %v", *pausedMetrics.Uptime24h.UptimePercent)
	}
	if pausedMetrics.Uptime24h.GapSeconds <= 0 {
		t.Fatalf("expected positive gap_seconds for active paused check, got %d", pausedMetrics.Uptime24h.GapSeconds)
	}
}
