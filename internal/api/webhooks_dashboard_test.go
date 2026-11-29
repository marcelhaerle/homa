package api_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"homa/internal/api"
	"homa/internal/auth"
	"homa/internal/automation"
	"homa/internal/db"
	"homa/internal/discovery"
	"homa/internal/inventory"
	"homa/internal/jobs"
	"homa/internal/secrets"
	"homa/internal/system"
	"homa/internal/webhooks"
)

type webhookDashboardTestEnv struct {
	handler    http.Handler
	conn       *sql.DB
	cookie     *http.Cookie
	invSvc     *inventory.Service
	autoSvc    *automation.Service
	discSvc    *discovery.Service
	jobRunner  *jobs.Runner
	webhookSvc *webhooks.Service
	prober     *fakeNetProber
}

type webhookTestOpts struct {
	masterKey              string
	retryBaseDelay         time.Duration
	requestTimeoutOverride time.Duration
}

func newWebhookDashboardTestEnv(t *testing.T, opts webhookTestOpts) webhookDashboardTestEnv {
	t.Helper()

	ctx := context.Background()
	conn, err := db.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open in-memory db: %v", err)
	}

	sysSvc := system.NewService(db.NewSQLiteSystemRepository(conn), "0.1.0-test")
	authSvc := auth.NewService(db.NewSQLiteAuthRepository(conn))
	invSvc := inventory.NewService(db.NewSQLiteInventoryRepository(conn))
	vault := secrets.NewVault(opts.masterKey)
	autoRepo := db.NewSQLiteAutomationRepository(conn)
	autoSvc := automation.NewService(autoRepo, vault, automation.DefaultRegistry(nil))
	jobRunner := jobs.NewRunner(db.NewSQLiteJobRepository(conn), jobs.Options{
		WorkerCount:       2,
		SchedulerInterval: time.Hour,
	})
	autoSvc.ConfigureEngine(invSvc, jobRunner)

	prober := newFakeNetProber()
	discSvc := discovery.NewService(db.NewSQLiteDiscoveryRepository(conn), discovery.DefaultRegistry(prober))
	discSvc.ConfigureEngine(invSvc, jobRunner)

	retryDelay := opts.retryBaseDelay
	if retryDelay <= 0 {
		retryDelay = 10 * time.Millisecond
	}
	webhookSvc := webhooks.NewService(db.NewSQLiteWebhookRepository(conn), vault, webhooks.Options{
		WorkerCount:            4,
		RetryBaseDelay:         retryDelay,
		RequestTimeoutOverride: opts.requestTimeoutOverride,
	})
	webhookSvc.Start(ctx)
	autoSvc.SetEventHook(webhookSvc.Emit)
	discSvc.SetEventHook(webhookSvc.Emit)

	if err := jobRunner.Start(ctx); err != nil {
		t.Fatalf("start job runner: %v", err)
	}

	t.Cleanup(func() {
		jobRunner.Stop()
		webhookSvc.Stop()
		if closeErr := conn.Close(); closeErr != nil {
			t.Errorf("close db: %v", closeErr)
		}
	})

	handler := api.NewServer(api.Dependencies{
		System:     sysSvc,
		Auth:       authSvc,
		Inventory:  invSvc,
		Automation: autoSvc,
		Discovery:  discSvc,
		Jobs:       jobRunner,
		Webhooks:   webhookSvc,
		StaticFS: fstest.MapFS{
			"index.html": &fstest.MapFile{Data: []byte("<!doctype html><html><body>Homa</body></html>")},
		},
	}).Handler()

	cookie := bootstrapTestAdmin(t, handler)

	return webhookDashboardTestEnv{
		handler:    handler,
		conn:       conn,
		cookie:     cookie,
		invSvc:     invSvc,
		autoSvc:    autoSvc,
		discSvc:    discSvc,
		jobRunner:  jobRunner,
		webhookSvc: webhookSvc,
		prober:     prober,
	}
}

type capturedWebhookReq struct {
	Method  string
	Path    string
	Headers http.Header
	Body    string
}

func waitForCondition(t *testing.T, timeout time.Duration, desc string, fn func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if fn() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", desc)
}

