package api_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"homa/internal/checks"
	"homa/internal/webhooks"
)

type capturedCheckWebhook struct {
	Path    string
	Headers http.Header
	Body    []byte
}

func newCheckWebhookReceiver(t *testing.T) (*httptest.Server, *[]capturedCheckWebhook, *sync.Mutex) {
	t.Helper()
	var (
		mu       sync.Mutex
		captured []capturedCheckWebhook
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		captured = append(captured, capturedCheckWebhook{
			Path:    r.URL.Path,
			Headers: r.Header.Clone(),
			Body:    body,
		})
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	t.Cleanup(srv.Close)
	return srv, &captured, &mu
}

func waitForCapturedWebhooks(t *testing.T, mu *sync.Mutex, captured *[]capturedCheckWebhook, want int) []capturedCheckWebhook {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(*captured)
		if n >= want {
			out := make([]capturedCheckWebhook, n)
			copy(out, *captured)
			mu.Unlock()
			return out
		}
		mu.Unlock()
		time.Sleep(15 * time.Millisecond)
	}
	mu.Lock()
	got := len(*captured)
	mu.Unlock()
	t.Fatalf("timed out waiting for %d webhook deliveries, got %d", want, got)
	return nil
}

func assertCapturedWebhookCount(t *testing.T, mu *sync.Mutex, captured *[]capturedCheckWebhook, want int, msg string) {
	t.Helper()
	time.Sleep(100 * time.Millisecond)
	mu.Lock()
	got := len(*captured)
	mu.Unlock()
	if got != want {
		t.Fatalf("%s: expected %d deliveries, got %d", msg, want, got)
	}
}

func TestCheckWebhookSubscriptionSupportsCheckEvents(t *testing.T) {
	env := newChecksTestEnv(t)

	for _, format := range []string{
		webhooks.FormatGenericJSON,
		webhooks.FormatNtfy,
		webhooks.FormatDiscord,
		webhooks.FormatGotify,
	} {
		rec := env.doJSON(t, http.MethodPost, "/api/v1/webhooks", map[string]any{
			"name":           "Check Alerts " + format,
			"url":            "http://127.0.0.1:9999/" + format,
			"payload_format": format,
			"events":         []string{"check.unhealthy", "check.recovered"},
		}, env.cookie, "")
		if rec.Code != http.StatusCreated {
			t.Fatalf("expected 201 creating %s webhook for check events, got %d: %s", format, rec.Code, rec.Body.String())
		}
		var created webhooks.Webhook
		if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
			t.Fatalf("decode webhook: %v", err)
		}
		if len(created.Events) != 2 || created.Events[0] != "check.unhealthy" || created.Events[1] != "check.recovered" {
			t.Fatalf("unexpected subscribed events for %s: %+v", format, created.Events)
		}
	}
}

