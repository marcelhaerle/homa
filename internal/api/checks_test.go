package api_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"homa/internal/api"
	"homa/internal/auth"
	"homa/internal/automation"
	"homa/internal/checks"
	"homa/internal/db"
	"homa/internal/inventory"
	"homa/internal/jobs"
	"homa/internal/secrets"
	"homa/internal/system"
	"homa/internal/wiki"
)

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func newFakeClock(start time.Time) *fakeClock {
	return &fakeClock{now: start.UTC()}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

type checksTestEnv struct {
	handler   http.Handler
	conn      *sql.DB
	dbPath    string
	clock     *fakeClock
	checksSvc *checks.Service
	cookie    *http.Cookie
}

func newChecksTestEnv(t *testing.T) *checksTestEnv {
	t.Helper()

	dbPath := filepath.Join(t.TempDir(), "checks-test.db")
	clock := newFakeClock(time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC))

	env := openChecksTestEnv(t, dbPath, clock, true)
	return env
}

func openChecksTestEnv(t *testing.T, dbPath string, clock *fakeClock, bootstrap bool) *checksTestEnv {
	t.Helper()

	ctx := context.Background()
	conn, err := db.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() {
		_ = conn.Close()
	})

	sysSvc := system.NewService(db.NewSQLiteSystemRepository(conn), "0.1.0-test")
	authSvc := auth.NewService(db.NewSQLiteAuthRepository(conn))
	invRepo := db.NewSQLiteInventoryRepository(conn)
	invSvc := inventory.NewService(invRepo)
	autoRepo := db.NewSQLiteAutomationRepository(conn)
	autoSvc := automation.NewService(autoRepo, secrets.NewVault(""), automation.DefaultRegistry(nil))
	jobRepo := db.NewSQLiteJobRepository(conn)
	jobRunner := jobs.NewRunner(jobRepo, jobs.Options{WorkerCount: 1, SchedulerInterval: time.Hour})
	checkRepo := db.NewSQLiteCheckRepository(conn)
	checkResultRepo := db.NewSQLCheckResultRepository(conn)
	checkSvc := checks.NewService(checkRepo, checkResultRepo, checks.Options{
		Clock:  clock.Now,
		Jitter: func(time.Duration) time.Duration { return 0 },
	})
	if err := checkSvc.Start(ctx); err != nil {
		t.Fatalf("start check runner: %v", err)
	}
	t.Cleanup(func() {
		checkSvc.Stop()
	})

	wikiRepo := db.NewSQLiteWikiRepository(conn)
	wikiSvc := wiki.NewService(wikiRepo, wiki.WithMentionables(wiki.AllEntityMentionables(invRepo, autoRepo, checkRepo)...))

	handler := api.NewServer(api.Dependencies{
		System:     sysSvc,
		Auth:       authSvc,
		Inventory:  invSvc,
		Automation: autoSvc,
		Jobs:       jobRunner,
		Wiki:       wikiSvc,
		Checks:     checkSvc,
	}).Handler()

	env := &checksTestEnv{
		handler:   handler,
		conn:      conn,
		dbPath:    dbPath,
		clock:     clock,
		checksSvc: checkSvc,
	}

	if bootstrap {
		rec := env.doJSON(t, http.MethodPost, "/api/v1/auth/bootstrap", map[string]any{
			"email":        "admin@homelab.local",
			"display_name": "Admin",
			"password":     "correct-horse-battery",
		}, nil, "")
		if rec.Code != http.StatusCreated {
			t.Fatalf("bootstrap failed (%d): %s", rec.Code, rec.Body.String())
		}
		for _, c := range rec.Result().Cookies() {
			if c.Name == auth.SessionCookieName {
				env.cookie = c
			}
		}
		if env.cookie == nil {
			t.Fatalf("expected session cookie after bootstrap")
		}
	}

	return env
}