func TestWebhookSubscriptionCRUDMaskingAndValidation(t *testing.T) {
	t.Parallel()

	t.Run("creates, lists, updates, enables/disables, encrypts secrets, and deletes webhooks", func(t *testing.T) {
		t.Parallel()
		env := newWebhookDashboardTestEnv(t, webhookTestOpts{masterKey: generateTestHexKey(t)})

		// Create webhook with encrypted secret and custom header.
		createRec := postJSON(t, env.handler, "/api/v1/webhooks", map[string]any{
			"name":             "Homelab Alerts",
			"url":              "https://alerts.homelab.local/hook",
			"payload_format":   "generic_json",
			"events":           []string{"discovery.new_items", "automation.drift_detected"},
			"auth_header_name": "X-Webhook-Token",
			"secret":           "super-secret-hook-token-123",
			"timeout_seconds":  8,
			"max_retries":      2,
		}, env.cookie)
		if createRec.Code != http.StatusCreated {
			t.Fatalf("expected 201, got %d: %s", createRec.Code, createRec.Body.String())
		}

		var created webhooks.Webhook
		if err := json.Unmarshal(createRec.Body.Bytes(), &created); err != nil {
			t.Fatalf("decode created webhook: %v", err)
		}
		if created.Name != "Homelab Alerts" || !created.Enabled || !created.SecretConfigured {
			t.Fatalf("unexpected created webhook: %+v", created)
		}
		if created.SecretMasked != "••••••••" {
			t.Fatalf("expected masked secret placeholder, got %q", created.SecretMasked)
		}
		if strings.Contains(createRec.Body.String(), "super-secret-hook-token-123") {
			t.Fatalf("plaintext secret leaked in API response: %s", createRec.Body.String())
		}

		// Verify ciphertext in SQLite is encrypted (not plaintext).
		var storedCiphertext string
		if err := env.conn.QueryRowContext(context.Background(), `SELECT secret_ciphertext FROM webhooks WHERE id = ?`, created.ID).Scan(&storedCiphertext); err != nil {
			t.Fatalf("query stored ciphertext: %v", err)
		}
		if !strings.HasPrefix(storedCiphertext, "v1:") || strings.Contains(storedCiphertext, "super-secret-hook-token-123") {
			t.Fatalf("expected encrypted v1: ciphertext in SQLite, got %q", storedCiphertext)
		}

		// Duplicate name returns 409 Conflict.
		dupRec := postJSON(t, env.handler, "/api/v1/webhooks", map[string]any{
			"name":   "Homelab Alerts",
			"url":    "https://other.homelab.local/hook",
			"events": []string{"automation.apply_failed"},
		}, env.cookie)
		if dupRec.Code != http.StatusConflict {
			t.Fatalf("expected 409 for duplicate name, got %d: %s", dupRec.Code, dupRec.Body.String())
		}

		// List webhooks returns vault_configured=true and masked entry.
		listRec := getRequest(t, env.handler, "/api/v1/webhooks", "", env.cookie)
		if listRec.Code != http.StatusOK {
			t.Fatalf("expected 200 list, got %d: %s", listRec.Code, listRec.Body.String())
		}
		var listResp webhooks.WebhookListResponse
		if err := json.Unmarshal(listRec.Body.Bytes(), &listResp); err != nil {
			t.Fatalf("decode list response: %v", err)
		}
		if !listResp.VaultConfigured || len(listResp.Webhooks) != 1 {
			t.Fatalf("unexpected list response: %+v", listResp)
		}

		// Partial PATCH disables webhook and updates events without clearing existing secret.
		patchRec := doRequest(t, env.handler, http.MethodPatch, "/api/v1/webhooks/"+created.ID, map[string]any{
			"enabled": false,
			"events":  []string{"automation.apply_succeeded", "automation.apply_failed"},
		}, "", env.cookie)
		if patchRec.Code != http.StatusOK {
			t.Fatalf("expected 200 patch, got %d: %s", patchRec.Code, patchRec.Body.String())
		}
		var patched webhooks.Webhook
		if err := json.Unmarshal(patchRec.Body.Bytes(), &patched); err != nil {
			t.Fatalf("decode patched webhook: %v", err)
		}
		if patched.Enabled || !patched.SecretConfigured || len(patched.Events) != 2 {
			t.Fatalf("unexpected patched webhook: %+v", patched)
		}

		// Clear secret explicitly via clear_secret=true.
		clearRec := doRequest(t, env.handler, http.MethodPatch, "/api/v1/webhooks/"+created.ID, map[string]any{
			"clear_secret": true,
		}, "", env.cookie)
		if clearRec.Code != http.StatusOK {
			t.Fatalf("expected 200 clear secret, got %d: %s", clearRec.Code, clearRec.Body.String())
		}
		var cleared webhooks.Webhook
		if err := json.Unmarshal(clearRec.Body.Bytes(), &cleared); err != nil {
			t.Fatalf("decode cleared webhook: %v", err)
		}
		if cleared.SecretConfigured || cleared.SecretMasked != "" {
			t.Fatalf("expected cleared secret, got %+v", cleared)
		}

		// Delete webhook returns 204 and subsequent GET returns 404.
		delRec := deleteRequest(t, env.handler, "/api/v1/webhooks/"+created.ID, "", env.cookie)
		if delRec.Code != http.StatusNoContent {
			t.Fatalf("expected 204 delete, got %d: %s", delRec.Code, delRec.Body.String())
		}
		getRec := getRequest(t, env.handler, "/api/v1/webhooks/"+created.ID, "", env.cookie)
		if getRec.Code != http.StatusNotFound {
			t.Fatalf("expected 404 after delete, got %d", getRec.Code)
		}
	})

	t.Run("missing HOMA_MASTER_KEY blocks saving secret cleanly while allowing secretless webhooks", func(t *testing.T) {
		t.Parallel()
		env := newWebhookDashboardTestEnv(t, webhookTestOpts{masterKey: ""})

		// Secretless webhook succeeds even without vault key.
		okRec := postJSON(t, env.handler, "/api/v1/webhooks", map[string]any{
			"name":   "Open ntfy",
			"url":    "http://ntfy.local/homelab",
			"events": []string{"discovery.new_items"},
		}, env.cookie)
		if okRec.Code != http.StatusCreated {
			t.Fatalf("expected 201 for secretless webhook, got %d: %s", okRec.Code, okRec.Body.String())
		}

		// Webhook with secret fails with actionable 400 when vault is unconfigured.
		failRec := postJSON(t, env.handler, "/api/v1/webhooks", map[string]any{
			"name":   "Protected Hook",
			"url":    "http://ntfy.local/protected",
			"events": []string{"discovery.new_items"},
			"secret": "tk_secret_value",
		}, env.cookie)
		if failRec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 when vault unconfigured, got %d: %s", failRec.Code, failRec.Body.String())
		}
		if !strings.Contains(failRec.Body.String(), "HOMA_MASTER_KEY") {
			t.Fatalf("expected actionable HOMA_MASTER_KEY message, got %s", failRec.Body.String())
		}
	})
}

