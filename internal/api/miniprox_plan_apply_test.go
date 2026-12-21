package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"homa/internal/automation"
	"homa/internal/jobs"
)

type fakeMiniproxRoute struct {
	ID          string `json:"id"`
	Host        string `json:"host"`
	UpstreamURL string `json:"upstreamUrl"`
	TLSEnabled  bool   `json:"tlsEnabled"`
	StripPrefix string `json:"stripPrefix,omitempty"`
}

type fakeMiniproxConfig struct {
	Version int                 `json:"version"`
	Routes  []fakeMiniproxRoute `json:"routes"`
}

type fakeMiniproxServer struct {
	mu           sync.Mutex
	token        string
	cfg          fakeMiniproxConfig
	getCalls     int
	putCalls     int
	lastPutBody  fakeMiniproxConfig
	nextPutErr   int
	nextPutError string
	server       *httptest.Server
}

func newFakeMiniproxServer(t *testing.T, token string, initial fakeMiniproxConfig) *fakeMiniproxServer {
	t.Helper()
	if initial.Routes == nil {
		initial.Routes = []fakeMiniproxRoute{}
	}
	f := &fakeMiniproxServer{
		token: token,
		cfg:   initial,
	}
	f.server = httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fakeMiniproxServer) URL() string { return f.server.URL }

func (f *fakeMiniproxServer) State() fakeMiniproxConfig {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]fakeMiniproxRoute, len(f.cfg.Routes))
	copy(out, f.cfg.Routes)
	return fakeMiniproxConfig{Version: f.cfg.Version, Routes: out}
}

func (f *fakeMiniproxServer) PutCalls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.putCalls
}

func (f *fakeMiniproxServer) ResetPutCalls() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.putCalls = 0
}

func (f *fakeMiniproxServer) SetVersion(v int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cfg.Version = v
}

func (f *fakeMiniproxServer) FailNextPut(status int, errMsg string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextPutErr = status
	f.nextPutError = errMsg
}

func (f *fakeMiniproxServer) handle(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if r.URL.Path != "/api/v1/routes" {
		w.WriteHeader(http.StatusNotFound)
		return
	}

	if r.Header.Get("Authorization") != "Bearer "+f.token {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "invalid bearer token"})
		return
	}

	switch r.Method {
	case http.MethodGet:
		f.getCalls++
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(f.cfg)

	case http.MethodPut:
		f.putCalls++
		if f.nextPutErr != 0 {
			status := f.nextPutErr
			errMsg := f.nextPutError
			f.nextPutErr = 0
			f.nextPutError = ""
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": errMsg})
			return
		}

		var incoming fakeMiniproxConfig
		if err := json.NewDecoder(r.Body).Decode(&incoming); err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "invalid JSON payload"})
			return
		}

		// Enforce miniprox case-insensitive host uniqueness.
		seen := make(map[string]string, len(incoming.Routes))
		for _, rt := range incoming.Routes {
			lh := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(rt.Host), "."))
			if existing, dup := seen[lh]; dup {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]string{
					"error": "duplicate host " + lh + " between " + existing + " and " + rt.ID,
				})
				return
			}
			seen[lh] = rt.ID
		}

		if incoming.Routes == nil {
			incoming.Routes = []fakeMiniproxRoute{}
		}
		f.cfg = incoming
		f.lastPutBody = incoming

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(f.cfg)

	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func createMiniproxTarget(t *testing.T, env planApplyTestEnv, name, baseURL, token string, autoSync bool) automation.Target {
	t.Helper()
	rec := postJSON(t, env.handler, "/api/v1/automation/targets", map[string]any{
		"name":          name,
		"provider_type": "miniprox",
		"config": map[string]any{
			"base_url":        baseURL,
			"timeout_seconds": 5,
		},
		"secrets": map[string]string{
			"api_token": token,
		},
		"enabled":   true,
		"auto_sync": autoSync,
	}, env.cookie)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create miniprox target %q: expected 201, got %d: %s", name, rec.Code, rec.Body.String())
	}
	var target automation.Target
	if err := json.Unmarshal(rec.Body.Bytes(), &target); err != nil {
		t.Fatalf("decode miniprox target: %v", err)
	}
	return target
}

