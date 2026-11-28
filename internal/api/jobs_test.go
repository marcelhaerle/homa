package api_test

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"homa/internal/api"
	"homa/internal/auth"
	"homa/internal/automation"
	"homa/internal/db"
	"homa/internal/inventory"
	"homa/internal/jobs"
	"homa/internal/secrets"
	"homa/internal/system"
)

type jobsTestEnv struct {
	handler http.Handler
	conn    *sql.DB
	runner  *jobs.Runner
	cookie  *http.Cookie
}

func newJobsTestEnv(t *testing.T, opts jobs.Options, registerHandlers func(r *jobs.Runner)) jobsTestEnv {
	t.Helper()

	ctx := context.Background()
	conn, err := db.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open in-memory db: %v", err)
	}
	t.Cleanup(func() {
		if closeErr := conn.Close(); closeErr != nil {
			t.Errorf("close db: %v", closeErr)
		}
	})

	sysSvc := system.NewService(db.NewSQLiteSystemRepository(conn), "0.1.0-test")
	authSvc := auth.NewService(db.NewSQLiteAuthRepository(conn))
	invSvc := inventory.NewService(db.NewSQLiteInventoryRepository(conn))
	autoSvc := automation.NewService(db.NewSQLiteAutomationRepository(conn), secrets.NewVault(""), automation.DefaultRegistry(nil))

	jobRepo := db.NewSQLiteJobRepository(conn)
	if opts.WorkerCount == 0 {
		opts.WorkerCount = 2
	}
	if opts.SchedulerInterval == 0 {
		opts.SchedulerInterval = time.Hour // driven deterministically in tests unless overridden
	}
	runner := jobs.NewRunner(jobRepo, opts)
	if registerHandlers != nil {
		registerHandlers(runner)
	}

	if err := runner.Start(ctx); err != nil {
		t.Fatalf("start jobs runner: %v", err)
	}
	t.Cleanup(runner.Stop)

	handler := api.NewServer(api.Dependencies{
		System:     sysSvc,
		Auth:       authSvc,
		Inventory:  invSvc,
		Automation: autoSvc,
		Jobs:       runner,
		StaticFS: fstest.MapFS{
			"index.html": &fstest.MapFile{Data: []byte("<!doctype html><html><body>Homa App</body></html>")},
		},
	}).Handler()

	bootRec := postJSON(t, handler, "/api/v1/auth/bootstrap", map[string]string{
		"email":        "admin@homelab.local",
		"display_name": "Lab Operator",
		"password":     "correct-horse-battery-staple",
	})
	if bootRec.Code != http.StatusCreated {
		t.Fatalf("bootstrap failed: %d %s", bootRec.Code, bootRec.Body.String())
	}
	cookie := findCookie(bootRec.Result().Cookies(), "homa_session")
	if cookie == nil {
		t.Fatalf("expected homa_session cookie")
	}

	return jobsTestEnv{
		handler: handler,
		conn:    conn,
		runner:  runner,
		cookie:  cookie,
	}
}

func waitForJobStatus(t *testing.T, handler http.Handler, cookie *http.Cookie, runID, wantStatus string) map[string]any {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		rec := getRequest(t, handler, "/api/v1/jobs/"+runID, "", cookie)
		if rec.Code == http.StatusOK {
			var detail map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &detail); err == nil {
				runObj, _ := detail["run"].(map[string]any)
				if status, _ := runObj["status"].(string); status == wantStatus {
					return detail
				}
			}
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for job %s to reach status %q", runID, wantStatus)
	return nil
}

