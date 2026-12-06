package api_test

import (
	"bufio"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"homa/internal/api"
	"homa/internal/checks"
	"homa/internal/inventory"
)

func TestDashboardSummaryIncludesCheckHealthCountsAndUnhealthyChecks(t *testing.T) {
	env := newChecksTestEnv(t)

	var failMode atomic.Bool
	failMode.Store(true)

	okSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer okSrv.Close()

	flakySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if failMode.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer flakySrv.Close()

	nodeID := createTestNode(t, env, "pve-01")
	svcID := createTestService(t, env, map[string]any{
		"name":    "Grafana",
		"node_id": nodeID,
		"url":     okSrv.URL,
	})

	// 1. Healthy Check linked to Service.
	rec := env.doJSON(t, http.MethodPost, "/api/v1/checks", map[string]any{
		"name":              "Grafana HTTP",
		"type":              "http",
		"target":            okSrv.URL,
		"entity_type":       "service",
		"entity_id":         svcID,
		"failure_threshold": 1,
		"success_threshold": 1,
	}, env.cookie, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("create healthy check: expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var healthyCheck checks.Check
	if err := json.Unmarshal(rec.Body.Bytes(), &healthyCheck); err != nil {
		t.Fatalf("decode healthyCheck: %v", err)
	}
	rec = env.doJSON(t, http.MethodPost, "/api/v1/checks/"+healthyCheck.ID+"/run", nil, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("run healthy check: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	// 2. Unhealthy Check linked to Node.
	rec = env.doJSON(t, http.MethodPost, "/api/v1/checks", map[string]any{
		"name":              "Edge Ingress",
		"type":              "http",
		"target":            flakySrv.URL,
		"entity_type":       "node",
		"entity_id":         nodeID,
		"failure_threshold": 1,
		"success_threshold": 1,
	}, env.cookie, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("create unhealthy check: expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var unhealthyCheck checks.Check
	if err := json.Unmarshal(rec.Body.Bytes(), &unhealthyCheck); err != nil {
		t.Fatalf("decode unhealthyCheck: %v", err)
	}
	rec = env.doJSON(t, http.MethodPost, "/api/v1/checks/"+unhealthyCheck.ID+"/run", nil, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("run unhealthy check: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	// 3. Paused Check (disabled).
	enabledFalse := false
	rec = env.doJSON(t, http.MethodPost, "/api/v1/checks", map[string]any{
		"name":    "Maintenance Probe",
		"type":    "http",
		"target":  okSrv.URL + "/maint",
		"enabled": enabledFalse,
	}, env.cookie, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("create paused check: expected 201, got %d: %s", rec.Code, rec.Body.String())
	}

	// 4. Unknown Check (enabled, never run).
	rec = env.doJSON(t, http.MethodPost, "/api/v1/checks", map[string]any{
		"name":   "Fresh Probe",
		"type":   "http",
		"target": okSrv.URL + "/fresh",
	}, env.cookie, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("create unknown check: expected 201, got %d: %s", rec.Code, rec.Body.String())
	}

	// Fetch dashboard summary.
	rec = env.doJSON(t, http.MethodGet, "/api/v1/dashboard/summary", nil, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get dashboard summary: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var summary api.DashboardSummary
	if err := json.Unmarshal(rec.Body.Bytes(), &summary); err != nil {
		t.Fatalf("decode dashboard summary: %v", err)
	}

	if summary.Checks.Total != 4 ||
		summary.Checks.Healthy != 1 ||
		summary.Checks.Unhealthy != 1 ||
		summary.Checks.Paused != 1 ||
		summary.Checks.Unknown != 1 {
		t.Fatalf("unexpected check counts: %+v", summary.Checks)
	}
	if len(summary.Checks.UnhealthyChecks) != 1 {
		t.Fatalf("expected 1 unhealthy check, got %d: %+v", len(summary.Checks.UnhealthyChecks), summary.Checks.UnhealthyChecks)
	}
	item := summary.Checks.UnhealthyChecks[0]
	if item.ID != unhealthyCheck.ID || item.Name != "Edge Ingress" || item.Type != checks.CheckTypeHTTP || item.Target != flakySrv.URL {
		t.Fatalf("unexpected unhealthy check item: %+v", item)
	}
	if item.EntityType != "node" || item.EntityID != nodeID || item.EntityLabel != "pve-01" {
		t.Fatalf("expected linked node metadata on unhealthy check, got %+v", item)
	}

	// Recover the unhealthy check and re-check dashboard summary.
	failMode.Store(false)
	rec = env.doJSON(t, http.MethodPost, "/api/v1/checks/"+unhealthyCheck.ID+"/run", nil, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("run recovery check: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	rec = env.doJSON(t, http.MethodGet, "/api/v1/dashboard/summary", nil, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get dashboard summary after recovery: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &summary); err != nil {
		t.Fatalf("decode dashboard summary after recovery: %v", err)
	}
	if summary.Checks.Healthy != 2 || summary.Checks.Unhealthy != 0 || len(summary.Checks.UnhealthyChecks) != 0 {
		t.Fatalf("expected recovered counts, got %+v", summary.Checks)
	}
}

func TestGlobalSSEEmitsCheckHealthEventOnHealthTransition(t *testing.T) {
	env := newChecksTestEnv(t)

	failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer failSrv.Close()

	rec := env.doJSON(t, http.MethodPost, "/api/v1/checks", map[string]any{
		"name":              "SSE Target",
		"type":              "http",
		"target":            failSrv.URL,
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

	srv := httptest.NewServer(env.handler)
	defer srv.Close()

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+"/api/v1/jobs/events", nil)
	if err != nil {
		t.Fatalf("new sse request: %v", err)
	}
	req.AddCookie(env.cookie)

	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("connect sse: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for SSE, got %d", resp.StatusCode)
	}

	type sseFrame struct {
		event string
		data  string
	}
	frames := make(chan sseFrame, 16)
	go func() {
		scanner := bufio.NewScanner(resp.Body)
		var curEvent, curData string
		for scanner.Scan() {
			line := scanner.Text()
			if line == "" {
				if curEvent != "" {
					frames <- sseFrame{event: curEvent, data: curData}
				}
				curEvent = ""
				curData = ""
				continue
			}
			if strings.HasPrefix(line, "event: ") {
				curEvent = strings.TrimPrefix(line, "event: ")
			} else if strings.HasPrefix(line, "data: ") {
				curData = strings.TrimPrefix(line, "data: ")
			}
		}
	}()

	// Wait for initial "active" frame so we know the subscription is live.
	select {
	case f := <-frames:
		if f.event != "active" {
			t.Fatalf("expected initial active frame, got %+v", f)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for initial SSE active frame")
	}

	// Trigger check run that transitions Unknown -> Unhealthy.
	rec = env.doJSON(t, http.MethodPost, "/api/v1/checks/"+chk.ID+"/run", nil, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("run check: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	deadline := time.After(2 * time.Second)
	for {
		select {
		case f := <-frames:
			if f.event == "check_health" {
				var payload checks.HealthChangeEvent
				if err := json.Unmarshal([]byte(f.data), &payload); err != nil {
					t.Fatalf("decode check_health event: %v (data=%s)", err, f.data)
				}
				if payload.CheckID != chk.ID || payload.Health != checks.HealthUnhealthy {
					t.Fatalf("unexpected check_health payload: %+v", payload)
				}
				return
			}
		case <-deadline:
			t.Fatal("timed out waiting for check_health SSE frame")
		}
	}
}

func TestNodeAndServiceListsIncludeDerivedEntityHealth(t *testing.T) {
	env := newChecksTestEnv(t)

	okSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer okSrv.Close()

	failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer failSrv.Close()

	nodeUnknown := createTestNode(t, env, "node-unknown")
	nodeHealthy := createTestNode(t, env, "node-healthy")
	nodeUnhealthy := createTestNode(t, env, "node-unhealthy")
	nodePaused := createTestNode(t, env, "node-paused")

	// Services: one hosted on the unhealthy node with no Checks (must stay unknown, not cascade).
	svcUnknown := createTestService(t, env, map[string]any{"name": "svc-unknown", "node_id": nodeUnhealthy})
	svcHealthy := createTestService(t, env, map[string]any{"name": "svc-healthy", "node_id": nodeUnknown})
	svcUnhealthy := createTestService(t, env, map[string]any{"name": "svc-unhealthy", "node_id": nodeUnknown})
	svcPaused := createTestService(t, env, map[string]any{"name": "svc-paused", "node_id": nodeUnknown})

	createAndOptionallyRun := func(payload map[string]any, run bool) {
		t.Helper()
		rec := env.doJSON(t, http.MethodPost, "/api/v1/checks", payload, env.cookie, "")
		if rec.Code != http.StatusCreated {
			t.Fatalf("create check: expected 201, got %d: %s", rec.Code, rec.Body.String())
		}
		if !run {
			return
		}
		var chk checks.Check
		if err := json.Unmarshal(rec.Body.Bytes(), &chk); err != nil {
			t.Fatalf("decode check: %v", err)
		}
		rec = env.doJSON(t, http.MethodPost, "/api/v1/checks/"+chk.ID+"/run", nil, env.cookie, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("run check: expected 200, got %d: %s", rec.Code, rec.Body.String())
		}
	}

	// Node checks
	createAndOptionallyRun(map[string]any{
		"name": "Node Healthy", "type": "http", "target": okSrv.URL,
		"entity_type": "node", "entity_id": nodeHealthy,
		"failure_threshold": 1, "success_threshold": 1,
	}, true)
	createAndOptionallyRun(map[string]any{
		"name": "Node Mixed OK", "type": "http", "target": okSrv.URL + "/ok",
		"entity_type": "node", "entity_id": nodeUnhealthy,
		"failure_threshold": 1, "success_threshold": 1,
	}, true)
	createAndOptionallyRun(map[string]any{
		"name": "Node Mixed Fail", "type": "http", "target": failSrv.URL,
		"entity_type": "node", "entity_id": nodeUnhealthy,
		"failure_threshold": 1, "success_threshold": 1,
	}, true)
	createAndOptionallyRun(map[string]any{
		"name": "Node Paused", "type": "http", "target": okSrv.URL + "/paused",
		"entity_type": "node", "entity_id": nodePaused,
		"enabled": false,
	}, false)

	// Service checks
	createAndOptionallyRun(map[string]any{
		"name": "Svc Healthy", "type": "http", "target": okSrv.URL + "/svc-ok",
		"entity_type": "service", "entity_id": svcHealthy,
		"failure_threshold": 1, "success_threshold": 1,
	}, true)
	createAndOptionallyRun(map[string]any{
		"name": "Svc Unhealthy", "type": "http", "target": failSrv.URL + "/svc-fail",
		"entity_type": "service", "entity_id": svcUnhealthy,
		"failure_threshold": 1, "success_threshold": 1,
	}, true)
	createAndOptionallyRun(map[string]any{
		"name": "Svc Paused", "type": "http", "target": okSrv.URL + "/svc-paused",
		"entity_type": "service", "entity_id": svcPaused,
		"enabled": false,
	}, false)

	// Check GET /api/v1/nodes
	rec := env.doJSON(t, http.MethodGet, "/api/v1/nodes", nil, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list nodes: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var nodeList inventory.NodeListResult
	if err := json.Unmarshal(rec.Body.Bytes(), &nodeList); err != nil {
		t.Fatalf("decode node list: %v", err)
	}
	nodeHealthByID := make(map[string]string, len(nodeList.Items))
	for _, n := range nodeList.Items {
		nodeHealthByID[n.ID] = n.Health
	}
	wantNodes := map[string]string{
		nodeUnknown:   "unknown",
		nodeHealthy:   "healthy",
		nodeUnhealthy: "unhealthy",
		nodePaused:    "paused",
	}
	for id, want := range wantNodes {
		if got := nodeHealthByID[id]; got != want {
			t.Errorf("node %s health = %q, want %q", id, got, want)
		}
	}

	// Check GET /api/v1/services
	rec = env.doJSON(t, http.MethodGet, "/api/v1/services", nil, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list services: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var svcList inventory.ServiceListResult
	if err := json.Unmarshal(rec.Body.Bytes(), &svcList); err != nil {
		t.Fatalf("decode service list: %v", err)
	}
	svcHealthByID := make(map[string]string, len(svcList.Items))
	for _, svc := range svcList.Items {
		svcHealthByID[svc.ID] = svc.Health
	}
	wantServices := map[string]string{
		svcUnknown:   "unknown",
		svcHealthy:   "healthy",
		svcUnhealthy: "unhealthy",
		svcPaused:    "paused",
	}
	for id, want := range wantServices {
		if got := svcHealthByID[id]; got != want {
			t.Errorf("service %s health = %q, want %q", id, got, want)
		}
	}
}