func createProxyRouteForTest(t *testing.T, env planApplyTestEnv, payload map[string]any) map[string]any {
	t.Helper()
	rec := postJSON(t, env.handler, "/api/v1/proxy-routes", payload, env.cookie)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create proxy route: expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode proxy route: %v", err)
	}
	return out
}

func waitForMiniproxPlanFailure(t *testing.T, env planApplyTestEnv, targetID string) string {
	t.Helper()
	rec := postJSON(t, env.handler, "/api/v1/automation/targets/"+targetID+"/plan", nil, env.cookie)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("trigger plan: expected 202, got %d: %s", rec.Code, rec.Body.String())
	}
	var run jobs.JobRun
	if err := json.Unmarshal(rec.Body.Bytes(), &run); err != nil {
		t.Fatalf("decode plan job run: %v", err)
	}
	detail := waitForJobStatus(t, env.handler, env.cookie, run.ID, jobs.StatusFailed)
	runMap := detail["run"].(map[string]any)
	errMsg, _ := runMap["error_message"].(string)
	return errMsg
}

func fetchPlan(t *testing.T, env planApplyTestEnv, planID string) automation.Plan {
	t.Helper()
	rec := getRequest(t, env.handler, "/api/v1/automation/plans/"+planID, "", env.cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("get plan %s: expected 200, got %d: %s", planID, rec.Code, rec.Body.String())
	}
	var plan automation.Plan
	if err := json.Unmarshal(rec.Body.Bytes(), &plan); err != nil {
		t.Fatalf("decode plan %s: %v", planID, err)
	}
	return plan
}

