package api_test

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"database/sql"
	"encoding/json"
	"math/big"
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
	"homa/internal/webhooks"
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
	handler     http.Handler
	conn        *sql.DB
	dbPath      string
	clock       *fakeClock
	prober      *fakeCheckNetProber
	checksSvc   *checks.Service
	webhooksSvc *webhooks.Service
	cookie      *http.Cookie
}

type fakeDNSResponse struct {
	answers []string
	rttMS   int64
	err     error
}

type fakeICMPResponse struct {
	reachable bool
	rttMS     int64
	err       error
}

type fakeDNSCall struct {
	name       string
	recordType string
	resolver   string
}

type fakeCheckNetProber struct {
	mu        sync.Mutex
	dns       map[string]fakeDNSResponse
	icmp      map[string]fakeICMPResponse
	dnsCalls  []fakeDNSCall
	icmpCalls []string
}

func newFakeCheckNetProber() *fakeCheckNetProber {
	return &fakeCheckNetProber{
		dns:  make(map[string]fakeDNSResponse),
		icmp: make(map[string]fakeICMPResponse),
	}
}

func fakeDNSKey(name, recordType, resolver string) string {
	return strings.ToLower(strings.TrimSpace(name)) + "|" + strings.ToUpper(strings.TrimSpace(recordType)) + "|" + strings.TrimSpace(resolver)
}

func (f *fakeCheckNetProber) setDNS(name, recordType, resolver string, resp fakeDNSResponse) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.dns[fakeDNSKey(name, recordType, resolver)] = resp
}

func (f *fakeCheckNetProber) setICMP(host string, resp fakeICMPResponse) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.icmp[strings.ToLower(strings.TrimSpace(host))] = resp
}

func (f *fakeCheckNetProber) LookupDNS(_ context.Context, name, recordType, resolver string) (checks.DNSProbeResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.dnsCalls = append(f.dnsCalls, fakeDNSCall{name: name, recordType: recordType, resolver: resolver})
	if resp, ok := f.dns[fakeDNSKey(name, recordType, resolver)]; ok {
		return checks.DNSProbeResult{
			Answers:        append([]string(nil), resp.answers...),
			ResponseTimeMS: resp.rttMS,
		}, resp.err
	}
	return checks.DNSProbeResult{}, nil
}

func (f *fakeCheckNetProber) PingICMP(_ context.Context, host string) (checks.ICMPProbeResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.icmpCalls = append(f.icmpCalls, host)
	if resp, ok := f.icmp[strings.ToLower(strings.TrimSpace(host))]; ok {
		return checks.ICMPProbeResult{
			Reachable:      resp.reachable,
			ResponseTimeMS: resp.rttMS,
		}, resp.err
	}
	return checks.ICMPProbeResult{Reachable: false}, nil
}

func newChecksTestEnv(t *testing.T) *checksTestEnv {
	t.Helper()

	dbPath := filepath.Join(t.TempDir(), "checks-test.db")
	clock := newFakeClock(time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC))

	env := openChecksTestEnv(t, dbPath, clock, true)
	return env
}

const testChecksMasterKeyHex = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func openChecksTestEnv(t *testing.T, dbPath string, clock *fakeClock, bootstrap bool) *checksTestEnv {
	t.Helper()
	return openChecksTestEnvWithVault(t, dbPath, clock, bootstrap, secrets.NewVault(testChecksMasterKeyHex))
}