func TestJobExecutionPersistenceFilteringAndFailureAudit(t *testing.T) {
	t.Parallel()

	env := newJobsTestEnv(t, jobs.Options{}, func(r *jobs.Runner) {
		r.RegisterHandler("demo_sync", func(ctx context.Context, rc *jobs.RunContext) (map[string]any, error) {
			_ = rc.SetProgress(ctx, 1, 2)
			_ = rc.Log(ctx, jobs.LogLevelInfo, "Inspecting desired state", map[string]any{"step": 1})
			_ = rc.SetProgress(ctx, 2, 2)
			_ = rc.Log(ctx, jobs.LogLevelInfo, "Applied 2 changes", map[string]any{"step": 2})
			return map[string]any{"applied": 2}, nil
		})
		r.RegisterHandler("demo_fail", func(ctx context.Context, rc *jobs.RunContext) (map[string]any, error) {
			_ = rc.Log(ctx, jobs.LogLevelWarn, "Target responded slowly", nil)
			return nil, errors.New("upstream connection refused")
		})
	})

	// 1. Enqueue succeeding job and verify persistence + audit fields.
	createRec := postJSON(t, env.handler, "/api/v1/jobs", map[string]any{
		"job_type":    "demo_sync",
		"target_type": "automation_target",
		"target_name": "technitium-primary",
		"payload":     map[string]any{"zone": "homelab.local"},
	}, env.cookie)
	if createRec.Code != http.StatusAccepted {
		t.Fatalf("POST /api/v1/jobs: expected 202, got %d: %s", createRec.Code, createRec.Body.String())
	}
	var createdRun struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(createRec.Body.Bytes(), &createdRun); err != nil {
		t.Fatalf("decode enqueued run: %v", err)
	}

	detail := waitForJobStatus(t, env.handler, env.cookie, createdRun.ID, jobs.StatusSucceeded)
	runObj := detail["run"].(map[string]any)
	if runObj["trigger_source"] != "manual" {
		t.Errorf("expected trigger_source=manual, got %v", runObj["trigger_source"])
	}
	if runObj["triggered_by_name"] != "Lab Operator" {
		t.Errorf("expected triggered_by_name='Lab Operator', got %v", runObj["triggered_by_name"])
	}
	if runObj["progress_completed"].(float64) != 2 || runObj["progress_total"].(float64) != 2 {
		t.Errorf("expected progress 2/2, got %v/%v", runObj["progress_completed"], runObj["progress_total"])
	}
	summaryObj, _ := runObj["summary"].(map[string]any)
	if summaryObj["applied"].(float64) != 2 {
		t.Errorf("expected summary.applied=2, got %+v", summaryObj)
	}
	logsArr, _ := detail["logs"].([]any)
	if len(logsArr) < 4 {
		t.Fatalf("expected at least 4 audit log entries (start + 2 handler logs + complete), got %d", len(logsArr))
	}

	// 2. Enqueue failing job and verify failed state + error message.
	failRec := postJSON(t, env.handler, "/api/v1/jobs", map[string]any{
		"job_type":    "demo_fail",
		"target_name": "caddy-edge",
	}, env.cookie)
	if failRec.Code != http.StatusAccepted {
		t.Fatalf("POST /api/v1/jobs (fail): expected 202, got %d: %s", failRec.Code, failRec.Body.String())
	}
	var failRun struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(failRec.Body.Bytes(), &failRun)
	failDetail := waitForJobStatus(t, env.handler, env.cookie, failRun.ID, jobs.StatusFailed)
	failRunObj := failDetail["run"].(map[string]any)
	if !strings.Contains(failRunObj["error_message"].(string), "upstream connection refused") {
		t.Errorf("expected error_message to contain upstream connection refused, got %v", failRunObj["error_message"])
	}

	// 3. Filter Job History by type and status.
	listFailed := getRequest(t, env.handler, "/api/v1/jobs?status=failed&job_type=demo_fail", "", env.cookie)
	if listFailed.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/jobs: expected 200, got %d: %s", listFailed.Code, listFailed.Body.String())
	}
	var listResp struct {
		Items []struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		} `json:"items"`
		Total int `json:"total"`
	}
	if err := json.Unmarshal(listFailed.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("decode jobs list: %v", err)
	}
	if listResp.Total != 1 || listResp.Items[0].ID != failRun.ID {
		t.Fatalf("expected 1 failed demo_fail run, got %+v", listResp)
	}
}