func TestMiniproxPlanApplyFullLifecycleAndVersionPreservation(t *testing.T) {
	t.Parallel()

	env := newPlanApplyTestEnv(t)
	fake := newFakeMiniproxServer(t, "mp-secret-token", fakeMiniproxConfig{
		Version: 0, // Must default to 1 on first PUT
		Routes: []fakeMiniproxRoute{
			{
				ID:          "manual-grafana",
				Host:        "grafana.homelab.local",
				UpstreamURL: "http://10.0.10.20:3000",
				TLSEnabled:  true,
				StripPrefix: "/grafana",
			},
		},
	})

	target := createMiniproxTarget(t, env, "miniprox-edge", fake.URL(), "mp-secret-token", false)

	// Verify RenderDesiredState skips disabled routes and routes with empty upstream.
	t.Run("skips disabled and unresolved upstream routes", func(t *testing.T) {
		p := automation.NewMiniproxProvider(nil)
		ds, err := p.RenderDesiredState(context.Background(), automation.TargetRuntime{
			ID:           target.ID,
			ProviderType: automation.ProviderTypeMiniprox,
		}, automation.InventorySnapshot{
			Data: map[string]any{
				"routes": []map[string]any{
					{
						"route_id": "rt-disabled",
						"hostname": "disabled.homelab.local",
						"upstream": "http://10.0.10.32:8080",
						"tls_mode": "auto",
						"enabled":  false,
					},
					{
						"route_id": "rt-unresolved",
						"hostname": "pending.homelab.local",
						"upstream": "",
						"tls_mode": "auto",
						"enabled":  true,
					},
				},
			},
		})
		if err != nil {
			t.Fatalf("RenderDesiredState unexpected error: %v", err)
		}
		if len(ds.Resources) != 0 {
			t.Fatalf("expected 0 desired resources, got %+v", ds.Resources)
		}
	})

	routeWiki := createProxyRouteForTest(t, env, map[string]any{
		"hostname":     "wiki.homelab.local",
		"upstream_url": "http://10.0.10.30:8080",
		"tls_mode":     "auto",
		"target_id":    target.ID,
		"enabled":      true,
	})
	routeInternalHTTP := createProxyRouteForTest(t, env, map[string]any{
		"hostname":     "metrics.homelab.local",
		"upstream_url": "http://10.0.10.31:9090",
		"tls_mode":     "off",
		"target_id":    target.ID,
		"enabled":      true,
	})
	// Disabled route -> skipped.
	createProxyRouteForTest(t, env, map[string]any{
		"hostname":     "disabled.homelab.local",
		"upstream_url": "http://10.0.10.32:8080",
		"tls_mode":     "auto",
		"target_id":    target.ID,
		"enabled":      false,
	})

	wikiID := routeWiki["id"].(string)
	metricsID := routeInternalHTTP["id"].(string)

	// 1. Initial Plan: 2 creates, 1 unmanaged, no unified_diff or rendered_document.
	planID := triggerAndWaitForPlan(t, env.handler, env.cookie, target.ID)
	plan := fetchPlan(t, env, planID)

	if plan.Status != automation.PlanStatusPending {
		t.Fatalf("expected pending plan, got %q", plan.Status)
	}
	if plan.Plan.UnifiedDiff != "" || plan.Plan.RenderedDocument != "" {
		t.Fatalf("miniprox plans must omit unified_diff and rendered_document")
	}
	if plan.Plan.Summary.Creates != 2 || plan.Plan.Summary.Updates != 0 || plan.Plan.Summary.Deletes != 0 || plan.Plan.Summary.Unmanaged != 1 {
		t.Fatalf("unexpected plan summary: %+v", plan.Plan.Summary)
	}
	if len(plan.Plan.Unmanaged) != 1 || plan.Plan.Unmanaged[0].ResourceKey != "grafana.homelab.local" {
		t.Fatalf("expected unmanaged grafana route, got %+v", plan.Plan.Unmanaged)
	}

	// Verify structured fields on create rows.
	for _, ch := range plan.Plan.Changes {
		if ch.ResourceType != "proxy_route" {
			t.Fatalf("expected resource_type=proxy_route, got %q", ch.ResourceType)
		}
		if ch.After["hostname"] == "" || ch.After["upstream"] == "" || ch.After["tls_mode"] == "" {
			t.Fatalf("missing structured fields on change %+v", ch)
		}
	}

	// Apply -> single atomic PUT preserving unmanaged route and defaulting version 0 -> 1.
	triggerAndWaitForApply(t, env.handler, env.cookie, planID)
	if fake.PutCalls() != 1 {
		t.Fatalf("expected exactly 1 atomic PUT, got %d", fake.PutCalls())
	}
	state := fake.State()
	if state.Version != 1 {
		t.Fatalf("expected version defaulted from 0 to 1, got %d", state.Version)
	}
	if len(state.Routes) != 3 {
		t.Fatalf("expected 3 routes (1 unmanaged + 2 managed), got %+v", state.Routes)
	}

	byID := make(map[string]fakeMiniproxRoute, len(state.Routes))
	for _, rt := range state.Routes {
		byID[rt.ID] = rt
	}
	if mpWiki, ok := byID["homa-"+wikiID]; !ok || mpWiki.Host != "wiki.homelab.local" || !mpWiki.TLSEnabled || mpWiki.StripPrefix != "" {
		t.Fatalf("unexpected wiki route on miniprox: %+v", mpWiki)
	}
	if mpMetrics, ok := byID["homa-"+metricsID]; !ok || mpMetrics.Host != "metrics.homelab.local" || mpMetrics.TLSEnabled || mpMetrics.StripPrefix != "" {
		t.Fatalf("unexpected metrics route on miniprox: %+v", mpMetrics)
	}
	if mpManual, ok := byID["manual-grafana"]; !ok || mpManual.StripPrefix != "/grafana" {
		t.Fatalf("expected unmanaged manual-grafana preserved with stripPrefix, got %+v", mpManual)
	}

	// 2. Re-plan with no changes -> no_changes and no PUT.
	fake.ResetPutCalls()
	noOpPlanID := triggerAndWaitForPlan(t, env.handler, env.cookie, target.ID)
	noOpPlan := fetchPlan(t, env, noOpPlanID)
	if noOpPlan.Status != automation.PlanStatusNoChanges || noOpPlan.Plan.HasChanges {
		t.Fatalf("expected no_changes plan, got status=%q has_changes=%v summary=%+v", noOpPlan.Status, noOpPlan.Plan.HasChanges, noOpPlan.Plan.Summary)
	}
	if noOpPlan.Plan.Summary.NoOps != 2 || noOpPlan.Plan.Summary.Unmanaged != 1 {
		t.Fatalf("expected 2 no-ops and 1 unmanaged, got %+v", noOpPlan.Plan.Summary)
	}
	if fake.PutCalls() != 0 {
		t.Fatalf("expected 0 PUT calls on no-op re-plan, got %d", fake.PutCalls())
	}

	// 3. Update upstream + TLS + rename hostname -> update matched by ID, preserves version 7.
	fake.SetVersion(7)
	patchWiki := patchJSON(t, env.handler, "/api/v1/proxy-routes/"+wikiID, map[string]any{
		"hostname":     "docs.homelab.local",
		"upstream_url": "https://10.0.10.40:8443",
		"tls_mode":     "off",
	}, env.cookie)
	if patchWiki.Code != http.StatusOK {
		t.Fatalf("patch wiki route: expected 200, got %d: %s", patchWiki.Code, patchWiki.Body.String())
	}
	// Disable metrics route -> delete.
	patchMetrics := patchJSON(t, env.handler, "/api/v1/proxy-routes/"+metricsID, map[string]any{
		"enabled": false,
	}, env.cookie)
	if patchMetrics.Code != http.StatusOK {
		t.Fatalf("disable metrics route: expected 200, got %d: %s", patchMetrics.Code, patchMetrics.Body.String())
	}

	fake.ResetPutCalls()
	updatePlanID := triggerAndWaitForPlan(t, env.handler, env.cookie, target.ID)
	updatePlan := fetchPlan(t, env, updatePlanID)
	if updatePlan.Plan.Summary.Updates != 1 || updatePlan.Plan.Summary.Deletes != 1 || updatePlan.Plan.Summary.Creates != 0 {
		t.Fatalf("expected 1 update (rename) and 1 delete, got %+v", updatePlan.Plan.Summary)
	}
	var sawRename bool
	for _, ch := range updatePlan.Plan.Changes {
		if ch.Action == automation.ActionUpdate {
			sawRename = ch.Before["hostname"] == "wiki.homelab.local" &&
				ch.After["hostname"] == "docs.homelab.local" &&
				ch.After["upstream"] == "https://10.0.10.40:8443" &&
				ch.Before["tls_mode"] == "auto" &&
				ch.After["tls_mode"] == "off"
		}
	}
	if !sawRename {
		t.Fatalf("expected hostname rename update change, got %+v", updatePlan.Plan.Changes)
	}

	triggerAndWaitForApply(t, env.handler, env.cookie, updatePlanID)
	if fake.PutCalls() != 1 {
		t.Fatalf("expected 1 atomic PUT for update+delete, got %d", fake.PutCalls())
	}
	state = fake.State()
	if state.Version != 7 {
		t.Fatalf("expected remote version 7 preserved, got %d", state.Version)
	}
	if len(state.Routes) != 2 {
		t.Fatalf("expected 2 routes (manual-grafana + renamed docs), got %+v", state.Routes)
	}
}