func openChecksTestEnvWithVault(t *testing.T, dbPath string, clock *fakeClock, bootstrap bool, vault *secrets.Vault) *checksTestEnv {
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
	prober := newFakeCheckNetProber()
	checkRepo := db.NewSQLiteCheckRepository(conn)
	checkResultRepo := db.NewSQLCheckResultRepository(conn)
	checkSvc := checks.NewService(checkRepo, checkResultRepo, checks.Options{
		Clock:      clock.Now,
		NetProber:  prober,
		Jitter:     func(time.Duration) time.Duration { return 0 },
		Vault:      vault,
		Inventory:  invRepo,
		Automation: autoRepo,
	})
	invSvc.SetEntityDeleteHook(checkSvc.HandleEntityDeleted)
	autoSvc.SetEntityDeleteHook(checkSvc.HandleEntityDeleted)
	if err := checkSvc.Start(ctx); err != nil {
		t.Fatalf("start check runner: %v", err)
	}
	t.Cleanup(func() {
		checkSvc.Stop()
	})

	webhookSvc := webhooks.NewService(db.NewSQLiteWebhookRepository(conn), vault, webhooks.Options{
		WorkerCount:    2,
		RetryBaseDelay: 5 * time.Millisecond,
		NowFunc:        clock.Now,
	})
	webhookSvc.Start(ctx)
	t.Cleanup(func() {
		webhookSvc.Stop()
	})
	checkSvc.SetEventHook(webhookSvc.Emit)

	wikiRepo := db.NewSQLiteWikiRepository(conn)
	wikiSvc := wiki.NewService(wikiRepo, wiki.WithMentionables(wiki.AllEntityMentionables(invRepo, autoRepo, checkRepo)...))

	handler := api.NewServer(api.Dependencies{
		System:     sysSvc,
		Auth:       authSvc,
		Inventory:  invSvc,
		Automation: autoSvc,
		Jobs:       jobRunner,
		Webhooks:   webhookSvc,
		Wiki:       wikiSvc,
		Checks:     checkSvc,
	}).Handler()

	env := &checksTestEnv{
		handler:     handler,
		conn:        conn,
		dbPath:      dbPath,
		clock:       clock,
		prober:      prober,
		checksSvc:   checkSvc,
		webhooksSvc: webhookSvc,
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

func TestChecksHTTPCredentialsMaskingRetentionAuthAndCleanup(t *testing.T) {
	t.Parallel()
	env := newChecksTestEnv(t)

	// Loopback server requiring Bearer Authorization header + custom X-API-Key header.
	authServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer top-secret-token" &&
			r.Header.Get("X-API-Key") == "api-key-999" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("authorized"))
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte("unauthorized"))
	}))
	defer authServer.Close()

	// 1. Check without credentials fails against the protected loopback endpoint.
	noAuthRec := env.doJSON(t, http.MethodPost, "/api/v1/checks", map[string]any{
		"name":   "No Auth Check",
		"type":   "http",
		"target": authServer.URL,
	}, env.cookie, "")
	if noAuthRec.Code != http.StatusCreated {
		t.Fatalf("create check without auth failed (%d): %s", noAuthRec.Code, noAuthRec.Body.String())
	}
	var noAuthCheck checks.Check
	_ = json.Unmarshal(noAuthRec.Body.Bytes(), &noAuthCheck)
	noAuthRun := env.doJSON(t, http.MethodPost, "/api/v1/checks/"+noAuthCheck.ID+"/run", nil, env.cookie, "")
	if noAuthRun.Code != http.StatusOK {
		t.Fatalf("run no-auth check failed (%d): %s", noAuthRun.Code, noAuthRun.Body.String())
	}
	var noAuthOut checks.RunCheckOutput
	_ = json.Unmarshal(noAuthRun.Body.Bytes(), &noAuthOut)
	if noAuthOut.Result.Passed {
		t.Fatalf("expected unauthenticated check to fail against protected endpoint")
	}

	// 2. Create Check with Authorization header + custom header, verify masking in every API response.
	createRec := env.doJSON(t, http.MethodPost, "/api/v1/checks", map[string]any{
		"name":   "Protected API",
		"type":   "http",
		"target": authServer.URL,
		"http_auth": map[string]any{
			"auth_header": "Bearer top-secret-token",
			"headers": []map[string]any{
				{"name": "X-API-Key", "value": "api-key-999"},
			},
		},
	}, env.cookie, "")
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create check with auth failed (%d): %s", createRec.Code, createRec.Body.String())
	}
	if strings.Contains(createRec.Body.String(), "top-secret-token") || strings.Contains(createRec.Body.String(), "api-key-999") {
		t.Fatalf("plaintext secret leaked in POST response: %s", createRec.Body.String())
	}
	var created checks.Check
	if err := json.Unmarshal(createRec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created check: %v", err)
	}
	if created.HTTPAuth == nil || !created.HTTPAuth.AuthHeaderConfigured || created.HTTPAuth.AuthHeaderMasked == "" {
		t.Fatalf("expected masked auth header metadata, got %+v", created.HTTPAuth)
	}
	if len(created.HTTPAuth.Headers) != 1 || created.HTTPAuth.Headers[0].Name != "X-API-Key" || created.HTTPAuth.Headers[0].ValueMasked == "" {
		t.Fatalf("expected masked custom header metadata, got %+v", created.HTTPAuth)
	}

	// Verify GET detail and GET list also mask secrets.
	detailRec := env.doJSON(t, http.MethodGet, "/api/v1/checks/"+created.ID, nil, env.cookie, "")
	if detailRec.Code != http.StatusOK {
		t.Fatalf("get detail failed (%d): %s", detailRec.Code, detailRec.Body.String())
	}
	if strings.Contains(detailRec.Body.String(), "top-secret-token") || strings.Contains(detailRec.Body.String(), "api-key-999") {
		t.Fatalf("plaintext secret leaked in GET detail response: %s", detailRec.Body.String())
	}

	listRec := env.doJSON(t, http.MethodGet, "/api/v1/checks", nil, env.cookie, "")
	if listRec.Code != http.StatusOK {
		t.Fatalf("list checks failed (%d): %s", listRec.Code, listRec.Body.String())
	}
	if strings.Contains(listRec.Body.String(), "top-secret-token") || strings.Contains(listRec.Body.String(), "api-key-999") {
		t.Fatalf("plaintext secret leaked in GET list response: %s", listRec.Body.String())
	}

	// 3. Run Check with right credentials -> passes.
	runRec := env.doJSON(t, http.MethodPost, "/api/v1/checks/"+created.ID+"/run", nil, env.cookie, "")
	if runRec.Code != http.StatusOK {
		t.Fatalf("run authenticated check failed (%d): %s", runRec.Code, runRec.Body.String())
	}
	if strings.Contains(runRec.Body.String(), "top-secret-token") || strings.Contains(runRec.Body.String(), "api-key-999") {
		t.Fatalf("plaintext secret leaked in POST /run response: %s", runRec.Body.String())
	}
	var runOut checks.RunCheckOutput
	_ = json.Unmarshal(runRec.Body.Bytes(), &runOut)
	if !runOut.Result.Passed {
		t.Fatalf("expected authenticated check to pass, got result=%+v", runOut.Result)
	}

	// 4. Editing without re-entering secrets keeps stored credentials.
	patchRec := env.doJSON(t, http.MethodPatch, "/api/v1/checks/"+created.ID, map[string]any{
		"name": "Protected API Renamed",
		"http_auth": map[string]any{
			"auth_header": "",
			"headers": []map[string]any{
				{"name": "X-API-Key", "value": ""},
			},
		},
	}, env.cookie, "")
	if patchRec.Code != http.StatusOK {
		t.Fatalf("patch check without re-entering secrets failed (%d): %s", patchRec.Code, patchRec.Body.String())
	}
	if strings.Contains(patchRec.Body.String(), "top-secret-token") || strings.Contains(patchRec.Body.String(), "api-key-999") {
		t.Fatalf("plaintext secret leaked in PATCH response: %s", patchRec.Body.String())
	}

	runAfterPatch := env.doJSON(t, http.MethodPost, "/api/v1/checks/"+created.ID+"/run", nil, env.cookie, "")
	if runAfterPatch.Code != http.StatusOK {
		t.Fatalf("run after patch failed (%d): %s", runAfterPatch.Code, runAfterPatch.Body.String())
	}
	var runAfterPatchOut checks.RunCheckOutput
	_ = json.Unmarshal(runAfterPatch.Body.Bytes(), &runAfterPatchOut)
	if !runAfterPatchOut.Result.Passed {
		t.Fatalf("expected check to still pass after edit without re-entering secrets, got %+v", runAfterPatchOut.Result)
	}

	// 5. Replacing with wrong credentials causes run to fail.
	wrongPatch := env.doJSON(t, http.MethodPatch, "/api/v1/checks/"+created.ID, map[string]any{
		"http_auth": map[string]any{
			"auth_header": "Bearer wrong-token",
		},
	}, env.cookie, "")
	if wrongPatch.Code != http.StatusOK {
		t.Fatalf("patch wrong secret failed (%d): %s", wrongPatch.Code, wrongPatch.Body.String())
	}
	runWrong := env.doJSON(t, http.MethodPost, "/api/v1/checks/"+created.ID+"/run", nil, env.cookie, "")
	var runWrongOut checks.RunCheckOutput
	_ = json.Unmarshal(runWrong.Body.Bytes(), &runWrongOut)
	if runWrongOut.Result.Passed {
		t.Fatalf("expected check with wrong token to fail")
	}

	// 6. Deleting the Check removes its stored secrets.
	var secretCountBefore int
	if err := env.conn.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM check_secrets WHERE check_id = ?`, created.ID).Scan(&secretCountBefore); err != nil {
		t.Fatalf("count check_secrets before delete: %v", err)
	}
	if secretCountBefore == 0 {
		t.Fatalf("expected stored secrets in check_secrets before delete")
	}

	delRec := env.doJSON(t, http.MethodDelete, "/api/v1/checks/"+created.ID, nil, env.cookie, "")
	if delRec.Code != http.StatusNoContent {
		t.Fatalf("delete check failed (%d): %s", delRec.Code, delRec.Body.String())
	}

	var secretCountAfter int
	if err := env.conn.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM check_secrets WHERE check_id = ?`, created.ID).Scan(&secretCountAfter); err != nil {
		t.Fatalf("count check_secrets after delete: %v", err)
	}
	if secretCountAfter != 0 {
		t.Fatalf("expected 0 check_secrets after deleting check, got %d", secretCountAfter)
	}
}