func TestStartupRecoveryMarksRunningJobsInterruptedWithAuditNote(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	conn, err := db.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	// Simulate an unclean crash leaving a job stuck in 'running' status in SQLite.
	now := time.Now().UTC().Add(-2 * time.Minute)
	started := now.Add(5 * time.Second)
	repo := db.NewSQLiteJobRepository(conn)
	stuck, err := repo.CreateJobRun(ctx, db.JobRunRecord{
		ID:              "stuck-run-crash-1",
		JobType:         "network_scan",
		Status:          jobs.StatusRunning,
		TargetType:      "scan_profile",
		TargetName:      "LAN 10.0.10.0/24",
		TriggerSource:   jobs.TriggerManual,
		TriggeredByName: "Lab Operator",
		PayloadJSON:     "{}",
		SummaryJSON:     "{}",
		QueuedAt:        now,
		StartedAt:       &started,
		CreatedAt:       now,
		UpdatedAt:       started,
	}, false)
	if err != nil {
		t.Fatalf("seed stuck running job: %v", err)
	}

	// Boot a fresh Runner (simulating server startup) and wire HTTP server.
	runner := jobs.NewRunner(repo, jobs.Options{WorkerCount: 1, SchedulerInterval: time.Hour})
	if err := runner.Start(ctx); err != nil {
		t.Fatalf("start runner for recovery: %v", err)
	}
	t.Cleanup(runner.Stop)

	authSvc := auth.NewService(db.NewSQLiteAuthRepository(conn))
	handler := api.NewServer(api.Dependencies{
		System:     system.NewService(db.NewSQLiteSystemRepository(conn), "0.1.0-test"),
		Auth:       authSvc,
		Inventory:  inventory.NewService(db.NewSQLiteInventoryRepository(conn)),
		Automation: automation.NewService(db.NewSQLiteAutomationRepository(conn), secrets.NewVault(""), automation.DefaultRegistry(nil)),
		Jobs:       runner,
	}).Handler()

	bootRec := postJSON(t, handler, "/api/v1/auth/bootstrap", map[string]string{
		"email":        "admin@homelab.local",
		"display_name": "Lab Operator",
		"password":     "correct-horse-battery-staple",
	})
	cookie := findCookie(bootRec.Result().Cookies(), "homa_session")

	detailRec := getRequest(t, handler, "/api/v1/jobs/"+stuck.ID, "", cookie)
	if detailRec.Code != http.StatusOK {
		t.Fatalf("GET recovered job: expected 200, got %d: %s", detailRec.Code, detailRec.Body.String())
	}

	var detail struct {
		Run struct {
			Status       string  `json:"status"`
			ErrorMessage string  `json:"error_message"`
			FinishedAt   *string `json:"finished_at"`
		} `json:"run"`
		Logs []struct {
			Level   string `json:"level"`
			Message string `json:"message"`
		} `json:"logs"`
	}
	if err := json.Unmarshal(detailRec.Body.Bytes(), &detail); err != nil {
		t.Fatalf("decode recovered job detail: %v", err)
	}
	if detail.Run.Status != jobs.StatusInterrupted {
		t.Fatalf("expected status=interrupted after startup recovery, got %q", detail.Run.Status)
	}
	if detail.Run.FinishedAt == nil {
		t.Errorf("expected finished_at to be populated on recovered interrupted run")
	}
	foundNote := false
	for _, entry := range detail.Logs {
		if entry.Level == jobs.LogLevelWarn && strings.Contains(strings.ToLower(entry.Message), "interrupted") {
			foundNote = true
			break
		}
	}
	if !foundNote {
		t.Fatalf("expected startup recovery warning audit log note, got %+v", detail.Logs)
	}
}