func TestWebhookPayloadFormatsTestFireAndDeliveryHistory(t *testing.T) {
	t.Parallel()

	env := newWebhookDashboardTestEnv(t, webhookTestOpts{masterKey: generateTestHexKey(t)})

	var (
		mu       sync.Mutex
		captured = make(map[string]capturedWebhookReq)
	)
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bodyBytes, _ := io.ReadAll(r.Body)
		mu.Lock()
		captured[r.URL.Path] = capturedWebhookReq{
			Method:  r.Method,
			Path:    r.URL.Path,
			Headers: r.Header.Clone(),
			Body:    string(bodyBytes),
		}
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer receiver.Close()

	cases := []struct {
		name           string
		path           string
		format         string
		authHeaderName string
		secret         string
	}{
		{
			name:   "Generic JSON HMAC",
			path:   "/generic",
			format: "generic_json",
			secret: "hmac-signing-key",
		},
		{
			name:   "ntfy Topic",
			path:   "/ntfy-topic",
			format: "ntfy",
			secret: "tk_ntfy_token",
		},
		{
			name:   "Discord Channel",
			path:   "/discord",
			format: "discord",
		},
		{
			name:   "Gotify App",
			path:   "/gotify",
			format: "gotify",
			secret: "gotify-app-token",
		},
		{
			name:           "Custom Header JSON",
			path:           "/custom-header",
			format:         "generic_json",
			authHeaderName: "X-Custom-Auth",
			secret:         "custom-secret-val",
		},
	}

	for _, tc := range cases {
		createRec := postJSON(t, env.handler, "/api/v1/webhooks", map[string]any{
			"name":             tc.name,
			"url":              receiver.URL + tc.path,
			"payload_format":   tc.format,
			"events":           []string{"discovery.new_items"},
			"auth_header_name": tc.authHeaderName,
			"secret":           tc.secret,
		}, env.cookie)
		if createRec.Code != http.StatusCreated {
			t.Fatalf("create %s: %d %s", tc.name, createRec.Code, createRec.Body.String())
		}
		var hook webhooks.Webhook
		if err := json.Unmarshal(createRec.Body.Bytes(), &hook); err != nil {
			t.Fatalf("decode %s: %v", tc.name, err)
		}

		testRec := postJSON(t, env.handler, "/api/v1/webhooks/"+hook.ID+"/test", nil, env.cookie)
		if testRec.Code != http.StatusOK {
			t.Fatalf("test-fire %s: %d %s", tc.name, testRec.Code, testRec.Body.String())
		}
		var delivery webhooks.WebhookDelivery
		if err := json.Unmarshal(testRec.Body.Bytes(), &delivery); err != nil {
			t.Fatalf("decode delivery %s: %v", tc.name, err)
		}
		if delivery.Status != webhooks.DeliveryStatusSucceeded || !delivery.IsTest || delivery.Attempts != 1 {
			t.Fatalf("unexpected test delivery for %s: %+v", tc.name, delivery)
		}
		if delivery.HTTPStatus == nil || *delivery.HTTPStatus != http.StatusOK {
			t.Fatalf("expected HTTP 200 status for %s, got %+v", tc.name, delivery.HTTPStatus)
		}

		// Verify delivery persisted in history endpoint.
		histRec := getRequest(t, env.handler, "/api/v1/webhooks/"+hook.ID+"/deliveries", "", env.cookie)
		if histRec.Code != http.StatusOK {
			t.Fatalf("list deliveries %s: %d %s", tc.name, histRec.Code, histRec.Body.String())
		}
		var hist webhooks.WebhookDeliveryListResult
		if err := json.Unmarshal(histRec.Body.Bytes(), &hist); err != nil {
			t.Fatalf("decode history %s: %v", tc.name, err)
		}
		if hist.Total != 1 || len(hist.Items) != 1 || hist.Items[0].ID != delivery.ID {
			t.Fatalf("expected 1 persisted delivery for %s, got %+v", tc.name, hist)
		}
	}

	mu.Lock()
	defer mu.Unlock()

	// Verify Generic JSON + HMAC-SHA256 signature.
	gen := captured["/generic"]
	if gen.Headers.Get("X-Homa-Event") != webhooks.EventWebhookTest {
		t.Fatalf("expected X-Homa-Event=webhook.test, got %q", gen.Headers.Get("X-Homa-Event"))
	}
	mac := hmac.New(sha256.New, []byte("hmac-signing-key"))
	_, _ = mac.Write([]byte(gen.Body))
	wantSig := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	if gen.Headers.Get("X-Homa-Signature-256") != wantSig {
		t.Fatalf("expected HMAC %q, got %q", wantSig, gen.Headers.Get("X-Homa-Signature-256"))
	}
	var genJSON map[string]any
	if err := json.Unmarshal([]byte(gen.Body), &genJSON); err != nil {
		t.Fatalf("invalid generic JSON body: %v", err)
	}
	if genJSON["source"] != "homa" || genJSON["event"] != webhooks.EventWebhookTest {
		t.Fatalf("unexpected generic JSON payload: %+v", genJSON)
	}

	// Verify ntfy plain text + Title/Priority/Tags + Bearer auth.
	ntfy := captured["/ntfy-topic"]
	if !strings.HasPrefix(ntfy.Headers.Get("Content-Type"), "text/plain") {
		t.Fatalf("expected text/plain for ntfy, got %q", ntfy.Headers.Get("Content-Type"))
	}
	if ntfy.Headers.Get("Authorization") != "Bearer tk_ntfy_token" {
		t.Fatalf("expected Bearer auth for ntfy, got %q", ntfy.Headers.Get("Authorization"))
	}
	if ntfy.Headers.Get("Title") == "" || ntfy.Headers.Get("Priority") != "3" || !strings.Contains(ntfy.Headers.Get("Tags"), "homa") {
		t.Fatalf("unexpected ntfy headers: %+v", ntfy.Headers)
	}

	// Verify Discord embeds payload.
	disc := captured["/discord"]
	var discJSON map[string]any
	if err := json.Unmarshal([]byte(disc.Body), &discJSON); err != nil {
		t.Fatalf("invalid discord JSON: %v", err)
	}
	embeds, ok := discJSON["embeds"].([]any)
	if !ok || len(embeds) != 1 || discJSON["username"] != "Homa" {
		t.Fatalf("unexpected discord payload: %+v", discJSON)
	}

	// Verify Gotify message payload + X-Gotify-Key.
	gotify := captured["/gotify"]
	if gotify.Headers.Get("X-Gotify-Key") != "gotify-app-token" {
		t.Fatalf("expected X-Gotify-Key header, got %q", gotify.Headers.Get("X-Gotify-Key"))
	}
	var gotifyJSON map[string]any
	if err := json.Unmarshal([]byte(gotify.Body), &gotifyJSON); err != nil {
		t.Fatalf("invalid gotify JSON: %v", err)
	}
	if gotifyJSON["title"] == "" || gotifyJSON["message"] == "" {
		t.Fatalf("unexpected gotify payload: %+v", gotifyJSON)
	}

	// Verify custom auth_header_name override.
	custom := captured["/custom-header"]
	if custom.Headers.Get("X-Custom-Auth") != "custom-secret-val" {
		t.Fatalf("expected custom auth header X-Custom-Auth, got %q", custom.Headers.Get("X-Custom-Auth"))
	}
}