func TestChecksHTTPBasicAuthAndVaultErrors(t *testing.T) {
	t.Parallel()
	env := newChecksTestEnv(t)

	basicServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if ok && user == "probe-user" && pass == "probe-pass" {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer basicServer.Close()

	createRec := env.doJSON(t, http.MethodPost, "/api/v1/checks", map[string]any{
		"name":   "Basic Auth Service",
		"type":   "http",
		"target": basicServer.URL,
		"http_auth": map[string]any{
			"basic_auth": map[string]any{
				"username": "probe-user",
				"password": "probe-pass",
			},
		},
	}, env.cookie, "")
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create basic-auth check failed (%d): %s", createRec.Code, createRec.Body.String())
	}
	if strings.Contains(createRec.Body.String(), "probe-user") || strings.Contains(createRec.Body.String(), "probe-pass") {
		t.Fatalf("basic-auth credentials leaked in response: %s", createRec.Body.String())
	}
	var created checks.Check
	_ = json.Unmarshal(createRec.Body.Bytes(), &created)
	if created.HTTPAuth == nil || !created.HTTPAuth.BasicAuthConfigured || created.HTTPAuth.BasicAuthMasked == "" {
		t.Fatalf("expected masked basic auth status, got %+v", created.HTTPAuth)
	}

	runRec := env.doJSON(t, http.MethodPost, "/api/v1/checks/"+created.ID+"/run", nil, env.cookie, "")
	var runOut checks.RunCheckOutput
	_ = json.Unmarshal(runRec.Body.Bytes(), &runOut)
	if !runOut.Result.Passed {
		t.Fatalf("expected basic-auth check to pass, got %+v", runOut.Result)
	}

	// Partial Basic Auth update: updating only password retains the stored username.
	passOnlyPatch := env.doJSON(t, http.MethodPatch, "/api/v1/checks/"+created.ID, map[string]any{
		"http_auth": map[string]any{
			"basic_auth": map[string]any{
				"username": "",
				"password": "probe-pass",
			},
		},
	}, env.cookie, "")
	if passOnlyPatch.Code != http.StatusOK {
		t.Fatalf("partial basic-auth password update failed (%d): %s", passOnlyPatch.Code, passOnlyPatch.Body.String())
	}
	runAfterPassOnly := env.doJSON(t, http.MethodPost, "/api/v1/checks/"+created.ID+"/run", nil, env.cookie, "")
	var runAfterPassOnlyOut checks.RunCheckOutput
	_ = json.Unmarshal(runAfterPassOnly.Body.Bytes(), &runAfterPassOnlyOut)
	if !runAfterPassOnlyOut.Result.Passed {
		t.Fatalf("expected check to still pass after password-only basic-auth update, got %+v", runAfterPassOnlyOut.Result)
	}

	// Partial Basic Auth update: updating only username retains the stored password.
	userOnlyPatch := env.doJSON(t, http.MethodPatch, "/api/v1/checks/"+created.ID, map[string]any{
		"http_auth": map[string]any{
			"basic_auth": map[string]any{
				"username": "probe-user",
				"password": "",
			},
		},
	}, env.cookie, "")
	if userOnlyPatch.Code != http.StatusOK {
		t.Fatalf("partial basic-auth username update failed (%d): %s", userOnlyPatch.Code, userOnlyPatch.Body.String())
	}
	runAfterUserOnly := env.doJSON(t, http.MethodPost, "/api/v1/checks/"+created.ID+"/run", nil, env.cookie, "")
	var runAfterUserOnlyOut checks.RunCheckOutput
	_ = json.Unmarshal(runAfterUserOnly.Body.Bytes(), &runAfterUserOnlyOut)
	if !runAfterUserOnlyOut.Result.Passed {
		t.Fatalf("expected check to still pass after username-only basic-auth update, got %+v", runAfterUserOnlyOut.Result)
	}

	// Clearing basic auth causes subsequent run to fail.
	clearRec := env.doJSON(t, http.MethodPatch, "/api/v1/checks/"+created.ID, map[string]any{
		"http_auth": map[string]any{
			"clear_basic_auth": true,
		},
	}, env.cookie, "")
	if clearRec.Code != http.StatusOK {
		t.Fatalf("clear basic auth failed (%d): %s", clearRec.Code, clearRec.Body.String())
	}
	var cleared checks.Check
	_ = json.Unmarshal(clearRec.Body.Bytes(), &cleared)
	if cleared.HTTPAuth != nil && cleared.HTTPAuth.BasicAuthConfigured {
		t.Fatalf("expected basic auth cleared, got %+v", cleared.HTTPAuth)
	}
	runAfterClear := env.doJSON(t, http.MethodPost, "/api/v1/checks/"+created.ID+"/run", nil, env.cookie, "")
	var runAfterClearOut checks.RunCheckOutput
	_ = json.Unmarshal(runAfterClear.Body.Bytes(), &runAfterClearOut)
	if runAfterClearOut.Result.Passed {
		t.Fatalf("expected check to fail after clearing basic auth")
	}

	// Unconfigured vault rejects saving secrets with 400.
	noVaultDB := filepath.Join(t.TempDir(), "no-vault.db")
	noVaultEnv := openChecksTestEnvWithVault(t, noVaultDB, newFakeClock(time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)), true, secrets.NewVault(""))
	vaultErrRec := noVaultEnv.doJSON(t, http.MethodPost, "/api/v1/checks", map[string]any{
		"name":   "Needs Vault",
		"type":   "http",
		"target": basicServer.URL,
		"http_auth": map[string]any{
			"auth_header": "Bearer nope",
		},
	}, noVaultEnv.cookie, "")
	if vaultErrRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when vault is not configured, got %d: %s", vaultErrRec.Code, vaultErrRec.Body.String())
	}

	// TCP check with http_auth is rejected with 422.
	tcpAuthRec := env.doJSON(t, http.MethodPost, "/api/v1/checks", map[string]any{
		"name":   "TCP With Auth",
		"type":   "tcp",
		"target": "127.0.0.1:5432",
		"http_auth": map[string]any{
			"auth_header": "Bearer nope",
		},
	}, env.cookie, "")
	if tcpAuthRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for tcp check with http_auth, got %d: %s", tcpAuthRec.Code, tcpAuthRec.Body.String())
	}

	// Custom header validation: Authorization header in custom headers and duplicate headers are rejected with 422.
	badHeaderRec := env.doJSON(t, http.MethodPost, "/api/v1/checks", map[string]any{
		"name":   "Bad Header",
		"type":   "http",
		"target": basicServer.URL,
		"http_auth": map[string]any{
			"headers": []map[string]any{
				{"name": "Authorization", "value": "Bearer x"},
			},
		},
	}, env.cookie, "")
	if badHeaderRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for Authorization in custom headers, got %d: %s", badHeaderRec.Code, badHeaderRec.Body.String())
	}

	dupHeaderRec := env.doJSON(t, http.MethodPost, "/api/v1/checks", map[string]any{
		"name":   "Dup Header",
		"type":   "http",
		"target": basicServer.URL,
		"http_auth": map[string]any{
			"headers": []map[string]any{
				{"name": "X-API-Key", "value": "one"},
				{"name": "x-api-key", "value": "two"},
			},
		},
	}, env.cookie, "")
	if dupHeaderRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for duplicate custom headers, got %d: %s", dupHeaderRec.Code, dupHeaderRec.Body.String())
	}

	// ListChecks reports vault_configured=false when vault is unconfigured, and true when configured.
	noVaultListRec := noVaultEnv.doJSON(t, http.MethodGet, "/api/v1/checks", nil, noVaultEnv.cookie, "")
	if noVaultListRec.Code != http.StatusOK {
		t.Fatalf("list checks (no vault) failed (%d): %s", noVaultListRec.Code, noVaultListRec.Body.String())
	}
	var noVaultList checks.CheckListResult
	_ = json.Unmarshal(noVaultListRec.Body.Bytes(), &noVaultList)
	if noVaultList.VaultConfigured || noVaultList.VaultError == "" {
		t.Fatalf("expected vault_configured=false with vault_error, got %+v", noVaultList)
	}
}