func TestCronSchedulerTriggersRunsAndPreventsOverlappingExecutions(t *testing.T) {
	t.Parallel()

	startedCh := make(chan string, 4)
	releaseCh := make(chan struct{})
	var releaseOnce sync.Once

	baseTime := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	currentTime := baseTime
	nowFunc := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return currentTime
	}

	env := newJobsTestEnv(t, jobs.Options{NowFunc: nowFunc, WorkerCount: 2}, func(r *jobs.Runner) {
		r.RegisterHandler("scheduled_scan", func(ctx context.Context, rc *jobs.RunContext) (map[string]any, error) {
			startedCh <- rc.Run().ID
			select {
			case <-releaseCh:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			_ = rc.Log(ctx, jobs.LogLevelInfo, "Scan finished", nil)
			return map[string]any{"hosts": 5}, nil
		})
	})

	// Reject invalid cron expression with 422.
	badCronRec := postJSON(t, env.handler, "/api/v1/jobs/schedules", map[string]any{
		"name":       "bad-cron",
		"job_type":   "scheduled_scan",
		"target_key": "profile:lan",
		"cron_expr":  "not a cron",
	}, env.cookie)
	if badCronRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for invalid cron_expr, got %d: %s", badCronRec.Code, badCronRec.Body.String())
	}

	// Create valid every-5-minute cron schedule.
	createSchedRec := postJSON(t, env.handler, "/api/v1/jobs/schedules", map[string]any{
		"name":       "lan-5m-scan",
		"job_type":   "scheduled_scan",
		"target_key": "profile:lan-10",
		"cron_expr":  "*/5 * * * *",
		"payload":    map[string]any{"target_name": "LAN 10.0.10.0/24"},
	}, env.cookie)
	if createSchedRec.Code != http.StatusCreated {
		t.Fatalf("POST /api/v1/jobs/schedules: expected 201, got %d: %s", createSchedRec.Code, createSchedRec.Body.String())
	}
	var sched struct {
		ID        string `json:"id"`
		NextRunAt string `json:"next_run_at"`
	}
	if err := json.Unmarshal(createSchedRec.Body.Bytes(), &sched); err != nil {
		t.Fatalf("decode schedule: %v", err)
	}

	// Verify Sunday=7 day-of-week range (5-7) is accepted cleanly.
	weekendSchedRec := postJSON(t, env.handler, "/api/v1/jobs/schedules", map[string]any{
		"name":       "weekend-scan",
		"job_type":   "scheduled_scan",
		"target_key": "profile:weekend",
		"cron_expr":  "0 3 * * 5-7",
		"enabled":    false,
	}, env.cookie)
	if weekendSchedRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 for cron_expr '0 3 * * 5-7', got %d: %s", weekendSchedRec.Code, weekendSchedRec.Body.String())
	}

	// Tick #1 at 12:05:00.250Z (sub-second offset!) -> must still fire the 12:05:00Z schedule!
	firstTick := baseTime.Add(5*time.Minute + 250*time.Millisecond)
	triggered, err := env.runner.TickScheduler(t.Context(), firstTick)
	if err != nil {
		t.Fatalf("first TickScheduler: %v", err)
	}
	if triggered != 1 {
		t.Fatalf("expected 1 scheduled run triggered at 12:05, got %d", triggered)
	}

	var firstRunID string
	select {
	case firstRunID = <-startedCh:
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for first scheduled run to start")
	}

	// Tick #2 at 12:10:00 WHILE first run is still running -> overlap MUST be prevented!
	secondTick := baseTime.Add(10 * time.Minute)
	triggeredOverlap, err := env.runner.TickScheduler(t.Context(), secondTick)
	if err != nil {
		t.Fatalf("overlap TickScheduler: %v", err)
	}
	if triggeredOverlap != 0 {
		t.Fatalf("expected 0 runs triggered while previous run for same target_key is active, got %d", triggeredOverlap)
	}

	// Release first run and wait for completion.
	releaseOnce.Do(func() { close(releaseCh) })
	firstDetail := waitForJobStatus(t, env.handler, env.cookie, firstRunID, jobs.StatusSucceeded)
	firstRunObj := firstDetail["run"].(map[string]any)
	if firstRunObj["trigger_source"] != "schedule" || firstRunObj["schedule_name"] != "lan-5m-scan" {
		t.Fatalf("expected schedule metadata on triggered run, got %+v", firstRunObj)
	}

	// Tick #3 at 12:15:00 after first run completed -> triggers second run cleanly!
	thirdTick := baseTime.Add(15 * time.Minute)
	triggeredAfter, err := env.runner.TickScheduler(t.Context(), thirdTick)
	if err != nil {
		t.Fatalf("third TickScheduler: %v", err)
	}
	if triggeredAfter != 1 {
		t.Fatalf("expected 1 run triggered after previous run finished, got %d", triggeredAfter)
	}
	select {
	case secondRunID := <-startedCh:
		waitForJobStatus(t, env.handler, env.cookie, secondRunID, jobs.StatusSucceeded)
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for second scheduled run to start")
	}

	// Delete schedule.
	delRec := doRequest(t, env.handler, http.MethodDelete, "/api/v1/jobs/schedules/"+sched.ID, nil, "", env.cookie)
	if delRec.Code != http.StatusNoContent {
		t.Fatalf("DELETE schedule: expected 204, got %d", delRec.Code)
	}
}