func TestWebhookAsyncRetriesTimeoutAndNonBlockingDispatch(t *testing.T) {
	t.Parallel()

	env := newWebhookDashboardTestEnv(t, webhookTestOpts{
		masterKey:              generateTestHexKey(t),
		retryBaseDelay:         10 * time.Millisecond,
		requestTimeoutOverride: 80 * time.Millisecond,
	})

	var retryAttempts atomic.Int32
	flakyServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n := retryAttempts.Add(1)
		if n < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("temporary outage"))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("recovered"))
	}))
	defer flakyServer.Close()

	slowRelease := make(chan struct{})
	slowServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-slowRelease:
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer func() {
		close(slowRelease)
		slowServer.Close()
	}()

	var badReqAttempts atomic.Int32
	badReqServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		badReqAttempts.Add(1)
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte("invalid payload"))
	}))
	defer badReqServer.Close()

	var disabledHits atomic.Int32
	disabledServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		disabledHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer disabledServer.Close()

	createHook := func(name, url string, enabled bool, maxRetries int) webhooks.Webhook {
		rec := postJSON(t, env.handler, "/api/v1/webhooks", map[string]any{
			"name":        name,
			"url":         url,
			"events":      []string{webhooks.EventAutomationDriftDetected},
			"enabled":     enabled,
			"max_retries": maxRetries,
		}, env.cookie)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create %s: %d %s", name, rec.Code, rec.Body.String())
		}
		var w webhooks.Webhook
		if err := json.Unmarshal(rec.Body.Bytes(), &w); err != nil {
			t.Fatalf("decode %s: %v", name, err)
		}
		return w
	}

	flakyHook := createHook("Flaky Endpoint", flakyServer.URL, true, 3)
	slowHook := createHook("Slow Endpoint", slowServer.URL, true, 1)
	badReqHook := createHook("BadReq Endpoint", badReqServer.URL, true, 3)
	_ = createHook("Disabled Endpoint", disabledServer.URL, false, 1)

	// Emit must return immediately (non-blocking even with slow endpoint).
	start := time.Now()
	env.webhookSvc.Emit(webhooks.Event{
		Type:     webhooks.EventAutomationDriftDetected,
		Title:    "Drift detected",
		Message:  "External DNS record drift detected.",
		Severity: webhooks.SeverityWarning,
	})
	if elapsed := time.Since(start); elapsed > 50*time.Millisecond {
		t.Fatalf("Emit blocked caller for %v", elapsed)
	}

	// Wait for flaky endpoint to succeed after 3 attempts.
	waitForCondition(t, 3*time.Second, "flaky webhook recovery", func() bool {
		rec := getRequest(t, env.handler, "/api/v1/webhooks/"+flakyHook.ID+"/deliveries", "", env.cookie)
		var list webhooks.WebhookDeliveryListResult
		_ = json.Unmarshal(rec.Body.Bytes(), &list)
		return len(list.Items) == 1 && list.Items[0].Status == webhooks.DeliveryStatusSucceeded
	})
	if got := retryAttempts.Load(); got != 3 {
		t.Fatalf("expected 3 attempts on flaky server, got %d", got)
	}

	// Wait for slow endpoint to time out and record failed delivery after 1 + 1 retries = 2 attempts.
	waitForCondition(t, 3*time.Second, "slow webhook timeout failure", func() bool {
		rec := getRequest(t, env.handler, "/api/v1/webhooks/"+slowHook.ID+"/deliveries", "", env.cookie)
		var list webhooks.WebhookDeliveryListResult
		_ = json.Unmarshal(rec.Body.Bytes(), &list)
		return len(list.Items) == 1 && list.Items[0].Status == webhooks.DeliveryStatusFailed
	})
	slowHistRec := getRequest(t, env.handler, "/api/v1/webhooks/"+slowHook.ID+"/deliveries", "", env.cookie)
	var slowHist webhooks.WebhookDeliveryListResult
	_ = json.Unmarshal(slowHistRec.Body.Bytes(), &slowHist)
	if slowHist.Items[0].Attempts != 2 {
		t.Fatalf("expected 2 timeout attempts (1 + 1 retry), got %d", slowHist.Items[0].Attempts)
	}

	// Wait for permanent 400 to fail without retrying (attempts == 1).
	waitForCondition(t, 3*time.Second, "400 permanent failure", func() bool {
		rec := getRequest(t, env.handler, "/api/v1/webhooks/"+badReqHook.ID+"/deliveries", "", env.cookie)
		var list webhooks.WebhookDeliveryListResult
		_ = json.Unmarshal(rec.Body.Bytes(), &list)
		return len(list.Items) == 1 && list.Items[0].Status == webhooks.DeliveryStatusFailed
	})
	if got := badReqAttempts.Load(); got != 1 {
		t.Fatalf("expected 1 attempt on non-retryable 400, got %d", got)
	}

	// Disabled webhook must never be invoked.
	if got := disabledHits.Load(); got != 0 {
		t.Fatalf("expected 0 hits on disabled webhook, got %d", got)
	}
}