func TestCheckWebhookThresholdFiringAndPayloads(t *testing.T) {
	env := newChecksTestEnv(t)
	receiver, captured, mu := newCheckWebhookReceiver(t)

	// Subscribe 4 webhooks (all formats) to check.unhealthy and check.recovered.
	for _, tc := range []struct {
		name   string
		path   string
		format string
	}{
		{"Generic", "/generic", webhooks.FormatGenericJSON},
		{"Ntfy", "/ntfy", webhooks.FormatNtfy},
		{"Discord", "/discord", webhooks.FormatDiscord},
		{"Gotify", "/gotify", webhooks.FormatGotify},
	} {
		rec := env.doJSON(t, http.MethodPost, "/api/v1/webhooks", map[string]any{
			"name":           tc.name,
			"url":            receiver.URL + tc.path,
			"payload_format": tc.format,
			"events":         []string{"check.unhealthy", "check.recovered"},
		}, env.cookie, "")
		if rec.Code != http.StatusCreated {
			t.Fatalf("create %s webhook failed (%d): %s", tc.name, rec.Code, rec.Body.String())
		}
	}

	// Controllable loopback HTTP probe target.
	var probeStatus atomic.Int32
	probeStatus.Store(http.StatusOK)
	targetSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		code := int(probeStatus.Load())
		w.WriteHeader(code)
		if code == http.StatusOK {
			_, _ = w.Write([]byte("healthy-body"))
		} else {
			_, _ = w.Write([]byte("broken-body"))
		}
	}))
	t.Cleanup(targetSrv.Close)

	// Create Check with failure_threshold=3, success_threshold=2.
	createRec := env.doJSON(t, http.MethodPost, "/api/v1/checks", map[string]any{
		"name":              "Core API",
		"type":              "http",
		"target":            targetSrv.URL,
		"interval_seconds":  60,
		"failure_threshold": 3,
		"success_threshold": 2,
		"conditions": []map[string]any{
			{"field": "status", "operator": "eq", "value": "200"},
			{"field": "body", "operator": "contains", "value": "healthy-body"},
		},
	}, env.cookie, "")
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create check failed (%d): %s", createRec.Code, createRec.Body.String())
	}
	var chk checks.Check
	if err := json.Unmarshal(createRec.Body.Bytes(), &chk); err != nil {
		t.Fatalf("decode check: %v", err)
	}

	runNow := func() checks.RunCheckOutput {
		rec := env.doJSON(t, http.MethodPost, "/api/v1/checks/"+chk.ID+"/run", nil, env.cookie, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("run check failed (%d): %s", rec.Code, rec.Body.String())
		}
		var out checks.RunCheckOutput
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode run output: %v", err)
		}
		return out
	}

	// 1. Initial passing run (unknown -> healthy) must NOT fire check.recovered.
	runNow()
	assertCapturedWebhookCount(t, mu, captured, 0, "initial unknown->healthy run")

	// 2. Single and second failed runs must NOT fire check.unhealthy.
	probeStatus.Store(http.StatusServiceUnavailable)
	env.clock.Advance(1 * time.Minute)
	runNow()
	env.clock.Advance(1 * time.Minute)
	runNow()
	assertCapturedWebhookCount(t, mu, captured, 0, "before failure_threshold is crossed")

	// 3. Third failed run crosses failure_threshold=3 -> fires check.unhealthy to all 4 webhooks.
	env.clock.Advance(1 * time.Minute)
	out := runNow()
	if out.Check.Health != checks.HealthUnhealthy {
		t.Fatalf("expected unhealthy after 3 failures, got %s", out.Check.Health)
	}
	unhealthyDeliveries := waitForCapturedWebhooks(t, mu, captured, 4)

	byPath := make(map[string]capturedCheckWebhook)
	for _, d := range unhealthyDeliveries {
		byPath[d.Path] = d
		if d.Headers.Get("X-Homa-Event") != "check.unhealthy" {
			t.Fatalf("expected X-Homa-Event check.unhealthy on %s, got %q", d.Path, d.Headers.Get("X-Homa-Event"))
		}
	}

	// Verify generic_json payload includes Check and failing Conditions with observed values.
	var genPayload struct {
		Event   string         `json:"event"`
		Title   string         `json:"title"`
		Message string         `json:"message"`
		Data    map[string]any `json:"data"`
	}
	if err := json.Unmarshal(byPath["/generic"].Body, &genPayload); err != nil {
		t.Fatalf("decode generic_json payload: %v", err)
	}
	if genPayload.Event != "check.unhealthy" {
		t.Fatalf("unexpected generic event: %q", genPayload.Event)
	}
	checkMap, ok := genPayload.Data["check"].(map[string]any)
	if !ok || checkMap["id"] != chk.ID || checkMap["name"] != "Core API" {
		t.Fatalf("expected check metadata in generic payload, got %#v", genPayload.Data["check"])
	}
	failingConds, ok := genPayload.Data["failing_conditions"].([]any)
	if !ok || len(failingConds) != 2 {
		t.Fatalf("expected 2 failing_conditions in generic payload, got %#v", genPayload.Data["failing_conditions"])
	}
	firstCond, _ := failingConds[0].(map[string]any)
	if firstCond["field"] != "status" || firstCond["observed"] != "503" {
		t.Fatalf("expected status observed 503 in failing_conditions, got %#v", firstCond)
	}

	// Verify ntfy, discord, and gotify formats all carry diagnostic details.
	ntfyBody := string(byPath["/ntfy"].Body)
	if !strings.Contains(ntfyBody, "Core API") || !strings.Contains(ntfyBody, "503") {
		t.Fatalf("expected ntfy body to include check name and observed status 503, got %q", ntfyBody)
	}
	if !strings.Contains(byPath["/ntfy"].Headers.Get("Tags"), "check") {
		t.Fatalf("expected ntfy Tags to contain 'check', got %q", byPath["/ntfy"].Headers.Get("Tags"))
	}

	var discordPayload struct {
		Content string `json:"content"`
		Embeds  []struct {
			Title       string `json:"title"`
			Description string `json:"description"`
		} `json:"embeds"`
	}
	if err := json.Unmarshal(byPath["/discord"].Body, &discordPayload); err != nil {
		t.Fatalf("decode discord payload: %v", err)
	}
	if len(discordPayload.Embeds) != 1 || !strings.Contains(discordPayload.Embeds[0].Description, "503") {
		t.Fatalf("expected discord embed description with 503, got %+v", discordPayload)
	}

	var gotifyPayload struct {
		Title   string         `json:"title"`
		Message string         `json:"message"`
		Extras  map[string]any `json:"extras"`
	}
	if err := json.Unmarshal(byPath["/gotify"].Body, &gotifyPayload); err != nil {
		t.Fatalf("decode gotify payload: %v", err)
	}
	if !strings.Contains(gotifyPayload.Message, "Core API") || !strings.Contains(gotifyPayload.Message, "503") {
		t.Fatalf("expected gotify message with Core API and 503, got %+v", gotifyPayload)
	}

	// 4. Advance 5 minutes, 1st passing run (below success_threshold=2) -> no recovery webhook yet.
	probeStatus.Store(http.StatusOK)
	env.clock.Advance(4 * time.Minute)
	runNow()
	assertCapturedWebhookCount(t, mu, captured, 4, "before success_threshold is crossed")

	// 5. Advance 1 more minute (total downtime 5m), 2nd passing run crosses success_threshold -> fires check.recovered.
	env.clock.Advance(1 * time.Minute)
	recOut := runNow()
	if recOut.Check.Health != checks.HealthHealthy {
		t.Fatalf("expected healthy after 2 successes, got %s", recOut.Check.Health)
	}
	allDeliveries := waitForCapturedWebhooks(t, mu, captured, 8)
	recoveredByPath := make(map[string]capturedCheckWebhook)
	for _, d := range allDeliveries[4:] {
		recoveredByPath[d.Path] = d
		if d.Headers.Get("X-Homa-Event") != "check.recovered" {
			t.Fatalf("expected X-Homa-Event check.recovered on %s, got %q", d.Path, d.Headers.Get("X-Homa-Event"))
		}
	}

	var genRec struct {
		Event   string         `json:"event"`
		Message string         `json:"message"`
		Data    map[string]any `json:"data"`
	}
	if err := json.Unmarshal(recoveredByPath["/generic"].Body, &genRec); err != nil {
		t.Fatalf("decode generic recovery payload: %v", err)
	}
	if genRec.Data["downtime_seconds"] != float64(300) {
		t.Fatalf("expected downtime_seconds=300, got %#v", genRec.Data["downtime_seconds"])
	}
	if genRec.Data["downtime"] != "5m0s" {
		t.Fatalf("expected downtime='5m0s', got %#v", genRec.Data["downtime"])
	}
	if !strings.Contains(string(recoveredByPath["/ntfy"].Body), "5m0s") {
		t.Fatalf("expected ntfy recovery body to mention downtime 5m0s, got %q", string(recoveredByPath["/ntfy"].Body))
	}
}