func TestMiniproxPlanValidationErrors(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		route     map[string]any
		wantInErr string
	}{
		{
			name: "tls_mode internal rejected",
			route: map[string]any{
				"hostname":     "internal.homelab.local",
				"upstream_url": "http://10.0.10.50:8080",
				"tls_mode":     "internal",
				"enabled":      true,
			},
			wantInErr: "internal",
		},
		{
			name: "tls_mode custom rejected",
			route: map[string]any{
				"hostname":     "custom.homelab.local",
				"upstream_url": "http://10.0.10.51:8080",
				"tls_mode":     "custom",
				"enabled":      true,
			},
			wantInErr: "custom",
		},
		{
			name: "custom_directives rejected",
			route: map[string]any{
				"hostname":          "directives.homelab.local",
				"upstream_url":      "http://10.0.10.52:8080",
				"tls_mode":          "auto",
				"custom_directives": "header_up X-Test 1",
				"enabled":           true,
			},
			wantInErr: "custom_directives",
		},
		{
			name: "credential-bearing upstream rejected",
			route: map[string]any{
				"hostname":     "creds.homelab.local",
				"upstream_url": "http://admin:secret@10.0.10.54:8080",
				"tls_mode":     "off",
				"enabled":      true,
			},
			wantInErr: "credentials",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			env := newPlanApplyTestEnv(t)
			fake := newFakeMiniproxServer(t, "mp-tok", fakeMiniproxConfig{Version: 1})
			target := createMiniproxTarget(t, env, "mp-"+strings.ReplaceAll(tc.name, " ", "-"), fake.URL(), "mp-tok", false)

			payload := make(map[string]any, len(tc.route)+1)
			for k, v := range tc.route {
				payload[k] = v
			}
			payload["target_id"] = target.ID
			createProxyRouteForTest(t, env, payload)

			errMsg := waitForMiniproxPlanFailure(t, env, target.ID)
			if !strings.Contains(strings.ToLower(errMsg), tc.wantInErr) {
				t.Fatalf("expected error containing %q, got %q", tc.wantInErr, errMsg)
			}
			if fake.PutCalls() != 0 {
				t.Fatalf("validation failure must not mutate remote miniprox state")
			}
		})
	}

	// Non-http(s) upstream scheme is also rejected by RenderDesiredState directly
	// (Homa's POST /api/v1/proxy-routes already rejects non-http(s) URLs upstream).
	t.Run("non-http upstream scheme rejected by RenderDesiredState", func(t *testing.T) {
		t.Parallel()
		p := automation.NewMiniproxProvider(nil)
		_, err := p.RenderDesiredState(context.Background(), automation.TargetRuntime{
			ID:           "tgt-mp",
			ProviderType: automation.ProviderTypeMiniprox,
		}, automation.InventorySnapshot{
			Data: map[string]any{
				"routes": []map[string]any{
					{
						"route_id": "rt-tcp",
						"hostname": "tcp.homelab.local",
						"upstream": "tcp://10.0.10.53:5432",
						"tls_mode": "off",
						"enabled":  true,
					},
				},
			},
		})
		if err == nil || !strings.Contains(strings.ToLower(err.Error()), "scheme") {
			t.Fatalf("expected scheme validation error, got %v", err)
		}
	})
}

