package api_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"homa/internal/automation"
)

func (f *fakeMiniproxServer) SetRoutes(routes []fakeMiniproxRoute) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]fakeMiniproxRoute, len(routes))
	copy(out, routes)
	f.cfg.Routes = out
}

func TestMiniproxHostnameCollisionWithUnmanagedRoute(t *testing.T) {
	t.Parallel()

	env := newPlanApplyTestEnv(t)
	fake := newFakeMiniproxServer(t, "mp-collision-tok", fakeMiniproxConfig{
		Version: 3,
		Routes: []fakeMiniproxRoute{
			{
				ID:          "manual-grafana",
				Host:        "Grafana.Homelab.Local",
				UpstreamURL: "http://10.0.10.20:3000",
				TLSEnabled:  true,
				StripPrefix: "/grafana",
			},
		},
	})

	target := createMiniproxTarget(t, env, "miniprox-collision", fake.URL(), "mp-collision-tok", false)

	// Different casing should still be rejected against the unmanaged route.
	createProxyRouteForTest(t, env, map[string]any{
		"hostname":     "grafana.homelab.local",
		"upstream_url": "http://10.0.10.99:3000",
		"tls_mode":     "auto",
		"target_id":    target.ID,
		"enabled":      true,
	})

	errMsg := waitForMiniproxPlanFailure(t, env, target.ID)
	lowerErr := strings.ToLower(errMsg)
	if !strings.Contains(lowerErr, "grafana.homelab.local") {
		t.Fatalf("expected collision error to name hostname grafana.homelab.local, got %q", errMsg)
	}
	if !strings.Contains(errMsg, "manual-grafana") {
		t.Fatalf("expected collision error to name unmanaged route ID manual-grafana, got %q", errMsg)
	}
	if fake.PutCalls() != 0 {
		t.Fatalf("expected 0 PUT calls on hostname collision, got %d", fake.PutCalls())
	}
}

func TestMiniproxUnmanagedPreservationAndNoOpStatus(t *testing.T) {
	t.Parallel()

	env := newPlanApplyTestEnv(t)
	fake := newFakeMiniproxServer(t, "mp-unmanaged-tok", fakeMiniproxConfig{
		Version: 5,
		Routes: []fakeMiniproxRoute{
			{
				ID:          "manual-media",
				Host:        "media.homelab.local",
				UpstreamURL: "http://10.0.10.15:8096",
				TLSEnabled:  false,
				StripPrefix: "/jellyfin",
			},
		},
	})

	target := createMiniproxTarget(t, env, "miniprox-unmanaged", fake.URL(), "mp-unmanaged-tok", false)

	// With zero Homa routes, unmanaged route appears in plan.unmanaged without setting has_changes or has_drift.
	emptyPlanID := triggerAndWaitForPlan(t, env.handler, env.cookie, target.ID)
	emptyPlan := fetchPlan(t, env, emptyPlanID)
	if emptyPlan.Status != automation.PlanStatusNoChanges {
		t.Fatalf("expected no_changes status, got %q", emptyPlan.Status)
	}
	if emptyPlan.Plan.HasChanges || emptyPlan.Plan.HasDrift {
		t.Fatalf("unmanaged routes must not set has_changes or has_drift: has_changes=%v has_drift=%v", emptyPlan.Plan.HasChanges, emptyPlan.Plan.HasDrift)
	}
	if len(emptyPlan.Plan.Unmanaged) != 1 || emptyPlan.Plan.Summary.Unmanaged != 1 {
		t.Fatalf("expected 1 unmanaged route, got len=%d summary=%+v", len(emptyPlan.Plan.Unmanaged), emptyPlan.Plan.Summary)
	}
	if emptyPlan.Plan.Unmanaged[0].Before["strip_prefix"] != "/jellyfin" {
		t.Fatalf("expected strip_prefix preserved in unmanaged preview, got %+v", emptyPlan.Plan.Unmanaged[0].Before)
	}

	// Create -> Update -> Delete lifecycle: unmanaged route with stripPrefix is preserved verbatim every time.
	route := createProxyRouteForTest(t, env, map[string]any{
		"hostname":     "blog.homelab.local",
		"upstream_url": "http://10.0.10.80:8080",
		"tls_mode":     "auto",
		"target_id":    target.ID,
		"enabled":      true,
	})
	routeID := route["id"].(string)

	// Create apply
	p1 := triggerAndWaitForPlan(t, env.handler, env.cookie, target.ID)
	triggerAndWaitForApply(t, env.handler, env.cookie, p1)
	assertUnmanagedIntact(t, fake, "manual-media", "media.homelab.local", "http://10.0.10.15:8096", false, "/jellyfin")

	// Update apply
	patchRec := patchJSON(t, env.handler, "/api/v1/proxy-routes/"+routeID, map[string]any{
		"upstream_url": "https://10.0.10.81:8443",
		"tls_mode":     "off",
	}, env.cookie)
	if patchRec.Code != http.StatusOK {
		t.Fatalf("patch route: expected 200, got %d: %s", patchRec.Code, patchRec.Body.String())
	}
	p2 := triggerAndWaitForPlan(t, env.handler, env.cookie, target.ID)
	triggerAndWaitForApply(t, env.handler, env.cookie, p2)
	assertUnmanagedIntact(t, fake, "manual-media", "media.homelab.local", "http://10.0.10.15:8096", false, "/jellyfin")

	// Delete apply
	delRec := deleteRequest(t, env.handler, "/api/v1/proxy-routes/"+routeID, "", env.cookie)
	if delRec.Code != http.StatusNoContent && delRec.Code != http.StatusOK {
		t.Fatalf("delete route: expected 200/204, got %d: %s", delRec.Code, delRec.Body.String())
	}
	p3 := triggerAndWaitForPlan(t, env.handler, env.cookie, target.ID)
	triggerAndWaitForApply(t, env.handler, env.cookie, p3)

	st := fake.State()
	if len(st.Routes) != 1 {
		t.Fatalf("expected only unmanaged route left after delete, got %+v", st.Routes)
	}
	assertUnmanagedIntact(t, fake, "manual-media", "media.homelab.local", "http://10.0.10.15:8096", false, "/jellyfin")
}