func TestCheckWebhookReminders(t *testing.T) {
	env := newChecksTestEnv(t)
	receiver, captured, mu := newCheckWebhookReceiver(t)

	rec := env.doJSON(t, http.MethodPost, "/api/v1/webhooks", map[string]any{
		"name":           "Reminder Hook",
		"url":            receiver.URL + "/hook",
		"payload_format": webhooks.FormatGenericJSON,
		"events":         []string{"check.unhealthy", "check.recovered"},
	}, env.cookie, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("create webhook failed (%d): %s", rec.Code, rec.Body.String())
	}

	// Controllable HTTP target (starts failing).
	var targetStatus atomic.Int32
	targetStatus.Store(http.StatusInternalServerError)
	targetSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(int(targetStatus.Load()))
	}))
	t.Cleanup(targetSrv.Close)

	// Validation: reminder_interval_seconds below minimum (when non-zero) is rejected with 422.
	badRec := env.doJSON(t, http.MethodPost, "/api/v1/checks", map[string]any{
		"name":                      "Bad Reminder",
		"type":                      "http",
		"target":                    targetSrv.URL,
		"reminder_interval_seconds": 5,
	}, env.cookie, "")
	if badRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for reminder_interval_seconds=5, got %d: %s", badRec.Code, badRec.Body.String())
	}

	// 1. Check with reminders off by default (0) does NOT repeat check.unhealthy.
	offRec := env.doJSON(t, http.MethodPost, "/api/v1/checks", map[string]any{
		"name":              "No Reminders Check",
		"type":              "http",
		"target":            targetSrv.URL,
		"failure_threshold": 1,
	}, env.cookie, "")
	if offRec.Code != http.StatusCreated {
		t.Fatalf("create no-reminder check failed (%d): %s", offRec.Code, offRec.Body.String())
	}
	var offCheck checks.Check
	_ = json.Unmarshal(offRec.Body.Bytes(), &offCheck)
	if offCheck.ReminderIntervalSeconds != 0 {
		t.Fatalf("expected reminder_interval_seconds default 0, got %d", offCheck.ReminderIntervalSeconds)
	}

	// First failure flips to unhealthy -> 1 alert.
	env.doJSON(t, http.MethodPost, "/api/v1/checks/"+offCheck.ID+"/run", nil, env.cookie, "")
	waitForCapturedWebhooks(t, mu, captured, 1)

	// Subsequent failures hours later -> still 1 alert total.
	env.clock.Advance(2 * time.Hour)
	env.doJSON(t, http.MethodPost, "/api/v1/checks/"+offCheck.ID+"/run", nil, env.cookie, "")
	assertCapturedWebhookCount(t, mu, captured, 1, "no reminder when reminder_interval_seconds=0")

	// 2. Enable 5-minute reminder interval via PATCH.
	patchRec := env.doJSON(t, http.MethodPatch, "/api/v1/checks/"+offCheck.ID, map[string]any{
		"reminder_interval_seconds": 300,
	}, env.cookie, "")
	if patchRec.Code != http.StatusOK {
		t.Fatalf("patch reminder interval failed (%d): %s", patchRec.Code, patchRec.Body.String())
	}

	// Create a fresh Check with 5-minute reminder interval to test exact timing from initial alert.
	remRec := env.doJSON(t, http.MethodPost, "/api/v1/checks", map[string]any{
		"name":                      "Reminder Check",
		"type":                      "http",
		"target":                    targetSrv.URL,
		"failure_threshold":         2,
		"reminder_interval_seconds": 300,
	}, env.cookie, "")
	if remRec.Code != http.StatusCreated {
		t.Fatalf("create reminder check failed (%d): %s", remRec.Code, remRec.Body.String())
	}
	var remCheck checks.Check
	_ = json.Unmarshal(remRec.Body.Bytes(), &remCheck)

	// 2 failures -> initial unhealthy alert (total 2).
	env.doJSON(t, http.MethodPost, "/api/v1/checks/"+remCheck.ID+"/run", nil, env.cookie, "")
	env.clock.Advance(1 * time.Minute)
	env.doJSON(t, http.MethodPost, "/api/v1/checks/"+remCheck.ID+"/run", nil, env.cookie, "")
	deliveries := waitForCapturedWebhooks(t, mu, captured, 2)

	var initialPayload struct {
		Data map[string]any `json:"data"`
	}
	_ = json.Unmarshal(deliveries[1].Body, &initialPayload)
	if initialPayload.Data["is_reminder"] != false {
		t.Fatalf("expected initial alert is_reminder=false, got %#v", initialPayload.Data["is_reminder"])
	}

	// After 4 minutes (< 5m) -> no reminder yet.
	env.clock.Advance(4 * time.Minute)
	env.doJSON(t, http.MethodPost, "/api/v1/checks/"+remCheck.ID+"/run", nil, env.cookie, "")
	assertCapturedWebhookCount(t, mu, captured, 2, "no reminder before 5m interval")

	// After 1 more minute (total 5m) -> fires 1st reminder (total 3).
	env.clock.Advance(1 * time.Minute)
	env.doJSON(t, http.MethodPost, "/api/v1/checks/"+remCheck.ID+"/run", nil, env.cookie, "")
	deliveries = waitForCapturedWebhooks(t, mu, captured, 3)

	var reminderPayload struct {
		Event string         `json:"event"`
		Title string         `json:"title"`
		Data  map[string]any `json:"data"`
	}
	_ = json.Unmarshal(deliveries[2].Body, &reminderPayload)
	if reminderPayload.Event != "check.unhealthy" || reminderPayload.Data["is_reminder"] != true {
		t.Fatalf("expected reminder check.unhealthy with is_reminder=true, got %+v", reminderPayload)
	}
	if reminderPayload.Data["downtime_seconds"] != float64(300) {
		t.Fatalf("expected reminder downtime_seconds=300, got %#v", reminderPayload.Data["downtime_seconds"])
	}

	// 3. A passing run while still Unhealthy (success_threshold=2) must NOT fire an unhealthy reminder.
	targetStatus.Store(http.StatusOK)
	env.clock.Advance(6 * time.Minute)
	env.doJSON(t, http.MethodPost, "/api/v1/checks/"+remCheck.ID+"/run", nil, env.cookie, "")
	assertCapturedWebhookCount(t, mu, captured, 3, "passing run while unhealthy must not fire reminder")

	// 4. Disabled Check must NOT fire alerts even when manually run.
	disabledRec := env.doJSON(t, http.MethodPost, "/api/v1/checks", map[string]any{
		"name":              "Disabled Check",
		"type":              "http",
		"target":            targetSrv.URL,
		"failure_threshold": 1,
		"enabled":           false,
	}, env.cookie, "")
	var disabledCheck checks.Check
	_ = json.Unmarshal(disabledRec.Body.Bytes(), &disabledCheck)
	targetStatus.Store(http.StatusInternalServerError)
	env.doJSON(t, http.MethodPost, "/api/v1/checks/"+disabledCheck.ID+"/run", nil, env.cookie, "")
	assertCapturedWebhookCount(t, mu, captured, 3, "disabled check must not fire webhook alert")
}