func TestEndToEndDiscoveryAndAutomationWebhookTriggersAndDashboardSummary(t *testing.T) {
	t.Parallel()

	env := newWebhookDashboardTestEnv(t, webhookTestOpts{
		masterKey:      generateTestHexKey(t),
		retryBaseDelay: 10 * time.Millisecond,
	})

	// Capture all async webhook events delivered to local httptest.Server.
	var (
		eventsMu       sync.Mutex
		receivedEvents = make([]map[string]any, 0)
	)
	webhookReceiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		eventsMu.Lock()
		receivedEvents = append(receivedEvents, body)
		eventsMu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer webhookReceiver.Close()

	hasEvent := func(eventType string) bool {
		eventsMu.Lock()
		defer eventsMu.Unlock()
		for _, ev := range receivedEvents {
			if ev["event"] == eventType {
				return true
			}
		}
		return false
	}

	// Subscribe to all 4 lifecycle event types.
	hookRec := postJSON(t, env.handler, "/api/v1/webhooks", map[string]any{
		"name":           "All Lab Events",
		"url":            webhookReceiver.URL,
		"payload_format": "generic_json",
		"events": []string{
			webhooks.EventDiscoveryNewItems,
			webhooks.EventAutomationDriftDetected,
			webhooks.EventAutomationApplySucceeded,
			webhooks.EventAutomationApplyFailed,
		},
	}, env.cookie)
	if hookRec.Code != http.StatusCreated {
		t.Fatalf("create webhook: %d %s", hookRec.Code, hookRec.Body.String())
	}

	// 1. Seed inventory: 2 subnets, 3 nodes (1 online, 1 offline, 1 unknown), 2 services.
	sub1Rec := postJSON(t, env.handler, "/api/v1/subnets", map[string]any{
		"name": "Lab LAN",
		"cidr": "10.99.1.0/29", // 6 usable hosts
	}, env.cookie)
	if sub1Rec.Code != http.StatusCreated {
		t.Fatalf("create subnet 1: %d %s", sub1Rec.Code, sub1Rec.Body.String())
	}
	var sub1 inventory.Subnet
	_ = json.Unmarshal(sub1Rec.Body.Bytes(), &sub1)

	sub2Rec := postJSON(t, env.handler, "/api/v1/subnets", map[string]any{
		"name": "Management",
		"cidr": "10.99.2.0/24",
	}, env.cookie)
	if sub2Rec.Code != http.StatusCreated {
		t.Fatalf("create subnet 2: %d %s", sub2Rec.Code, sub2Rec.Body.String())
	}
	var sub2 inventory.Subnet
	_ = json.Unmarshal(sub2Rec.Body.Bytes(), &sub2)

	nodeOnlineRec := postJSON(t, env.handler, "/api/v1/nodes", map[string]any{
		"name":      "pve-01",
		"node_type": "bare_metal",
	}, env.cookie)
	if nodeOnlineRec.Code != http.StatusCreated {
		t.Fatalf("create nodeOnline: %d %s", nodeOnlineRec.Code, nodeOnlineRec.Body.String())
	}
	var nodeOnline inventory.NodeDetail
	_ = json.Unmarshal(nodeOnlineRec.Body.Bytes(), &nodeOnline)

	nodeOfflineRec := postJSON(t, env.handler, "/api/v1/nodes", map[string]any{
		"name":      "pve-02",
		"node_type": "bare_metal",
	}, env.cookie)
	if nodeOfflineRec.Code != http.StatusCreated {
		t.Fatalf("create nodeOffline: %d %s", nodeOfflineRec.Code, nodeOfflineRec.Body.String())
	}
	var nodeOffline inventory.NodeDetail
	_ = json.Unmarshal(nodeOfflineRec.Body.Bytes(), &nodeOffline)

	_ = postJSON(t, env.handler, "/api/v1/nodes", map[string]any{
		"name":      "nas-unscanned",
		"node_type": "appliance",
	}, env.cookie)

	// Allocate 10.99.1.1 (online node) and 10.99.1.2 (offline node) in Lab LAN.
	alloc1Rec := postJSON(t, env.handler, "/api/v1/ip-allocations", map[string]any{
		"subnet_id":       sub1.ID,
		"address":         "10.99.1.1",
		"node_id":         nodeOnline.ID,
		"allocation_type": "static",
	}, env.cookie)
	if alloc1Rec.Code != http.StatusCreated {
		t.Fatalf("create alloc1: %d %s", alloc1Rec.Code, alloc1Rec.Body.String())
	}
	var alloc1 inventory.IPAllocation
	_ = json.Unmarshal(alloc1Rec.Body.Bytes(), &alloc1)

	_ = postJSON(t, env.handler, "/api/v1/ip-allocations", map[string]any{
		"subnet_id":       sub1.ID,
		"address":         "10.99.1.2",
		"node_id":         nodeOffline.ID,
		"allocation_type": "static",
	}, env.cookie)

	// Add a service on online node (port 8080).
	_ = postJSON(t, env.handler, "/api/v1/services", map[string]any{
		"name":             "Grafana",
		"node_id":          nodeOnline.ID,
		"ip_allocation_id": alloc1.ID,
		"port":             8080,
		"protocol":         "http",
		"url":              "http://10.99.1.1:8080",
	}, env.cookie)

	// Configure fake network prober:
	// - 10.99.1.1 is online with port 8080 (known node + known service)
	// - 10.99.1.2 is offline (known node)
	// - 10.99.1.3 is online & unknown -> creates a new Discovery Inbox item -> fires discovery.new_items!
	httpSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<html><head><title>Grafana</title></head></html>"))
	}))
	defer httpSrv.Close()
	srvAddr := httpSrv.Listener.Addr().String()

	env.prober.rawOK = true
	env.prober.rawHosts["10.99.1.1"] = discovery.HostProbeResult{Alive: true, MAC: "aa:bb:cc:dd:ee:01"}
	env.prober.macs["10.99.1.1"] = "aa:bb:cc:dd:ee:01"
	env.prober.tcpRoutes["10.99.1.1:8080"] = srvAddr
	env.prober.rawHosts["10.99.1.3"] = discovery.HostProbeResult{Alive: true, MAC: "aa:bb:cc:dd:ee:03"}
	env.prober.macs["10.99.1.3"] = "aa:bb:cc:dd:ee:03"
	env.prober.tcpRoutes["10.99.1.3:8080"] = srvAddr

	profRec := postJSON(t, env.handler, "/api/v1/discovery/profiles", map[string]any{
		"name":       "Lab LAN Scan",
		"subnet_ids": []string{sub1.ID},
		"ports":      []int{8080},
	}, env.cookie)
	if profRec.Code != http.StatusCreated {
		t.Fatalf("create scan profile: %d %s", profRec.Code, profRec.Body.String())
	}
	var prof discovery.ScanProfile
	_ = json.Unmarshal(profRec.Body.Bytes(), &prof)

	trigRec := postJSON(t, env.handler, "/api/v1/discovery/profiles/"+prof.ID+"/run", nil, env.cookie)
	if trigRec.Code != http.StatusAccepted {
		t.Fatalf("trigger scan: %d %s", trigRec.Code, trigRec.Body.String())
	}
	var trig discovery.TriggerScanResult
	_ = json.Unmarshal(trigRec.Body.Bytes(), &trig)

	waitForCondition(t, 5*time.Second, "scan run succeeded", func() bool {
		rec := getRequest(t, env.handler, "/api/v1/discovery/runs/"+trig.ScanRun.ID, "", env.cookie)
		var detail discovery.ScanRunDetail
		_ = json.Unmarshal(rec.Body.Bytes(), &detail)
		return detail.Run.Status == jobs.StatusSucceeded
	})

	// Verify discovery.new_items webhook fired asynchronously!
	waitForCondition(t, 3*time.Second, "discovery.new_items webhook", func() bool {
		return hasEvent(webhooks.EventDiscoveryNewItems)
	})

	// 2. Configure Caddy Automation Target against fake Caddy Admin API to test drift, apply_succeeded, and apply_failed!
	caddySrv := newFakeCaddyAdminServer(t, "caddy-test-token")
	targetRec := postJSON(t, env.handler, "/api/v1/automation/targets", map[string]any{
		"name":          "caddy-edge",
		"provider_type": "caddy",
		"config": map[string]any{
			"delivery_mode": "admin_api",
			"admin_url":     caddySrv.URL(),
		},
		"secrets": map[string]string{
			"admin_api_token": "caddy-test-token",
		},
	}, env.cookie)
	if targetRec.Code != http.StatusCreated {
		t.Fatalf("create caddy target: %d %s", targetRec.Code, targetRec.Body.String())
	}
	var caddyTarget automation.Target
	_ = json.Unmarshal(targetRec.Body.Bytes(), &caddyTarget)

	// Create a Reverse Proxy Route bound to caddy-edge.
	routeRec := postJSON(t, env.handler, "/api/v1/proxy-routes", map[string]any{
		"hostname":     "grafana.homelab.local",
		"upstream_url": "http://10.99.1.1:8080",
		"target_id":    caddyTarget.ID,
		"tls_mode":     "auto",
		"enabled":      true,
	}, env.cookie)
	if routeRec.Code != http.StatusCreated {
		t.Fatalf("create proxy route: %d %s", routeRec.Code, routeRec.Body.String())
	}

	// Run initial Plan -> normal desired-state changes (no external drift yet).
	planRunRec := postJSON(t, env.handler, "/api/v1/automation/targets/"+caddyTarget.ID+"/plan", nil, env.cookie)
	if planRunRec.Code != http.StatusAccepted {
		t.Fatalf("trigger plan: %d %s", planRunRec.Code, planRunRec.Body.String())
	}
	var planJob jobs.JobRun
	_ = json.Unmarshal(planRunRec.Body.Bytes(), &planJob)
	waitForCondition(t, 5*time.Second, "plan job succeeded", func() bool {
		rec := getRequest(t, env.handler, "/api/v1/jobs/"+planJob.ID, "", env.cookie)
		var detail jobs.JobRunDetail
		_ = json.Unmarshal(rec.Body.Bytes(), &detail)
		return detail.Run.Status == jobs.StatusSucceeded
	})

	// Fetch latest plan ID and Apply -> should emit automation.apply_succeeded!
	plansRec := getRequest(t, env.handler, "/api/v1/automation/targets/"+caddyTarget.ID+"/plans", "", env.cookie)
	var plansList automation.PlanListResult
	_ = json.Unmarshal(plansRec.Body.Bytes(), &plansList)
	if len(plansList.Items) == 0 {
		t.Fatalf("expected persisted plan")
	}
	planID := plansList.Items[0].ID

	applyRunRec := postJSON(t, env.handler, "/api/v1/automation/plans/"+planID+"/apply", nil, env.cookie)
	if applyRunRec.Code != http.StatusAccepted {
		t.Fatalf("trigger apply: %d %s", applyRunRec.Code, applyRunRec.Body.String())
	}
	var applyJob jobs.JobRun
	_ = json.Unmarshal(applyRunRec.Body.Bytes(), &applyJob)
	waitForCondition(t, 5*time.Second, "apply job succeeded", func() bool {
		rec := getRequest(t, env.handler, "/api/v1/jobs/"+applyJob.ID, "", env.cookie)
		var detail jobs.JobRunDetail
		_ = json.Unmarshal(rec.Body.Bytes(), &detail)
		return detail.Run.Status == jobs.StatusSucceeded
	})
	waitForCondition(t, 3*time.Second, "automation.apply_succeeded webhook", func() bool {
		return hasEvent(webhooks.EventAutomationApplySucceeded)
	})

	// Introduce external drift on the remote Caddy server, then Plan -> should emit automation.drift_detected!
	caddySrv.SetExternalDrift("manual-drift.homelab.local", "10.99.1.99:9999")

	plan2RunRec := postJSON(t, env.handler, "/api/v1/automation/targets/"+caddyTarget.ID+"/plan", nil, env.cookie)
	var plan2Job jobs.JobRun
	_ = json.Unmarshal(plan2RunRec.Body.Bytes(), &plan2Job)
	waitForCondition(t, 5*time.Second, "plan2 job succeeded", func() bool {
		rec := getRequest(t, env.handler, "/api/v1/jobs/"+plan2Job.ID, "", env.cookie)
		var detail jobs.JobRunDetail
		_ = json.Unmarshal(rec.Body.Bytes(), &detail)
		return detail.Run.Status == jobs.StatusSucceeded
	})
	waitForCondition(t, 3*time.Second, "automation.drift_detected webhook", func() bool {
		return hasEvent(webhooks.EventAutomationDriftDetected)
	})

	plans2Rec := getRequest(t, env.handler, "/api/v1/automation/targets/"+caddyTarget.ID+"/plans", "", env.cookie)
	var plans2List automation.PlanListResult
	_ = json.Unmarshal(plans2Rec.Body.Bytes(), &plans2List)
	plan2ID := plans2List.Items[0].ID

	// Force Caddy /load rejection on Apply -> should emit automation.apply_failed!
	caddySrv.RejectNextLoad("syntax error in upstream Caddy")
	apply2Rec := postJSON(t, env.handler, "/api/v1/automation/plans/"+plan2ID+"/apply", nil, env.cookie)
	if apply2Rec.Code != http.StatusAccepted {
		t.Fatalf("trigger apply2: %d %s", apply2Rec.Code, apply2Rec.Body.String())
	}
	var apply2Job jobs.JobRun
	_ = json.Unmarshal(apply2Rec.Body.Bytes(), &apply2Job)
	waitForCondition(t, 5*time.Second, "apply2 job failed", func() bool {
		rec := getRequest(t, env.handler, "/api/v1/jobs/"+apply2Job.ID, "", env.cookie)
		var detail jobs.JobRunDetail
		_ = json.Unmarshal(rec.Body.Bytes(), &detail)
		return detail.Run.Status == jobs.StatusFailed
	})
	waitForCondition(t, 3*time.Second, "automation.apply_failed webhook", func() bool {
		return hasEvent(webhooks.EventAutomationApplyFailed)
	})

	// 3. Verify GET /api/v1/dashboard/summary aggregates everything accurately!
	dashRec := getRequest(t, env.handler, "/api/v1/dashboard/summary", "", env.cookie)
	if dashRec.Code != http.StatusOK {
		t.Fatalf("GET dashboard summary: %d %s", dashRec.Code, dashRec.Body.String())
	}
	var summary api.DashboardSummary
	if err := json.Unmarshal(dashRec.Body.Bytes(), &summary); err != nil {
		t.Fatalf("decode dashboard summary: %v", err)
	}

	if summary.Nodes.Total != 3 || summary.Nodes.Online != 1 || summary.Nodes.Offline != 1 || summary.Nodes.Unknown != 1 {
		t.Fatalf("unexpected node health counts: %+v", summary.Nodes)
	}
	if summary.Services.Total != 1 || summary.Services.Online != 1 {
		t.Fatalf("unexpected service health counts: %+v", summary.Services)
	}
	if len(summary.Subnets) != 2 {
		t.Fatalf("expected 2 subnets in dashboard summary, got %d", len(summary.Subnets))
	}
	// Lab LAN has 2/6 allocated (33.3%) > Management 0/254 (0%), so Lab LAN should appear first.
	if summary.Subnets[0].Name != "Lab LAN" || summary.Subnets[0].Utilization.AllocatedCount != 2 {
		t.Fatalf("expected Lab LAN first with 2 allocated, got %+v", summary.Subnets[0])
	}
	if summary.Discovery.PendingCount != 1 {
		t.Fatalf("expected 1 pending Discovery Inbox item, got %+v", summary.Discovery)
	}
	if summary.Discovery.LastScan == nil || summary.Discovery.LastScan.ProfileName != "Lab LAN Scan" {
		t.Fatalf("expected latest scan summary, got %+v", summary.Discovery.LastScan)
	}
	if summary.Automation.TotalTargets != 1 || summary.Automation.ErrorCount != 1 || len(summary.Automation.Targets) != 1 {
		t.Fatalf("expected 1 automation target in error state after failed apply, got %+v", summary.Automation)
	}
	if summary.Automation.Targets[0].Name != "caddy-edge" || summary.Automation.Targets[0].LastSyncStatus != automation.SyncStatusError {
		t.Fatalf("unexpected target card: %+v", summary.Automation.Targets[0])
	}
	if len(summary.RecentJobs) < 4 {
		t.Fatalf("expected recent job runs (scan, plan, apply, plan, apply), got %d", len(summary.RecentJobs))
	}
}