func assertUnmanagedIntact(t *testing.T, fake *fakeMiniproxServer, id, host, upstream string, tls bool, stripPrefix string) {
	t.Helper()
	st := fake.State()
	for _, rt := range st.Routes {
		if rt.ID == id {
			if rt.Host != host || rt.UpstreamURL != upstream || rt.TLSEnabled != tls || rt.StripPrefix != stripPrefix {
				t.Fatalf("unmanaged route %s mutated: got %+v", id, rt)
			}
			return
		}
	}
	t.Fatalf("unmanaged route %s missing from miniprox state: %+v", id, st.Routes)
}

func TestMiniproxExternalDriftDetection(t *testing.T) {
	t.Parallel()

	env := newPlanApplyTestEnv(t)
	fake := newFakeMiniproxServer(t, "mp-drift-tok", fakeMiniproxConfig{Version: 1})
	target := createMiniproxTarget(t, env, "miniprox-drift", fake.URL(), "mp-drift-tok", false)

	routeA := createProxyRouteForTest(t, env, map[string]any{
		"hostname":     "host-drift.homelab.local",
		"upstream_url": "http://10.0.10.101:8080",
		"tls_mode":     "auto",
		"target_id":    target.ID,
		"enabled":      true,
	})
	routeB := createProxyRouteForTest(t, env, map[string]any{
		"hostname":     "upstream-drift.homelab.local",
		"upstream_url": "http://10.0.10.102:8080",
		"tls_mode":     "auto",
		"target_id":    target.ID,
		"enabled":      true,
	})
	routeC := createProxyRouteForTest(t, env, map[string]any{
		"hostname":     "tls-drift.homelab.local",
		"upstream_url": "http://10.0.10.103:8080",
		"tls_mode":     "auto",
		"target_id":    target.ID,
		"enabled":      true,
	})
	routeD := createProxyRouteForTest(t, env, map[string]any{
		"hostname":     "strip-drift.homelab.local",
		"upstream_url": "http://10.0.10.104:8080",
		"tls_mode":     "off",
		"target_id":    target.ID,
		"enabled":      true,
	})
	routeE := createProxyRouteForTest(t, env, map[string]any{
		"hostname":     "deleted-drift.homelab.local",
		"upstream_url": "http://10.0.10.105:8080",
		"tls_mode":     "auto",
		"target_id":    target.ID,
		"enabled":      true,
	})

	idA := "homa-" + routeA["id"].(string)
	idB := "homa-" + routeB["id"].(string)
	idC := "homa-" + routeC["id"].(string)
	idD := "homa-" + routeD["id"].(string)
	idE := "homa-" + routeE["id"].(string)

	// Initial apply so last_applied is recorded for all 5 routes.
	initPlanID := triggerAndWaitForPlan(t, env.handler, env.cookie, target.ID)
	triggerAndWaitForApply(t, env.handler, env.cookie, initPlanID)

	// Externally mutate all 5 routes directly on miniprox:
	// - A: changed host
	// - B: changed upstreamUrl
	// - C: changed tlsEnabled
	// - D: added stripPrefix
	// - E: deleted externally
	fake.SetRoutes([]fakeMiniproxRoute{
		{ID: idA, Host: "renamed-externally.homelab.local", UpstreamURL: "http://10.0.10.101:8080", TLSEnabled: true},
		{ID: idB, Host: "upstream-drift.homelab.local", UpstreamURL: "http://10.0.10.250:9090", TLSEnabled: true},
		{ID: idC, Host: "tls-drift.homelab.local", UpstreamURL: "http://10.0.10.103:8080", TLSEnabled: false},
		{ID: idD, Host: "strip-drift.homelab.local", UpstreamURL: "http://10.0.10.104:8080", TLSEnabled: false, StripPrefix: "/hacked"},
		// idE omitted (externally deleted)
	})

	driftPlanID := triggerAndWaitForPlan(t, env.handler, env.cookie, target.ID)
	driftPlan := fetchPlan(t, env, driftPlanID)

	if !driftPlan.Plan.HasDrift {
		t.Fatalf("expected has_drift=true, got false (summary=%+v)", driftPlan.Plan.Summary)
	}
	if driftPlan.Plan.Summary.Drifts != 5 {
		t.Fatalf("expected 5 drifted changes, got %d (changes=%+v)", driftPlan.Plan.Summary.Drifts, driftPlan.Plan.Changes)
	}
	if driftPlan.Plan.Summary.Updates != 4 || driftPlan.Plan.Summary.Creates != 1 {
		t.Fatalf("expected 4 updates + 1 create (recreate), got %+v", driftPlan.Plan.Summary)
	}

	driftedByID := make(map[string]automation.ResourceChange, len(driftPlan.Plan.Changes))
	for _, ch := range driftPlan.Plan.Changes {
		var mpID string
		if ch.After != nil {
			mpID, _ = ch.After["miniprox_id"].(string)
		}
		if mpID == "" && ch.Before != nil {
			mpID, _ = ch.Before["miniprox_id"].(string)
		}
		driftedByID[mpID] = ch
	}

	for _, id := range []string{idA, idB, idC, idD, idE} {
		ch, ok := driftedByID[id]
		if !ok {
			t.Fatalf("missing change for %s", id)
		}
		if !ch.ExternalDrift {
			t.Fatalf("expected ExternalDrift=true for %s, got %+v", id, ch)
		}
	}
	if driftedByID[idE].Action != automation.ActionCreate {
		t.Fatalf("expected externally deleted route %s to be ActionCreate, got %s", idE, driftedByID[idE].Action)
	}
}