func TestMiniproxApplyErrorHandling(t *testing.T) {
	t.Parallel()

	statuses := []struct {
		code int
		msg  string
	}{
		{http.StatusBadRequest, "invalid route schema"},
		{http.StatusUnauthorized, "token expired"},
		{http.StatusRequestEntityTooLarge, "request body exceeds 1 MiB limit"},
		{http.StatusInternalServerError, "failed to persist routes"},
		{http.StatusBadGateway, "upstream reload failed"},
	}

	for _, sc := range statuses {
		t.Run(http.StatusText(sc.code), func(t *testing.T) {
			t.Parallel()

			env := newPlanApplyTestEnv(t)
			secretTok := "super-secret-mp-token"
			fake := newFakeMiniproxServer(t, secretTok, fakeMiniproxConfig{Version: 2})
			target := createMiniproxTarget(t, env, "mp-err-target", fake.URL(), secretTok, false)

			createProxyRouteForTest(t, env, map[string]any{
				"hostname":     "app.homelab.local",
				"upstream_url": "http://10.0.10.60:8080",
				"tls_mode":     "auto",
				"target_id":    target.ID,
				"enabled":      true,
			})

			planID := triggerAndWaitForPlan(t, env.handler, env.cookie, target.ID)
			fake.FailNextPut(sc.code, sc.msg+" "+secretTok)

			applyRec := postJSON(t, env.handler, "/api/v1/automation/plans/"+planID+"/apply", nil, env.cookie)
			if applyRec.Code != http.StatusAccepted {
				t.Fatalf("trigger apply: expected 202, got %d: %s", applyRec.Code, applyRec.Body.String())
			}
			var run jobs.JobRun
			_ = json.Unmarshal(applyRec.Body.Bytes(), &run)

			detail := waitForJobStatus(t, env.handler, env.cookie, run.ID, jobs.StatusFailed)
			errMsg, _ := detail["run"].(map[string]any)["error_message"].(string)
			if !strings.Contains(errMsg, sc.msg) {
				t.Fatalf("expected ErrorResponse.error %q in %q", sc.msg, errMsg)
			}
			if strings.Contains(errMsg, secretTok) {
				t.Fatalf("apply error message leaked api_token: %q", errMsg)
			}

			plan := fetchPlan(t, env, planID)
			if plan.Status != automation.PlanStatusFailed {
				t.Fatalf("expected plan status failed, got %q", plan.Status)
			}

			tgtRec := getRequest(t, env.handler, "/api/v1/automation/targets/"+target.ID, "", env.cookie)
			var tgt automation.Target
			_ = json.Unmarshal(tgtRec.Body.Bytes(), &tgt)
			if tgt.LastSyncStatus != automation.SyncStatusError {
				t.Fatalf("expected target last_sync_status=error, got %q", tgt.LastSyncStatus)
			}
		})
	}
}