func TestChecksDNSAPI(t *testing.T) {
	env := newChecksTestEnv(t)

	// 1. Create DNS Check with default Condition and custom resolver.
	env.prober.setDNS("app.homelab.local", "A", "10.0.10.53:53", fakeDNSResponse{
		answers: []string{"10.0.10.42"},
		rttMS:   12,
	})

	createRec := env.doJSON(t, http.MethodPost, "/api/v1/checks", map[string]any{
		"name":            "App DNS",
		"type":            "dns",
		"target":          "app.homelab.local",
		"dns_record_type": "a",
		"dns_resolver":    "10.0.10.53:53",
	}, env.cookie, "")
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create DNS check failed (%d): %s", createRec.Code, createRec.Body.String())
	}
	var created checks.Check
	_ = json.Unmarshal(createRec.Body.Bytes(), &created)
	if created.Type != checks.CheckTypeDNS || created.DNSRecordType != "A" || created.DNSResolver != "10.0.10.53:53" {
		t.Fatalf("unexpected DNS check fields: %+v", created)
	}
	if len(created.Conditions) != 1 || created.Conditions[0].Field != "resolved" || created.Conditions[0].Operator != "eq" || created.Conditions[0].Value != "true" {
		t.Fatalf("expected default resolved=true condition, got %+v", created.Conditions)
	}

	// Run now -> passes default Condition and flips Health to healthy.
	runRec := env.doJSON(t, http.MethodPost, "/api/v1/checks/"+created.ID+"/run", nil, env.cookie, "")
	if runRec.Code != http.StatusOK {
		t.Fatalf("run DNS check failed (%d): %s", runRec.Code, runRec.Body.String())
	}
	var runOut checks.RunCheckOutput
	_ = json.Unmarshal(runRec.Body.Bytes(), &runOut)
	if !runOut.Result.Passed || runOut.Check.Health != checks.HealthHealthy {
		t.Fatalf("expected passing DNS run and healthy state, got %+v", runOut)
	}
	if len(env.prober.dnsCalls) != 1 || env.prober.dnsCalls[0].resolver != "10.0.10.53:53" || env.prober.dnsCalls[0].recordType != "A" {
		t.Fatalf("unexpected DNS prober calls: %+v", env.prober.dnsCalls)
	}

	// 2. Update DNS Check with answer eq + contains + response_time_ms Conditions.
	patchRec := env.doJSON(t, http.MethodPatch, "/api/v1/checks/"+created.ID, map[string]any{
		"failure_threshold": 2,
		"conditions": []map[string]any{
			{"field": "answer", "operator": "eq", "value": "10.0.10.42"},
			{"field": "answer", "operator": "contains", "value": "10.0.10."},
			{"field": "response_time_ms", "operator": "lt", "value": "50"},
		},
	}, env.cookie, "")
	if patchRec.Code != http.StatusOK {
		t.Fatalf("patch DNS check failed (%d): %s", patchRec.Code, patchRec.Body.String())
	}

	runPassRec := env.doJSON(t, http.MethodPost, "/api/v1/checks/"+created.ID+"/run", nil, env.cookie, "")
	if runPassRec.Code != http.StatusOK {
		t.Fatalf("run DNS check (matching answer) failed (%d): %s", runPassRec.Code, runPassRec.Body.String())
	}
	var runPassOut checks.RunCheckOutput
	_ = json.Unmarshal(runPassRec.Body.Bytes(), &runPassOut)
	if !runPassOut.Result.Passed {
		t.Fatalf("expected DNS answer conditions to pass, got %+v", runPassOut.Result)
	}

	// Drift the DNS answer -> 2 consecutive failures flip Health to unhealthy.
	env.prober.setDNS("app.homelab.local", "A", "10.0.10.53:53", fakeDNSResponse{
		answers: []string{"10.0.99.99"},
		rttMS:   15,
	})
	for i := 0; i < 2; i++ {
		rec := env.doJSON(t, http.MethodPost, "/api/v1/checks/"+created.ID+"/run", nil, env.cookie, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("run DNS drift %d failed (%d): %s", i, rec.Code, rec.Body.String())
		}
		var out checks.RunCheckOutput
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		if out.Result.Passed {
			t.Fatalf("expected drifted DNS run %d to fail", i)
		}
		if i == 1 && out.Check.Health != checks.HealthUnhealthy {
			t.Fatalf("expected unhealthy after 2 consecutive DNS failures, got %s", out.Check.Health)
		}
	}

	// Filter list by type=dns.
	listRec := env.doJSON(t, http.MethodGet, "/api/v1/checks?type=dns", nil, env.cookie, "")
	if listRec.Code != http.StatusOK {
		t.Fatalf("list dns checks failed (%d): %s", listRec.Code, listRec.Body.String())
	}
	var listRes checks.CheckListResult
	_ = json.Unmarshal(listRec.Body.Bytes(), &listRes)
	if listRes.Total != 1 || listRes.Items[0].ID != created.ID {
		t.Fatalf("expected 1 DNS check in filtered list, got %+v", listRes)
	}

	// Validation: invalid record type and invalid resolver rejected with 422.
	badTypeRec := env.doJSON(t, http.MethodPost, "/api/v1/checks", map[string]any{
		"name":            "Bad DNS Type",
		"type":            "dns",
		"target":          "app.homelab.local",
		"dns_record_type": "BOGUS",
	}, env.cookie, "")
	if badTypeRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for invalid dns_record_type, got %d: %s", badTypeRec.Code, badTypeRec.Body.String())
	}

	badResolverRec := env.doJSON(t, http.MethodPost, "/api/v1/checks", map[string]any{
		"name":         "Bad DNS Resolver",
		"type":         "dns",
		"target":       "app.homelab.local",
		"dns_resolver": "not a resolver://bad",
	}, env.cookie, "")
	if badResolverRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for invalid dns_resolver, got %d: %s", badResolverRec.Code, badResolverRec.Body.String())
	}
}