func TestMiniproxStalePlanRejection(t *testing.T) {
	t.Parallel()

	t.Run("desired Homa route change after Plan", func(t *testing.T) {
		t.Parallel()
		env := newPlanApplyTestEnv(t)
		fake := newFakeMiniproxServer(t, "mp-stale-1", fakeMiniproxConfig{Version: 1})
		target := createMiniproxTarget(t, env, "miniprox-stale-desired", fake.URL(), "mp-stale-1", false)

		route := createProxyRouteForTest(t, env, map[string]any{
			"hostname":     "stale-desired.homelab.local",
			"upstream_url": "http://10.0.10.21:8080",
			"tls_mode":     "auto",
			"target_id":    target.ID,
			"enabled":      true,
		})
		planID := triggerAndWaitForPlan(t, env.handler, env.cookie, target.ID)

		// Mutate desired Homa route after Plan snapshot.
		patchRec := patchJSON(t, env.handler, "/api/v1/proxy-routes/"+route["id"].(string), map[string]any{
			"upstream_url": "http://10.0.10.22:8080",
		}, env.cookie)
		if patchRec.Code != http.StatusOK {
			t.Fatalf("patch route: %d %s", patchRec.Code, patchRec.Body.String())
		}

		assertApplyRejectedAsStale(t, env, planID, fake)
	})

	t.Run("remote managed route change after Plan", func(t *testing.T) {
		t.Parallel()
		env := newPlanApplyTestEnv(t)
		fake := newFakeMiniproxServer(t, "mp-stale-2", fakeMiniproxConfig{Version: 1})
		target := createMiniproxTarget(t, env, "miniprox-stale-managed", fake.URL(), "mp-stale-2", false)

		route := createProxyRouteForTest(t, env, map[string]any{
			"hostname":     "stale-managed.homelab.local",
			"upstream_url": "http://10.0.10.23:8080",
			"tls_mode":     "auto",
			"target_id":    target.ID,
			"enabled":      true,
		})
		planID := triggerAndWaitForPlan(t, env.handler, env.cookie, target.ID)

		// Externally modify a homa-* route on miniprox after Plan.
		fake.SetRoutes([]fakeMiniproxRoute{
			{ID: "homa-" + route["id"].(string), Host: "stale-managed.homelab.local", UpstreamURL: "http://10.0.10.99:9999", TLSEnabled: false},
		})

		assertApplyRejectedAsStale(t, env, planID, fake)
	})

	t.Run("remote unmanaged route change after Plan", func(t *testing.T) {
		t.Parallel()
		env := newPlanApplyTestEnv(t)
		fake := newFakeMiniproxServer(t, "mp-stale-3", fakeMiniproxConfig{
			Version: 1,
			Routes: []fakeMiniproxRoute{
				{ID: "manual-keep", Host: "keep.homelab.local", UpstreamURL: "http://10.0.10.50:8080", TLSEnabled: true},
			},
		})
		target := createMiniproxTarget(t, env, "miniprox-stale-unmanaged", fake.URL(), "mp-stale-3", false)

		createProxyRouteForTest(t, env, map[string]any{
			"hostname":     "stale-unmanaged.homelab.local",
			"upstream_url": "http://10.0.10.24:8080",
			"tls_mode":     "auto",
			"target_id":    target.ID,
			"enabled":      true,
		})
		planID := triggerAndWaitForPlan(t, env.handler, env.cookie, target.ID)

		// Externally mutate the unmanaged route's stripPrefix after Plan.
		fake.SetRoutes([]fakeMiniproxRoute{
			{ID: "manual-keep", Host: "keep.homelab.local", UpstreamURL: "http://10.0.10.50:8080", TLSEnabled: true, StripPrefix: "/v2"},
		})

		assertApplyRejectedAsStale(t, env, planID, fake)
	})
}

func assertApplyRejectedAsStale(t *testing.T, env planApplyTestEnv, planID string, fake *fakeMiniproxServer) {
	t.Helper()
	rec := postJSON(t, env.handler, "/api/v1/automation/plans/"+planID+"/apply", nil, env.cookie)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict for stale plan, got %d: %s", rec.Code, rec.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode stale error: %v", err)
	}
	plan := fetchPlan(t, env, planID)
	if plan.Status != automation.PlanStatusStale {
		t.Fatalf("expected plan status stale, got %q", plan.Status)
	}
	if fake.PutCalls() != 0 {
		t.Fatalf("stale apply must not send PUT /api/v1/routes, got %d", fake.PutCalls())
	}
}