func TestMiniproxAutoSyncOnProxyRouteChanges(t *testing.T) {
	t.Parallel()

	env := newPlanApplyTestEnv(t)
	fake := newFakeMiniproxServer(t, "mp-autosync-tok", fakeMiniproxConfig{Version: 4})
	target := createMiniproxTarget(t, env, "miniprox-auto", fake.URL(), "mp-autosync-tok", true)

	// Create route -> Auto-Sync should apply automatically.
	route := createProxyRouteForTest(t, env, map[string]any{
		"hostname":     "notes.homelab.local",
		"upstream_url": "http://10.0.10.70:3000",
		"tls_mode":     "auto",
		"target_id":    target.ID,
		"enabled":      true,
	})
	routeID := route["id"].(string)

	waitForCondition(t, 5*time.Second, "auto-sync create", func() bool {
		st := fake.State()
		return len(st.Routes) == 1 && st.Routes[0].ID == "homa-"+routeID && st.Routes[0].Host == "notes.homelab.local"
	})

	// Update route -> Auto-Sync should update automatically.
	patchRec := patchJSON(t, env.handler, "/api/v1/proxy-routes/"+routeID, map[string]any{
		"upstream_url": "http://10.0.10.71:3001",
		"tls_mode":     "off",
	}, env.cookie)
	if patchRec.Code != http.StatusOK {
		t.Fatalf("patch route: expected 200, got %d: %s", patchRec.Code, patchRec.Body.String())
	}

	waitForCondition(t, 5*time.Second, "auto-sync update", func() bool {
		st := fake.State()
		return len(st.Routes) == 1 &&
			st.Routes[0].UpstreamURL == "http://10.0.10.71:3001" &&
			!st.Routes[0].TLSEnabled
	})

	// Delete route -> Auto-Sync should remove automatically.
	delRec := deleteRequest(t, env.handler, "/api/v1/proxy-routes/"+routeID, "", env.cookie)
	if delRec.Code != http.StatusNoContent && delRec.Code != http.StatusOK {
		t.Fatalf("delete route: expected 200/204, got %d: %s", delRec.Code, delRec.Body.String())
	}

	waitForCondition(t, 5*time.Second, "auto-sync delete", func() bool {
		return len(fake.State().Routes) == 0
	})
}