func (e *checksTestEnv) doJSON(t *testing.T, method, path string, body any, cookie *http.Cookie, bearer string) *httptest.ResponseRecorder {
	t.Helper()

	var reader *bytes.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal request body: %v", err)
		}
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}

	req := httptest.NewRequestWithContext(t.Context(), method, path, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}

	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, req)
	return rec
}

func TestChecksCRUDValidationSearchAndWikiMentions(t *testing.T) {
	t.Parallel()

	env := newChecksTestEnv(t)

	// Validation errors: bad target, interval < 10s, invalid condition, http_method on TCP.
	invalidCases := []struct {
		name string
		body map[string]any
	}{
		{
			name: "bad HTTP target",
			body: map[string]any{
				"name":   "Bad HTTP",
				"type":   "http",
				"target": "ftp://example.local",
			},
		},
		{
			name: "bad TCP target",
			body: map[string]any{
				"name":   "Bad TCP",
				"type":   "tcp",
				"target": "127.0.0.1",
			},
		},
		{
			name: "interval under 10s",
			body: map[string]any{
				"name":             "Too Fast",
				"type":             "http",
				"target":           "http://127.0.0.1:8080/health",
				"interval_seconds": 5,
			},
		},
		{
			name: "invalid condition field",
			body: map[string]any{
				"name":   "Bad Condition",
				"type":   "http",
				"target": "http://127.0.0.1:8080/health",
				"conditions": []map[string]any{
					{"field": "dns_answer", "operator": "eq", "value": "1.2.3.4"},
				},
			},
		},
		{
			name: "http_method on TCP check",
			body: map[string]any{
				"name":        "TCP With Method",
				"type":        "tcp",
				"target":      "127.0.0.1:5432",
				"http_method": "GET",
			},
		},
	}

	for _, tc := range invalidCases {
		rec := env.doJSON(t, http.MethodPost, "/api/v1/checks", tc.body, env.cookie, "")
		if rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: expected 422, got %d: %s", tc.name, rec.Code, rec.Body.String())
		}
	}

	// Create HTTP Check with defaults (should populate default status=2xx condition, interval=60, thresholds=3/2).
	createRec := env.doJSON(t, http.MethodPost, "/api/v1/checks", map[string]any{
		"name":   "Proxmox Web UI",
		"type":   "http",
		"target": "https://pve.homelab.local:8006/",
		"notes":  "Monitors the primary hypervisor UI.",
	}, env.cookie, "")
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create HTTP check failed (%d): %s", createRec.Code, createRec.Body.String())
	}
	var created checks.Check
	if err := json.Unmarshal(createRec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created check: %v", err)
	}
	if created.Health != checks.HealthUnknown {
		t.Errorf("expected initial health=unknown, got %q", created.Health)
	}
	if created.IntervalSeconds != 60 || created.FailureThreshold != 3 || created.SuccessThreshold != 2 {
		t.Errorf("unexpected defaults: interval=%d fail=%d succ=%d", created.IntervalSeconds, created.FailureThreshold, created.SuccessThreshold)
	}
	if created.HTTPMethod != "GET" {
		t.Errorf("expected default http_method=GET, got %q", created.HTTPMethod)
	}
	if len(created.Conditions) != 1 || created.Conditions[0].Field != "status" || created.Conditions[0].Value != "2xx" {
		t.Errorf("unexpected default HTTP conditions: %+v", created.Conditions)
	}
	if created.Notes != "Monitors the primary hypervisor UI." {
		t.Errorf("unexpected notes: %q", created.Notes)
	}

	// Edit Check via PATCH.
	patchRec := env.doJSON(t, http.MethodPatch, "/api/v1/checks/"+created.ID, map[string]any{
		"name":             "Proxmox Web UI Primary",
		"interval_seconds": 30,
		"notes":            "Updated runbook notes.",
	}, env.cookie, "")
	if patchRec.Code != http.StatusOK {
		t.Fatalf("patch check failed (%d): %s", patchRec.Code, patchRec.Body.String())
	}
	var patched checks.Check
	if err := json.Unmarshal(patchRec.Body.Bytes(), &patched); err != nil {
		t.Fatalf("decode patched check: %v", err)
	}
	if patched.Name != "Proxmox Web UI Primary" || patched.IntervalSeconds != 30 || patched.Notes != "Updated runbook notes." {
		t.Errorf("unexpected patched check: %+v", patched)
	}

	// Global search finds the Check.
	searchRec := env.doJSON(t, http.MethodGet, "/api/v1/search?q=Proxmox", nil, env.cookie, "")
	if searchRec.Code != http.StatusOK {
		t.Fatalf("search failed (%d): %s", searchRec.Code, searchRec.Body.String())
	}
	var searchRes inventory.GlobalSearchResult
	if err := json.Unmarshal(searchRec.Body.Bytes(), &searchRes); err != nil {
		t.Fatalf("decode search: %v", err)
	}
	if len(searchRes.Checks) != 1 || searchRes.Checks[0].ID != created.ID {
		t.Fatalf("expected Check in global search results, got %+v", searchRes.Checks)
	}

	// Wiki Mention autocomplete finds the Check and Wiki Page backlinks work.
	mentionSearchRec := env.doJSON(t, http.MethodGet, "/api/v1/wiki/mentions/autocomplete?q=Proxmox", nil, env.cookie, "")
	if mentionSearchRec.Code != http.StatusOK {
		t.Fatalf("mention search failed (%d): %s", mentionSearchRec.Code, mentionSearchRec.Body.String())
	}
	if !strings.Contains(mentionSearchRec.Body.String(), created.ID) {
		t.Fatalf("expected check ID %s in mention search response: %s", created.ID, mentionSearchRec.Body.String())
	}

	wikiCreateRec := env.doJSON(t, http.MethodPost, "/api/v1/wiki/pages", map[string]any{
		"title": "Hypervisor Runbook",
		"body":  "Check status via [[check:" + created.ID + "|Proxmox Web UI Primary]].",
	}, env.cookie, "")
	if wikiCreateRec.Code != http.StatusCreated {
		t.Fatalf("create wiki page failed (%d): %s", wikiCreateRec.Code, wikiCreateRec.Body.String())
	}

	backlinksRec := env.doJSON(t, http.MethodGet, "/api/v1/wiki/backlinks/check/"+created.ID, nil, env.cookie, "")
	if backlinksRec.Code != http.StatusOK {
		t.Fatalf("backlinks failed (%d): %s", backlinksRec.Code, backlinksRec.Body.String())
	}
	if !strings.Contains(backlinksRec.Body.String(), "Hypervisor Runbook") {
		t.Fatalf("expected backlink to Hypervisor Runbook, got: %s", backlinksRec.Body.String())
	}

	// Delete Check.
	delRec := env.doJSON(t, http.MethodDelete, "/api/v1/checks/"+created.ID, nil, env.cookie, "")
	if delRec.Code != http.StatusNoContent {
		t.Fatalf("delete check failed (%d): %s", delRec.Code, delRec.Body.String())
	}
	getDeletedRec := env.doJSON(t, http.MethodGet, "/api/v1/checks/"+created.ID, nil, env.cookie, "")
	if getDeletedRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for deleted check, got %d", getDeletedRec.Code)
	}
}