func TestChecksICMPAPI(t *testing.T) {
	env := newChecksTestEnv(t)

	// 1. Create ICMP Check with default Condition (reachable eq true).
	env.prober.setICMP("10.0.10.1", fakeICMPResponse{reachable: true, rttMS: 8})
	createRec := env.doJSON(t, http.MethodPost, "/api/v1/checks", map[string]any{
		"name":              "Core Router Ping",
		"type":              "icmp",
		"target":            "10.0.10.1",
		"failure_threshold": 2,
	}, env.cookie, "")
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create ICMP check failed (%d): %s", createRec.Code, createRec.Body.String())
	}
	var created checks.Check
	_ = json.Unmarshal(createRec.Body.Bytes(), &created)
	if created.Type != checks.CheckTypeICMP {
		t.Fatalf("expected icmp check type, got %q", created.Type)
	}
	if len(created.Conditions) != 1 || created.Conditions[0].Field != "reachable" || created.Conditions[0].Operator != "eq" || created.Conditions[0].Value != "true" {
		t.Fatalf("expected default reachable=true condition, got %+v", created.Conditions)
	}

	// Run now -> passes and transitions to healthy.
	runRec := env.doJSON(t, http.MethodPost, "/api/v1/checks/"+created.ID+"/run", nil, env.cookie, "")
	if runRec.Code != http.StatusOK {
		t.Fatalf("run ICMP check failed (%d): %s", runRec.Code, runRec.Body.String())
	}
	var runOut checks.RunCheckOutput
	_ = json.Unmarshal(runRec.Body.Bytes(), &runOut)
	if !runOut.Result.Passed || runOut.Check.Health != checks.HealthHealthy {
		t.Fatalf("expected passing ICMP run and healthy state, got %+v", runOut)
	}

	// 2. Add response_time_ms condition and verify latency threshold enforcement.
	patchRec := env.doJSON(t, http.MethodPatch, "/api/v1/checks/"+created.ID, map[string]any{
		"conditions": []map[string]any{
			{"field": "reachable", "operator": "eq", "value": "true"},
			{"field": "response_time_ms", "operator": "lt", "value": "20"},
		},
	}, env.cookie, "")
	if patchRec.Code != http.StatusOK {
		t.Fatalf("patch ICMP check failed (%d): %s", patchRec.Code, patchRec.Body.String())
	}

	env.prober.setICMP("10.0.10.1", fakeICMPResponse{reachable: true, rttMS: 35})
	slowRec := env.doJSON(t, http.MethodPost, "/api/v1/checks/"+created.ID+"/run", nil, env.cookie, "")
	if slowRec.Code != http.StatusOK {
		t.Fatalf("run slow ICMP check failed (%d): %s", slowRec.Code, slowRec.Body.String())
	}
	var slowOut checks.RunCheckOutput
	_ = json.Unmarshal(slowRec.Body.Bytes(), &slowOut)
	if slowOut.Result.Passed {
		t.Fatalf("expected slow ICMP run to fail response_time_ms condition, got %+v", slowOut.Result)
	}

	// 3. Environment without unprivileged ICMP permission reports a clear, actionable error.
	env.prober.setICMP("10.0.10.1", fakeICMPResponse{err: checks.ErrICMPPermissionDenied})
	permRec := env.doJSON(t, http.MethodPost, "/api/v1/checks/"+created.ID+"/run", nil, env.cookie, "")
	if permRec.Code != http.StatusOK {
		t.Fatalf("run ICMP check with permission error failed (%d): %s", permRec.Code, permRec.Body.String())
	}
	var permOut checks.RunCheckOutput
	_ = json.Unmarshal(permRec.Body.Bytes(), &permOut)
	if permOut.Result.Passed {
		t.Fatalf("expected ICMP run with permission error to fail")
	}
	if !strings.Contains(permOut.Result.ErrorMessage, "ping_group_range") {
		t.Fatalf("expected actionable ping_group_range guidance in error message, got %q", permOut.Result.ErrorMessage)
	}
	if permOut.Check.Health != checks.HealthUnhealthy {
		t.Fatalf("expected unhealthy after 2 consecutive ICMP failures, got %s", permOut.Check.Health)
	}

	// Filter list by type=icmp.
	listRec := env.doJSON(t, http.MethodGet, "/api/v1/checks?type=icmp", nil, env.cookie, "")
	if listRec.Code != http.StatusOK {
		t.Fatalf("list icmp checks failed (%d): %s", listRec.Code, listRec.Body.String())
	}
	var listRes checks.CheckListResult
	_ = json.Unmarshal(listRec.Body.Bytes(), &listRes)
	if listRes.Total != 1 || listRes.Items[0].ID != created.ID {
		t.Fatalf("expected 1 ICMP check in filtered list, got %+v", listRes)
	}

	// Validation: IPv6 literal is accepted; URL scheme and host:port are rejected.
	ipv6Rec := env.doJSON(t, http.MethodPost, "/api/v1/checks", map[string]any{
		"name":   "IPv6 Gateway",
		"type":   "icmp",
		"target": "fe80::1",
	}, env.cookie, "")
	if ipv6Rec.Code != http.StatusCreated {
		t.Fatalf("expected IPv6 ICMP target to be accepted, got %d: %s", ipv6Rec.Code, ipv6Rec.Body.String())
	}

	badHostPortRec := env.doJSON(t, http.MethodPost, "/api/v1/checks", map[string]any{
		"name":   "Bad ICMP Target",
		"type":   "icmp",
		"target": "nas.homelab.local:22",
	}, env.cookie, "")
	if badHostPortRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for ICMP target with port, got %d: %s", badHostPortRec.Code, badHostPortRec.Body.String())
	}
}