func TestCheckWebhookRestartDoesNotRefireUnchangedState(t *testing.T) {
	dbPath := t.TempDir() + "/restart-webhooks.db"
	clock := newFakeClock(time.Date(2026, 12, 5, 14, 0, 0, 0, time.UTC))
	env1 := openChecksTestEnv(t, dbPath, clock, true)

	receiver, captured, mu := newCheckWebhookReceiver(t)

	rec := env1.doJSON(t, http.MethodPost, "/api/v1/webhooks", map[string]any{
		"name":           "Restart Hook",
		"url":            receiver.URL + "/hook",
		"payload_format": webhooks.FormatGenericJSON,
		"events":         []string{"check.unhealthy", "check.recovered"},
	}, env1.cookie, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("create webhook failed (%d): %s", rec.Code, rec.Body.String())
	}

	targetSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	t.Cleanup(targetSrv.Close)

	// Create two checks: one with reminders off, one with a 10-minute reminder interval.
	c1Rec := env1.doJSON(t, http.MethodPost, "/api/v1/checks", map[string]any{
		"name":              "Persistent Down Check",
		"type":              "http",
		"target":            targetSrv.URL,
		"failure_threshold": 2,
	}, env1.cookie, "")
	var c1 checks.Check
	_ = json.Unmarshal(c1Rec.Body.Bytes(), &c1)

	c2Rec := env1.doJSON(t, http.MethodPost, "/api/v1/checks", map[string]any{
		"name":                      "Persistent Reminder Check",
		"type":                      "http",
		"target":                    targetSrv.URL,
		"failure_threshold":         1,
		"reminder_interval_seconds": 600,
	}, env1.cookie, "")
	var c2 checks.Check
	_ = json.Unmarshal(c2Rec.Body.Bytes(), &c2)

	// Flip both to Unhealthy -> 2 alerts delivered.
	env1.doJSON(t, http.MethodPost, "/api/v1/checks/"+c1.ID+"/run", nil, env1.cookie, "")
	env1.doJSON(t, http.MethodPost, "/api/v1/checks/"+c1.ID+"/run", nil, env1.cookie, "")
	env1.doJSON(t, http.MethodPost, "/api/v1/checks/"+c2.ID+"/run", nil, env1.cookie, "")
	waitForCapturedWebhooks(t, mu, captured, 2)

	// Simulate Homa restart (stop services, close DB, reopen on same file 3 minutes later).
	env1.checksSvc.Stop()
	env1.webhooksSvc.Stop()
	_ = env1.conn.Close()

	clock.Advance(3 * time.Minute)
	env2 := openChecksTestEnv(t, dbPath, clock, false)
	// Login on the restarted server.
	loginRec := env2.doJSON(t, http.MethodPost, "/api/v1/auth/login", map[string]any{
		"email":    "admin@homelab.local",
		"password": "correct-horse-battery",
	}, nil, "")
	if loginRec.Code != http.StatusOK {
		t.Fatalf("login after restart failed (%d): %s", loginRec.Code, loginRec.Body.String())
	}
	for _, c := range loginRec.Result().Cookies() {
		if c.Name == "homa_session" {
			env2.cookie = c
		}
	}

	// Startup itself must NOT re-fire any alerts.
	assertCapturedWebhookCount(t, mu, captured, 2, "no re-fired alerts on restart")

	// Running both checks while still unhealthy (3m < 10m reminder) must NOT re-fire.
	env2.doJSON(t, http.MethodPost, "/api/v1/checks/"+c1.ID+"/run", nil, env2.cookie, "")
	env2.doJSON(t, http.MethodPost, "/api/v1/checks/"+c2.ID+"/run", nil, env2.cookie, "")
	assertCapturedWebhookCount(t, mu, captured, 2, "no re-fired alerts for unchanged state after restart")

	// Advancing to 10m total after initial alert fires the persisted reminder for c2 (but not c1).
	clock.Advance(7 * time.Minute)
	env2.doJSON(t, http.MethodPost, "/api/v1/checks/"+c1.ID+"/run", nil, env2.cookie, "")
	env2.doJSON(t, http.MethodPost, "/api/v1/checks/"+c2.ID+"/run", nil, env2.cookie, "")
	deliveries := waitForCapturedWebhooks(t, mu, captured, 3)

	var remPayload struct {
		Data map[string]any `json:"data"`
	}
	_ = json.Unmarshal(deliveries[2].Body, &remPayload)
	chkMap, _ := remPayload.Data["check"].(map[string]any)
	if chkMap["id"] != c2.ID || remPayload.Data["is_reminder"] != true {
		t.Fatalf("expected reminder for c2 only, got %#v", remPayload.Data)
	}
}