func TestHTTPAndTCPProbesConditionsAndRunnerIsolation(t *testing.T) {
	t.Parallel()

	env := newChecksTestEnv(t)

	// Start a real loopback HTTP listener whose response we control.
	var statusCode atomic.Int32
	statusCode.Store(http.StatusOK)
	var bodyText atomic.Value
	bodyText.Store(`{"status":"ready"}`)
	var lastMethod atomic.Value

	httpSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastMethod.Store(r.Method)
		w.WriteHeader(int(statusCode.Load()))
		_, _ = w.Write([]byte(bodyText.Load().(string)))
	}))
	t.Cleanup(httpSrv.Close)

	// Create HTTP Check with multiple Conditions (AND semantics): status == 200, body contains "ready", response_time_ms < 5000.
	createHTTPRec := env.doJSON(t, http.MethodPost, "/api/v1/checks", map[string]any{
		"name":        "Loopback API",
		"type":        "http",
		"target":      httpSrv.URL + "/healthz",
		"http_method": "POST",
		"conditions": []map[string]any{
			{"field": "status", "operator": "eq", "value": "200"},
			{"field": "body", "operator": "contains", "value": "ready"},
			{"field": "response_time_ms", "operator": "lt", "value": "5000"},
		},
	}, env.cookie, "")
	if createHTTPRec.Code != http.StatusCreated {
		t.Fatalf("create HTTP check failed (%d): %s", createHTTPRec.Code, createHTTPRec.Body.String())
	}
	var httpCheck checks.Check
	_ = json.Unmarshal(createHTTPRec.Body.Bytes(), &httpCheck)

	// Run now: all Conditions pass.
	run1 := env.doJSON(t, http.MethodPost, "/api/v1/checks/"+httpCheck.ID+"/run", nil, env.cookie, "")
	if run1.Code != http.StatusOK {
		t.Fatalf("run HTTP check failed (%d): %s", run1.Code, run1.Body.String())
	}
	var run1Out checks.RunCheckOutput
	_ = json.Unmarshal(run1.Body.Bytes(), &run1Out)
	if !run1Out.Result.Passed {
		t.Fatalf("expected HTTP check to pass, got %+v", run1Out.Result)
	}
	if gotMethod, _ := lastMethod.Load().(string); gotMethod != http.MethodPost {
		t.Errorf("expected HTTP POST, got %q", gotMethod)
	}
	if run1Out.Check.Health != checks.HealthHealthy {
		t.Errorf("expected health=healthy after first passing run, got %q", run1Out.Check.Health)
	}

	// Break body-contains while status stays 200 -> AND semantics must fail the run!
	bodyText.Store(`{"status":"degraded"}`)
	env.clock.Advance(10 * time.Second)
	run2 := env.doJSON(t, http.MethodPost, "/api/v1/checks/"+httpCheck.ID+"/run", nil, env.cookie, "")
	if run2.Code != http.StatusOK {
		t.Fatalf("run2 failed (%d): %s", run2.Code, run2.Body.String())
	}
	var run2Out checks.RunCheckOutput
	_ = json.Unmarshal(run2.Body.Bytes(), &run2Out)
	if run2Out.Result.Passed {
		t.Fatalf("expected HTTP check to fail when body condition fails")
	}

	// Start a real loopback TCP listener.
	var lc net.ListenConfig
	tcpLn, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen tcp: %v", err)
	}
	go func() {
		for {
			c, err := tcpLn.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()

	createTCPRec := env.doJSON(t, http.MethodPost, "/api/v1/checks", map[string]any{
		"name":   "Loopback TCP Port",
		"type":   "tcp",
		"target": tcpLn.Addr().String(),
	}, env.cookie, "")
	if createTCPRec.Code != http.StatusCreated {
		t.Fatalf("create TCP check failed (%d): %s", createTCPRec.Code, createTCPRec.Body.String())
	}
	var tcpCheck checks.Check
	_ = json.Unmarshal(createTCPRec.Body.Bytes(), &tcpCheck)

	// TCP run passes while listener is open.
	tcpRun1 := env.doJSON(t, http.MethodPost, "/api/v1/checks/"+tcpCheck.ID+"/run", nil, env.cookie, "")
	var tcpOut1 checks.RunCheckOutput
	_ = json.Unmarshal(tcpRun1.Body.Bytes(), &tcpOut1)
	if !tcpOut1.Result.Passed {
		t.Fatalf("expected TCP check to pass while listener is open: %+v", tcpOut1.Result)
	}

	// Close listener -> TCP run fails.
	_ = tcpLn.Close()
	env.clock.Advance(10 * time.Second)
	tcpRun2 := env.doJSON(t, http.MethodPost, "/api/v1/checks/"+tcpCheck.ID+"/run", nil, env.cookie, "")
	var tcpOut2 checks.RunCheckOutput
	_ = json.Unmarshal(tcpRun2.Body.Bytes(), &tcpOut2)
	if tcpOut2.Result.Passed {
		t.Fatalf("expected TCP check to fail after listener closed")
	}

	// Verify the check runner does NOT write to the job audit log.
	jobsRec := env.doJSON(t, http.MethodGet, "/api/v1/jobs", nil, env.cookie, "")
	if jobsRec.Code != http.StatusOK {
		t.Fatalf("list jobs failed (%d): %s", jobsRec.Code, jobsRec.Body.String())
	}
	var jobsList struct {
		Total int `json:"total"`
	}
	_ = json.Unmarshal(jobsRec.Body.Bytes(), &jobsList)
	if jobsList.Total != 0 {
		t.Errorf("expected check runner not to write to job audit log, got total=%d", jobsList.Total)
	}
}

func TestHealthThresholdTransitionsRestartRestorationAndDowntimeGap(t *testing.T) {
	t.Parallel()

	env := newChecksTestEnv(t)

	var ok atomic.Bool
	ok.Store(true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if ok.Load() {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	t.Cleanup(srv.Close)

	// Create Check with failure_threshold=3, success_threshold=2, interval=30s.
	createRec := env.doJSON(t, http.MethodPost, "/api/v1/checks", map[string]any{
		"name":              "Threshold Service",
		"type":              "http",
		"target":            srv.URL,
		"interval_seconds":  30,
		"failure_threshold": 3,
		"success_threshold": 2,
	}, env.cookie, "")
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create check failed (%d): %s", createRec.Code, createRec.Body.String())
	}
	var chk checks.Check
	_ = json.Unmarshal(createRec.Body.Bytes(), &chk)

	runNow := func(step time.Duration) checks.RunCheckOutput {
		env.clock.Advance(step)
		rec := env.doJSON(t, http.MethodPost, "/api/v1/checks/"+chk.ID+"/run", nil, env.cookie, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("run-now failed (%d): %s", rec.Code, rec.Body.String())
		}
		var out checks.RunCheckOutput
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return out
	}

	// 1st passing run: unknown -> healthy.
	out := runNow(0)
	if out.Check.Health != checks.HealthHealthy {
		t.Fatalf("expected healthy after initial pass, got %q", out.Check.Health)
	}

	// Fail twice: should remain healthy with consecutive_failures=2.
	ok.Store(false)
	out = runNow(30 * time.Second)
	if out.Check.Health != checks.HealthHealthy || out.Check.ConsecutiveFailures != 1 {
		t.Fatalf("after 1 failure expected healthy/1, got %q/%d", out.Check.Health, out.Check.ConsecutiveFailures)
	}
	out = runNow(30 * time.Second)
	if out.Check.Health != checks.HealthHealthy || out.Check.ConsecutiveFailures != 2 {
		t.Fatalf("after 2 failures expected healthy/2, got %q/%d", out.Check.Health, out.Check.ConsecutiveFailures)
	}

	// Simulate Homa downtime of 10 minutes and restart on the same SQLite database!
	env.checksSvc.Stop()
	env.clock.Advance(10 * time.Minute)
	restarted := openChecksTestEnv(t, env.dbPath, env.clock, false)
	restarted.cookie = env.cookie

	// After restart: Health and counters must be restored verbatim (healthy, consecutive_failures=2),
	// NO synthetic failure results added, and a homa_downtime gap recorded in history!
	getRec := restarted.doJSON(t, http.MethodGet, "/api/v1/checks/"+chk.ID, nil, restarted.cookie, "")
	if getRec.Code != http.StatusOK {
		t.Fatalf("get check after restart failed (%d): %s", getRec.Code, getRec.Body.String())
	}
	var restored checks.Check
	_ = json.Unmarshal(getRec.Body.Bytes(), &restored)
	if restored.Health != checks.HealthHealthy || restored.ConsecutiveFailures != 2 {
		t.Fatalf("expected restored healthy/2 after restart, got %q/%d", restored.Health, restored.ConsecutiveFailures)
	}

	resultsRec := restarted.doJSON(t, http.MethodGet, "/api/v1/checks/"+chk.ID+"/results", nil, restarted.cookie, "")
	var resultsList checks.CheckResultListResult
	_ = json.Unmarshal(resultsRec.Body.Bytes(), &resultsList)
	if resultsList.Total != 3 {
		t.Fatalf("expected exactly 3 results (no synthetic failures during downtime), got %d", resultsList.Total)
	}

	histRec := restarted.doJSON(t, http.MethodGet, "/api/v1/checks/"+chk.ID+"/history", nil, restarted.cookie, "")
	var hist checks.CheckHistoryResult
	_ = json.Unmarshal(histRec.Body.Bytes(), &hist)
	if len(hist.Gaps) != 1 || hist.Gaps[0].Reason != checks.GapReasonHomaDowntime {
		t.Fatalf("expected 1 homa_downtime gap after restart, got %+v", hist.Gaps)
	}
	if len(hist.Transitions) != 1 {
		t.Fatalf("expected 1 transition (no re-alert on restart), got %+v", hist.Transitions)
	}

	// 3rd failure after restart flips healthy -> unhealthy (proving counter=2 survived restart!).
	restarted.clock.Advance(30 * time.Second)
	run3 := restarted.doJSON(t, http.MethodPost, "/api/v1/checks/"+chk.ID+"/run", nil, restarted.cookie, "")
	var out3 checks.RunCheckOutput
	_ = json.Unmarshal(run3.Body.Bytes(), &out3)
	if out3.Check.Health != checks.HealthUnhealthy || out3.Check.ConsecutiveFailures != 3 {
		t.Fatalf("expected unhealthy/3 on 3rd failure, got %q/%d", out3.Check.Health, out3.Check.ConsecutiveFailures)
	}

	// Recovery requires success_threshold=2 consecutive successes.
	ok.Store(true)
	restarted.clock.Advance(30 * time.Second)
	rec1 := restarted.doJSON(t, http.MethodPost, "/api/v1/checks/"+chk.ID+"/run", nil, restarted.cookie, "")
	var recOut1 checks.RunCheckOutput
	_ = json.Unmarshal(rec1.Body.Bytes(), &recOut1)
	if recOut1.Check.Health != checks.HealthUnhealthy || recOut1.Check.ConsecutiveSuccesses != 1 {
		t.Fatalf("after 1 success expected unhealthy/1, got %q/%d", recOut1.Check.Health, recOut1.Check.ConsecutiveSuccesses)
	}

	restarted.clock.Advance(30 * time.Second)
	rec2 := restarted.doJSON(t, http.MethodPost, "/api/v1/checks/"+chk.ID+"/run", nil, restarted.cookie, "")
	var recOut2 checks.RunCheckOutput
	_ = json.Unmarshal(rec2.Body.Bytes(), &recOut2)
	if recOut2.Check.Health != checks.HealthHealthy || recOut2.Check.ConsecutiveSuccesses != 2 {
		t.Fatalf("after 2 successes expected healthy/2, got %q/%d", recOut2.Check.Health, recOut2.Check.ConsecutiveSuccesses)
	}

	// State history should now contain 3 transitions: unknown->healthy, healthy->unhealthy, unhealthy->healthy.
	histRec2 := restarted.doJSON(t, http.MethodGet, "/api/v1/checks/"+chk.ID+"/history", nil, restarted.cookie, "")
	var hist2 checks.CheckHistoryResult
	_ = json.Unmarshal(histRec2.Body.Bytes(), &hist2)
	if len(hist2.Transitions) != 3 {
		t.Fatalf("expected 3 transitions, got %+v", hist2.Transitions)
	}
	if hist2.Transitions[0].FromHealth != checks.HealthUnhealthy || hist2.Transitions[0].ToHealth != checks.HealthHealthy {
		t.Errorf("expected newest transition unhealthy->healthy, got %+v", hist2.Transitions[0])
	}
}

func TestCheckPermissionsWithAPITokens(t *testing.T) {
	t.Parallel()

	env := newChecksTestEnv(t)

	// Unauthenticated gets 401.
	unauthRec := env.doJSON(t, http.MethodGet, "/api/v1/checks", nil, nil, "")
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated list checks, got %d", unauthRec.Code)
	}

	// Create a read-only API token and a read+write API token.
	readTokenRec := env.doJSON(t, http.MethodPost, "/api/v1/auth/tokens", map[string]any{
		"name":   "checks-reader",
		"scopes": []string{"read"},
	}, env.cookie, "")
	if readTokenRec.Code != http.StatusCreated {
		t.Fatalf("create read token failed (%d): %s", readTokenRec.Code, readTokenRec.Body.String())
	}
	var readToken auth.CreatedAPIToken
	_ = json.Unmarshal(readTokenRec.Body.Bytes(), &readToken)

	writeTokenRec := env.doJSON(t, http.MethodPost, "/api/v1/auth/tokens", map[string]any{
		"name":   "checks-writer",
		"scopes": []string{"read", "write"},
	}, env.cookie, "")
	if writeTokenRec.Code != http.StatusCreated {
		t.Fatalf("create write token failed (%d): %s", writeTokenRec.Code, writeTokenRec.Body.String())
	}
	var writeToken auth.CreatedAPIToken
	_ = json.Unmarshal(writeTokenRec.Body.Bytes(), &writeToken)

	// Read-only token cannot create a Check (403).
	forbidCreate := env.doJSON(t, http.MethodPost, "/api/v1/checks", map[string]any{
		"name":   "Denied",
		"type":   "http",
		"target": "http://127.0.0.1:8080",
	}, nil, readToken.Secret)
	if forbidCreate.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for read-only token creating check, got %d", forbidCreate.Code)
	}

	// Write token can create a Check (201).
	okCreate := env.doJSON(t, http.MethodPost, "/api/v1/checks", map[string]any{
		"name":   "Allowed Check",
		"type":   "http",
		"target": "http://127.0.0.1:8080",
	}, nil, writeToken.Secret)
	if okCreate.Code != http.StatusCreated {
		t.Fatalf("expected 201 for write token creating check, got %d: %s", okCreate.Code, okCreate.Body.String())
	}
	var created checks.Check
	_ = json.Unmarshal(okCreate.Body.Bytes(), &created)

	// Read-only token CAN read list, detail, results, and history.
	for _, path := range []string{
		"/api/v1/checks",
		"/api/v1/checks/" + created.ID,
		"/api/v1/checks/" + created.ID + "/results",
		"/api/v1/checks/" + created.ID + "/history",
	} {
		rec := env.doJSON(t, http.MethodGet, path, nil, nil, readToken.Secret)
		if rec.Code != http.StatusOK {
			t.Errorf("read-only token GET %s expected 200, got %d: %s", path, rec.Code, rec.Body.String())
		}
	}

	// Read-only token CANNOT patch, run-now, or delete (403).
	if rec := env.doJSON(t, http.MethodPatch, "/api/v1/checks/"+created.ID, map[string]any{"name": "Nope"}, nil, readToken.Secret); rec.Code != http.StatusForbidden {
		t.Errorf("read-only PATCH expected 403, got %d", rec.Code)
	}
	if rec := env.doJSON(t, http.MethodPost, "/api/v1/checks/"+created.ID+"/run", nil, nil, readToken.Secret); rec.Code != http.StatusForbidden {
		t.Errorf("read-only POST /run expected 403, got %d", rec.Code)
	}
	if rec := env.doJSON(t, http.MethodDelete, "/api/v1/checks/"+created.ID, nil, nil, readToken.Secret); rec.Code != http.StatusForbidden {
		t.Errorf("read-only DELETE expected 403, got %d", rec.Code)
	}
}