func TestAuthenticatedSSEStreamsLiveLogsProgressStatusAndCleansUpOnDisconnect(t *testing.T) {
	t.Parallel()

	gate := make(chan struct{})
	env := newJobsTestEnv(t, jobs.Options{WorkerCount: 2}, func(r *jobs.Runner) {
		r.RegisterHandler("live_stream_job", func(ctx context.Context, rc *jobs.RunContext) (map[string]any, error) {
			<-gate
			_ = rc.SetProgress(ctx, 1, 2)
			_ = rc.Log(ctx, jobs.LogLevelInfo, "SSE live line 1", map[string]any{"host": "10.0.10.2"})
			_ = rc.SetProgress(ctx, 2, 2)
			_ = rc.Log(ctx, jobs.LogLevelInfo, "SSE live line 2", nil)
			return map[string]any{"ok": true}, nil
		})
	})

	srv := httptest.NewServer(env.handler)
	t.Cleanup(srv.Close)

	// Enqueue job (blocked behind gate until SSE client connects).
	createRec := postJSON(t, env.handler, "/api/v1/jobs", map[string]any{
		"job_type":    "live_stream_job",
		"target_name": "technitium-primary",
	}, env.cookie)
	if createRec.Code != http.StatusAccepted {
		t.Fatalf("enqueue live job: %d %s", createRec.Code, createRec.Body.String())
	}
	var run struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(createRec.Body.Bytes(), &run)

	// 1. Unauthenticated SSE request must be rejected with 401.
	unauthReq, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+"/api/v1/jobs/"+run.ID+"/events", nil)
	if err != nil {
		t.Fatalf("new unauth sse req: %v", err)
	}
	unauthResp, err := srv.Client().Do(unauthReq)
	if err != nil {
		t.Fatalf("do unauth sse req: %v", err)
	}
	_ = unauthResp.Body.Close()
	if unauthResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on unauthenticated SSE stream, got %d", unauthResp.StatusCode)
	}

	// 2. Connect authenticated SSE client to the run stream.
	sseCtx, cancelSSE := context.WithCancel(t.Context())
	defer cancelSSE()

	sseReq, err := http.NewRequestWithContext(sseCtx, http.MethodGet, srv.URL+"/api/v1/jobs/"+run.ID+"/events", nil)
	if err != nil {
		t.Fatalf("new sse req: %v", err)
	}
	sseReq.AddCookie(env.cookie)

	resp, err := srv.Client().Do(sseReq)
	if err != nil {
		t.Fatalf("connect SSE stream: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		t.Fatalf("expected 200 on authenticated SSE stream, got %d", resp.StatusCode)
	}
	if !strings.Contains(resp.Header.Get("Content-Type"), "text/event-stream") {
		_ = resp.Body.Close()
		t.Fatalf("expected text/event-stream Content-Type, got %q", resp.Header.Get("Content-Type"))
	}

	// Wait briefly to confirm subscriber is registered, then release the job gate.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && env.runner.Broker().RunSubscriberCount(run.ID) == 0 {
		time.Sleep(10 * time.Millisecond)
	}
	if env.runner.Broker().RunSubscriberCount(run.ID) != 1 {
		t.Fatalf("expected 1 active SSE subscriber, got %d", env.runner.Broker().RunSubscriberCount(run.ID))
	}
	close(gate)

	// Read SSE frames until terminal succeeded status arrives.
	scanner := bufio.NewScanner(resp.Body)
	var (
		gotSnapshot bool
		gotProgress bool
		gotLine1    bool
		gotLine2    bool
		gotTerminal bool
		curEvent    string
	)
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		for scanner.Scan() {
			line := scanner.Text()
			if strings.HasPrefix(line, "event: ") {
				curEvent = strings.TrimSpace(strings.TrimPrefix(line, "event: "))
				continue
			}
			if strings.HasPrefix(line, "data: ") {
				data := strings.TrimPrefix(line, "data: ")
				switch curEvent {
				case "snapshot":
					gotSnapshot = true
				case "progress":
					if strings.Contains(data, `"progress_completed":2`) {
						gotProgress = true
					}
				case "log":
					if strings.Contains(data, "SSE live line 1") {
						gotLine1 = true
					}
					if strings.Contains(data, "SSE live line 2") {
						gotLine2 = true
					}
				case "status":
					if strings.Contains(data, `"status":"succeeded"`) {
						gotTerminal = true
						return
					}
				}
			}
		}
	}()

	select {
	case <-readDone:
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for SSE events (snapshot=%v progress=%v line1=%v line2=%v terminal=%v)",
			gotSnapshot, gotProgress, gotLine1, gotLine2, gotTerminal)
	}

	if !gotSnapshot || !gotProgress || !gotLine1 || !gotLine2 || !gotTerminal {
		t.Fatalf("missing expected SSE events: snapshot=%v progress=%v line1=%v line2=%v terminal=%v",
			gotSnapshot, gotProgress, gotLine1, gotLine2, gotTerminal)
	}

	// Disconnect client and verify subscription is cleaned up cleanly.
	cancelSSE()
	_ = resp.Body.Close()

	cleanupDeadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(cleanupDeadline) && env.runner.Broker().RunSubscriberCount(run.ID) > 0 {
		time.Sleep(10 * time.Millisecond)
	}
	if remaining := env.runner.Broker().RunSubscriberCount(run.ID); remaining != 0 {
		t.Fatalf("expected 0 leaked SSE subscribers after client disconnect, got %d", remaining)
	}

	// 3. Verify Last-Event-ID cursor skips already-seen log entries on reconnect.
	detailRec := getRequest(t, env.handler, "/api/v1/jobs/"+run.ID, "", env.cookie)
	var detail struct {
		Logs []struct {
			ID int64 `json:"id"`
		} `json:"logs"`
	}
	_ = json.Unmarshal(detailRec.Body.Bytes(), &detail)
	if len(detail.Logs) < 2 {
		t.Fatalf("expected at least 2 logs to test cursor replay, got %d", len(detail.Logs))
	}
	cursorID := detail.Logs[len(detail.Logs)-2].ID

	// Also verify Bearer API token with read scope can stream SSE cleanly.
	readTokRec := postJSON(t, env.handler, "/api/v1/auth/tokens", map[string]any{
		"name":   "sse-reader",
		"scopes": []string{"read"},
	}, env.cookie)
	var readTok struct {
		Secret string `json:"secret"`
	}
	_ = json.Unmarshal(readTokRec.Body.Bytes(), &readTok)

	replayCtx, cancelReplay := context.WithCancel(t.Context())
	defer cancelReplay()
	replayReq, err := http.NewRequestWithContext(replayCtx, http.MethodGet, srv.URL+"/api/v1/jobs/"+run.ID+"/events", nil)
	if err != nil {
		t.Fatalf("new replay req: %v", err)
	}
	replayReq.Header.Set("Authorization", "Bearer "+readTok.Secret)
	replayReq.Header.Set("Last-Event-ID", strings.TrimSpace(json.Number(string(rune('0'))).String()))
	// Use explicit decimal string for cursorID:
	replayReq.Header.Set("Last-Event-ID", strconv.FormatInt(cursorID, 10))

	replayResp, err := srv.Client().Do(replayReq)
	if err != nil {
		t.Fatalf("connect bearer replay SSE: %v", err)
	}
	if replayResp.StatusCode != http.StatusOK {
		_ = replayResp.Body.Close()
		t.Fatalf("expected 200 on bearer SSE replay, got %d", replayResp.StatusCode)
	}
	replayScanner := bufio.NewScanner(replayResp.Body)
	replayedLogIDs := make([]string, 0)
	replayDone := make(chan struct{})
	go func() {
		defer close(replayDone)
		for replayScanner.Scan() {
			line := replayScanner.Text()
			if strings.HasPrefix(line, "id: ") {
				replayedLogIDs = append(replayedLogIDs, strings.TrimSpace(strings.TrimPrefix(line, "id: ")))
				return
			}
		}
	}()
	select {
	case <-replayDone:
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for cursor-replayed log event")
	}
	cancelReplay()
	_ = replayResp.Body.Close()

	wantNextID := strconv.FormatInt(detail.Logs[len(detail.Logs)-1].ID, 10)
	if len(replayedLogIDs) != 1 || replayedLogIDs[0] != wantNextID {
		t.Fatalf("expected Last-Event-ID=%d to replay only log id %s, got %v", cursorID, wantNextID, replayedLogIDs)
	}
}