func startCheckLoopbackTLSListener(t *testing.T, notBefore, notAfter time.Time) string {
	t.Helper()

	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate ecdsa key: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "edge.homelab.local"},
		NotBefore:    notBefore,
		NotAfter:     notAfter,
		KeyUsage:     x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		DNSNames:     []string{"edge.homelab.local"},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatalf("create self-signed cert: %v", err)
	}
	cert := tls.Certificate{
		Certificate: [][]byte{der},
		PrivateKey:  priv,
	}

	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS12,
	})
	if err != nil {
		t.Fatalf("listen loopback tls: %v", err)
	}
	t.Cleanup(func() {
		_ = ln.Close()
	})

	go func() {
		for {
			conn, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}
			go func(c net.Conn) {
				defer func() { _ = c.Close() }()
				if tlsConn, ok := c.(*tls.Conn); ok {
					_ = tlsConn.HandshakeContext(context.Background())
				}
			}(conn)
		}
	}()

	return ln.Addr().String()
}

func TestChecksTLSAPI(t *testing.T) {
	env := newChecksTestEnv(t)
	now := env.clock.Now()

	healthyAddr := startCheckLoopbackTLSListener(t, now.Add(-24*time.Hour), now.Add(30*24*time.Hour+2*time.Hour))
	expiringAddr := startCheckLoopbackTLSListener(t, now.Add(-24*time.Hour), now.Add(5*24*time.Hour+2*time.Hour))
	expiredAddr := startCheckLoopbackTLSListener(t, now.Add(-10*24*time.Hour), now.Add(-48*time.Hour))

	// 1. Create TLS Check with default Condition (cert_days_remaining gte 14).
	createRec := env.doJSON(t, http.MethodPost, "/api/v1/checks", map[string]any{
		"name":              "Edge TLS Cert",
		"type":              "tls",
		"target":            healthyAddr,
		"failure_threshold": 2,
	}, env.cookie, "")
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create TLS check failed (%d): %s", createRec.Code, createRec.Body.String())
	}
	var created checks.Check
	_ = json.Unmarshal(createRec.Body.Bytes(), &created)
	if created.Type != checks.CheckTypeTLS {
		t.Fatalf("expected tls check type, got %q", created.Type)
	}
	if len(created.Conditions) != 1 || created.Conditions[0].Field != "cert_days_remaining" || created.Conditions[0].Operator != "gte" || created.Conditions[0].Value != "14" {
		t.Fatalf("expected default cert_days_remaining>=14 condition, got %+v", created.Conditions)
	}

	// Run against 30-day cert -> passes and transitions to healthy.
	runRec := env.doJSON(t, http.MethodPost, "/api/v1/checks/"+created.ID+"/run", nil, env.cookie, "")
	if runRec.Code != http.StatusOK {
		t.Fatalf("run TLS check failed (%d): %s", runRec.Code, runRec.Body.String())
	}
	var runOut checks.RunCheckOutput
	_ = json.Unmarshal(runRec.Body.Bytes(), &runOut)
	if !runOut.Result.Passed || runOut.Check.Health != checks.HealthHealthy {
		t.Fatalf("expected passing TLS run and healthy state, got %+v", runOut)
	}
	if len(runOut.Result.ConditionResults) != 1 || runOut.Result.ConditionResults[0].Observed != "30" {
		t.Fatalf("expected observed 30 days remaining, got %+v", runOut.Result.ConditionResults)
	}

	// 2. Point check at 5-day expiring cert -> fails default 14-day condition; 2 failures flip to unhealthy.
	patchExpiring := env.doJSON(t, http.MethodPatch, "/api/v1/checks/"+created.ID, map[string]any{
		"target": expiringAddr,
	}, env.cookie, "")
	if patchExpiring.Code != http.StatusOK {
		t.Fatalf("patch TLS target failed (%d): %s", patchExpiring.Code, patchExpiring.Body.String())
	}

	for i := 0; i < 2; i++ {
		rec := env.doJSON(t, http.MethodPost, "/api/v1/checks/"+created.ID+"/run", nil, env.cookie, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("run expiring TLS check %d failed (%d): %s", i, rec.Code, rec.Body.String())
		}
		var out checks.RunCheckOutput
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		if out.Result.Passed {
			t.Fatalf("expected expiring TLS check %d to fail", i)
		}
		if out.Result.ConditionResults[0].Observed != "5" {
			t.Fatalf("expected observed 5 days remaining, got %+v", out.Result.ConditionResults)
		}
		if i == 1 && out.Check.Health != checks.HealthUnhealthy {
			t.Fatalf("expected unhealthy after 2 consecutive TLS failures, got %s", out.Check.Health)
		}
	}

	// 3. Lower threshold to >= 3 days -> passes on the 5-day cert.
	patchThreshold := env.doJSON(t, http.MethodPatch, "/api/v1/checks/"+created.ID, map[string]any{
		"conditions": []map[string]any{
			{"field": "cert_days_remaining", "operator": "gte", "value": "3"},
		},
	}, env.cookie, "")
	if patchThreshold.Code != http.StatusOK {
		t.Fatalf("patch TLS condition failed (%d): %s", patchThreshold.Code, patchThreshold.Body.String())
	}
	passLower := env.doJSON(t, http.MethodPost, "/api/v1/checks/"+created.ID+"/run", nil, env.cookie, "")
	var passLowerOut checks.RunCheckOutput
	_ = json.Unmarshal(passLower.Body.Bytes(), &passLowerOut)
	if !passLowerOut.Result.Passed {
		t.Fatalf("expected 5-day cert to pass >=3 condition, got %+v", passLowerOut.Result)
	}

	// 4. Point at already-expired cert -> observed -2 days, fails.
	_ = env.doJSON(t, http.MethodPatch, "/api/v1/checks/"+created.ID, map[string]any{
		"target": expiredAddr,
	}, env.cookie, "")
	expiredRec := env.doJSON(t, http.MethodPost, "/api/v1/checks/"+created.ID+"/run", nil, env.cookie, "")
	var expiredOut checks.RunCheckOutput
	_ = json.Unmarshal(expiredRec.Body.Bytes(), &expiredOut)
	if expiredOut.Result.Passed || expiredOut.Result.ConditionResults[0].Observed != "-2" {
		t.Fatalf("expected expired cert to fail with observed -2, got %+v", expiredOut.Result)
	}

	// Filter list by type=tls.
	listRec := env.doJSON(t, http.MethodGet, "/api/v1/checks?type=tls", nil, env.cookie, "")
	if listRec.Code != http.StatusOK {
		t.Fatalf("list tls checks failed (%d): %s", listRec.Code, listRec.Body.String())
	}
	var listRes checks.CheckListResult
	_ = json.Unmarshal(listRec.Body.Bytes(), &listRes)
	if listRes.Total != 1 || listRes.Items[0].ID != created.ID {
		t.Fatalf("expected 1 TLS check in filtered list, got %+v", listRes)
	}

	// Validation: TLS target without port is rejected with 422.
	badTargetRec := env.doJSON(t, http.MethodPost, "/api/v1/checks", map[string]any{
		"name":   "Bad TLS Target",
		"type":   "tls",
		"target": "edge.homelab.local",
	}, env.cookie, "")
	if badTargetRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for TLS target without port, got %d: %s", badTargetRec.Code, badTargetRec.Body.String())
	}
}

func TestHTTPCheckVerifyTLSAPI(t *testing.T) {
	env := newChecksTestEnv(t)

	tlsSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer tlsSrv.Close()

	plainSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("plain"))
	}))
	defer plainSrv.Close()

	// 1. Default verify_tls is true: self-signed HTTPS target fails certificate verification.
	createRec := env.doJSON(t, http.MethodPost, "/api/v1/checks", map[string]any{
		"name":   "Self-Signed HTTPS",
		"type":   "http",
		"target": tlsSrv.URL,
	}, env.cookie, "")
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create HTTPS check failed (%d): %s", createRec.Code, createRec.Body.String())
	}
	var created checks.Check
	_ = json.Unmarshal(createRec.Body.Bytes(), &created)
	if !created.VerifyTLS {
		t.Fatalf("expected default verify_tls=true, got false")
	}

	getRec := env.doJSON(t, http.MethodGet, "/api/v1/checks/"+created.ID, nil, env.cookie, "")
	if getRec.Code != http.StatusOK {
		t.Fatalf("get check failed (%d): %s", getRec.Code, getRec.Body.String())
	}
	var fetched checks.Check
	_ = json.Unmarshal(getRec.Body.Bytes(), &fetched)
	if !fetched.VerifyTLS {
		t.Fatalf("expected fetched verify_tls=true, got false")
	}

	runVerifyOn := env.doJSON(t, http.MethodPost, "/api/v1/checks/"+created.ID+"/run", nil, env.cookie, "")
	if runVerifyOn.Code != http.StatusOK {
		t.Fatalf("run with verify_tls=true failed (%d): %s", runVerifyOn.Code, runVerifyOn.Body.String())
	}
	var verifyOnOut checks.RunCheckOutput
	_ = json.Unmarshal(runVerifyOn.Body.Bytes(), &verifyOnOut)
	if verifyOnOut.Result.Passed {
		t.Fatalf("expected self-signed HTTPS probe to fail when verify_tls=true")
	}
	if !verifyOnOut.Check.VerifyTLS {
		t.Fatalf("expected verify_tls to remain true after failure, got false")
	}

	// 2. Patch verify_tls=false: self-signed HTTPS target now passes.
	patchOff := env.doJSON(t, http.MethodPatch, "/api/v1/checks/"+created.ID, map[string]any{
		"verify_tls": false,
	}, env.cookie, "")
	if patchOff.Code != http.StatusOK {
		t.Fatalf("patch verify_tls=false failed (%d): %s", patchOff.Code, patchOff.Body.String())
	}
	var patchedOff checks.Check
	_ = json.Unmarshal(patchOff.Body.Bytes(), &patchedOff)
	if patchedOff.VerifyTLS {
		t.Fatalf("expected patched verify_tls=false, got true")
	}

	runVerifyOff := env.doJSON(t, http.MethodPost, "/api/v1/checks/"+created.ID+"/run", nil, env.cookie, "")
	if runVerifyOff.Code != http.StatusOK {
		t.Fatalf("run with verify_tls=false failed (%d): %s", runVerifyOff.Code, runVerifyOff.Body.String())
	}
	var verifyOffOut checks.RunCheckOutput
	_ = json.Unmarshal(runVerifyOff.Body.Bytes(), &verifyOffOut)
	if !verifyOffOut.Result.Passed {
		t.Fatalf("expected self-signed HTTPS probe to pass when verify_tls=false, got error %q", verifyOffOut.Result.ErrorMessage)
	}

	// 3. Omitting verify_tls on update preserves false.
	patchName := env.doJSON(t, http.MethodPatch, "/api/v1/checks/"+created.ID, map[string]any{
		"name": "Self-Signed HTTPS Renamed",
	}, env.cookie, "")
	if patchName.Code != http.StatusOK {
		t.Fatalf("patch name failed (%d): %s", patchName.Code, patchName.Body.String())
	}
	var renamed checks.Check
	_ = json.Unmarshal(patchName.Body.Bytes(), &renamed)
	if renamed.VerifyTLS {
		t.Fatalf("expected omitted verify_tls on update to preserve false, got true")
	}

	// 4. Plain http:// target is unaffected when verify_tls=false.
	plainCreate := env.doJSON(t, http.MethodPost, "/api/v1/checks", map[string]any{
		"name":       "Plain HTTP",
		"type":       "http",
		"target":     plainSrv.URL,
		"verify_tls": false,
	}, env.cookie, "")
	if plainCreate.Code != http.StatusCreated {
		t.Fatalf("create plain HTTP check failed (%d): %s", plainCreate.Code, plainCreate.Body.String())
	}
	var plainChk checks.Check
	_ = json.Unmarshal(plainCreate.Body.Bytes(), &plainChk)
	plainRun := env.doJSON(t, http.MethodPost, "/api/v1/checks/"+plainChk.ID+"/run", nil, env.cookie, "")
	if plainRun.Code != http.StatusOK {
		t.Fatalf("run plain HTTP check failed (%d): %s", plainRun.Code, plainRun.Body.String())
	}
	var plainOut checks.RunCheckOutput
	_ = json.Unmarshal(plainRun.Body.Bytes(), &plainOut)
	if !plainOut.Result.Passed {
		t.Fatalf("expected plain HTTP check to pass, got error %q", plainOut.Result.ErrorMessage)
	}

	// 5. Non-http Check ignores verify_tls=false on create and update.
	tcpCreate := env.doJSON(t, http.MethodPost, "/api/v1/checks", map[string]any{
		"name":       "TCP Ignore VerifyTLS",
		"type":       "tcp",
		"target":     "127.0.0.1:443",
		"verify_tls": false,
	}, env.cookie, "")
	if tcpCreate.Code != http.StatusCreated {
		t.Fatalf("create TCP check failed (%d): %s", tcpCreate.Code, tcpCreate.Body.String())
	}
	var tcpChk checks.Check
	_ = json.Unmarshal(tcpCreate.Body.Bytes(), &tcpChk)
	if !tcpChk.VerifyTLS {
		t.Fatalf("expected non-http check to ignore verify_tls=false on create")
	}
	tcpPatch := env.doJSON(t, http.MethodPatch, "/api/v1/checks/"+tcpChk.ID, map[string]any{
		"verify_tls": false,
	}, env.cookie, "")
	if tcpPatch.Code != http.StatusOK {
		t.Fatalf("patch TCP check failed (%d): %s", tcpPatch.Code, tcpPatch.Body.String())
	}
	var tcpPatched checks.Check
	_ = json.Unmarshal(tcpPatch.Body.Bytes(), &tcpPatched)
	if !tcpPatched.VerifyTLS {
		t.Fatalf("expected non-http check to ignore verify_tls=false on update")
	}
}
