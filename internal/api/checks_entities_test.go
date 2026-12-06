package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"homa/internal/checks"
)

func TestCheckLinkingOrphaningAndCascadedDelete(t *testing.T) {
	env := newChecksTestEnv(t)

	var hits atomic.Int32
	targetSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer targetSrv.Close()

	// Create Node + Service on that Node.
	nodeID := createTestNode(t, env, "pve-01")
	svcID := createTestService(t, env, map[string]any{
		"name":    "Grafana",
		"node_id": nodeID,
		"url":     targetSrv.URL,
	})

	// Link two Checks to the Service and one to the Node.
	rec := env.doJSON(t, http.MethodPost, "/api/v1/checks", map[string]any{
		"name":              "Grafana HTTP",
		"type":              "http",
		"target":            targetSrv.URL,
		"entity_type":       "service",
		"entity_id":         svcID,
		"failure_threshold": 1,
		"success_threshold": 1,
	}, env.cookie, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("create service check 1: expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var svcCheck1 checks.Check
	if err := json.Unmarshal(rec.Body.Bytes(), &svcCheck1); err != nil {
		t.Fatalf("decode svcCheck1: %v", err)
	}
	if svcCheck1.EntityLabel != "Grafana" || svcCheck1.EntityDetailURL != "/services/"+svcID || svcCheck1.Orphaned {
		t.Fatalf("unexpected linked service check metadata: %+v", svcCheck1)
	}

	rec = env.doJSON(t, http.MethodPost, "/api/v1/checks", map[string]any{
		"name":        "Grafana Healthz",
		"type":        "http",
		"target":      targetSrv.URL + "/healthz",
		"entity_type": "service",
		"entity_id":   svcID,
	}, env.cookie, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("create service check 2: expected 201, got %d: %s", rec.Code, rec.Body.String())
	}

	rec = env.doJSON(t, http.MethodPost, "/api/v1/checks", map[string]any{
		"name":        "PVE Ping",
		"type":        "icmp",
		"target":      "10.0.10.10",
		"entity_type": "node",
		"entity_id":   nodeID,
	}, env.cookie, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("create node check: expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var nodeCheck checks.Check
	if err := json.Unmarshal(rec.Body.Bytes(), &nodeCheck); err != nil {
		t.Fatalf("decode nodeCheck: %v", err)
	}

	// Verify Service has 2 Checks.
	rec = env.doJSON(t, http.MethodGet, "/api/v1/checks?entity_type=service&entity_id="+svcID, nil, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list service checks: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var svcList checks.CheckListResult
	if err := json.Unmarshal(rec.Body.Bytes(), &svcList); err != nil {
		t.Fatalf("decode service checks: %v", err)
	}
	if svcList.Total != 2 {
		t.Fatalf("expected 2 checks linked to service, got %d", svcList.Total)
	}

	// Delete the Node (which also cascades the Service). Both Node Check and Service Checks must be unlinked,
	// flagged as orphaned, stay enabled, and keep running.
	rec = env.doJSON(t, http.MethodDelete, "/api/v1/nodes/"+nodeID, nil, env.cookie, "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete node: expected 204, got %d: %s", rec.Code, rec.Body.String())
	}

	for _, id := range []string{svcCheck1.ID, nodeCheck.ID} {
		rec = env.doJSON(t, http.MethodGet, "/api/v1/checks/"+id, nil, env.cookie, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("get orphaned check %s: expected 200, got %d", id, rec.Code)
		}
		var orphaned checks.Check
		if err := json.Unmarshal(rec.Body.Bytes(), &orphaned); err != nil {
			t.Fatalf("decode orphaned check: %v", err)
		}
		if !orphaned.Orphaned {
			t.Fatalf("expected check %s to be marked orphaned after entity delete", id)
		}
		if orphaned.EntityType != "" || orphaned.EntityID != "" {
			t.Fatalf("expected check %s to be unlinked, got (%q, %q)", id, orphaned.EntityType, orphaned.EntityID)
		}
		if !orphaned.Enabled {
			t.Fatalf("expected orphaned check %s to remain enabled", id)
		}
	}

	// Orphaned Check still executes when run.
	rec = env.doJSON(t, http.MethodPost, "/api/v1/checks/"+svcCheck1.ID+"/run", nil, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("run orphaned check: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if hits.Load() != 1 {
		t.Fatalf("expected orphaned check to still probe target, got %d hits", hits.Load())
	}

	// Re-linking clears the orphaned flag.
	newNodeID := createTestNode(t, env, "pve-02")
	rec = env.doJSON(t, http.MethodPatch, "/api/v1/checks/"+nodeCheck.ID, map[string]any{
		"entity_type": "node",
		"entity_id":   newNodeID,
	}, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("relink check: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var relinked checks.Check
	if err := json.Unmarshal(rec.Body.Bytes(), &relinked); err != nil {
		t.Fatalf("decode relinked check: %v", err)
	}
	if relinked.Orphaned || relinked.EntityID != newNodeID || relinked.EntityLabel != "pve-02" {
		t.Fatalf("expected relinked check to clear orphaned, got %+v", relinked)
	}
}

func TestEntityHealthRollupAndNonCascading(t *testing.T) {
	env := newChecksTestEnv(t)

	var failCheck2 atomic.Bool
	srv1 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv1.Close()

	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if failCheck2.Load() {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv2.Close()

	nodeID := createTestNode(t, env, "app-host")
	svcID := createTestService(t, env, map[string]any{
		"name":    "Web App",
		"node_id": nodeID,
		"url":     srv1.URL,
	})

	getHealth := func(entityType, entityID string) checks.EntityHealthSummary {
		t.Helper()
		rec := env.doJSON(t, http.MethodGet, "/api/v1/entities/"+entityType+"/"+entityID+"/health", nil, env.cookie, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("get entity health (%s/%s): expected 200, got %d: %s", entityType, entityID, rec.Code, rec.Body.String())
		}
		var out checks.EntityHealthSummary
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode entity health: %v", err)
		}
		return out
	}

	// 1. No Checks -> Unknown.
	if h := getHealth("service", svcID); h.Health != checks.HealthUnknown || h.TotalChecks != 0 {
		t.Fatalf("expected unknown with 0 checks, got %+v", h)
	}

	// 2. Add two Checks, neither has run yet -> Unknown.
	createLinked := func(name, target, entityType, entityID string) string {
		rec := env.doJSON(t, http.MethodPost, "/api/v1/checks", map[string]any{
			"name":              name,
			"type":              "http",
			"target":            target,
			"entity_type":       entityType,
			"entity_id":         entityID,
			"failure_threshold": 1,
			"success_threshold": 1,
		}, env.cookie, "")
		if rec.Code != http.StatusCreated {
			t.Fatalf("create check %s: expected 201, got %d: %s", name, rec.Code, rec.Body.String())
		}
		var c checks.Check
		_ = json.Unmarshal(rec.Body.Bytes(), &c)
		return c.ID
	}

	chk1ID := createLinked("Web 1", srv1.URL, "service", svcID)
	chk2ID := createLinked("Web 2", srv2.URL, "service", svcID)

	if h := getHealth("service", svcID); h.Health != checks.HealthUnknown || h.UnknownChecks != 2 {
		t.Fatalf("expected unknown when no checks have run, got %+v", h)
	}

	// 3. Run chk1 (Healthy), chk2 still Unknown -> Healthy.
	rec := env.doJSON(t, http.MethodPost, "/api/v1/checks/"+chk1ID+"/run", nil, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("run chk1: expected 200, got %d", rec.Code)
	}
	if h := getHealth("service", svcID); h.Health != checks.HealthHealthy || h.HealthyChecks != 1 || h.UnknownChecks != 1 {
		t.Fatalf("expected healthy when 1 healthy and 1 unknown, got %+v", h)
	}

	// 4. Make chk2 fail -> Unhealthy (worst of enabled).
	failCheck2.Store(true)
	rec = env.doJSON(t, http.MethodPost, "/api/v1/checks/"+chk2ID+"/run", nil, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("run chk2: expected 200, got %d", rec.Code)
	}
	if h := getHealth("service", svcID); h.Health != checks.HealthUnhealthy || h.UnhealthyChecks != 1 {
		t.Fatalf("expected unhealthy when one enabled check is unhealthy, got %+v", h)
	}

	// Non-cascading: Node has no Checks of its own, so Node Health stays Unknown even though its Service is Unhealthy.
	if h := getHealth("node", nodeID); h.Health != checks.HealthUnknown {
		t.Fatalf("expected parent node health NOT to cascade from unhealthy service, got %q", h.Health)
	}

	// 5. Pause the Unhealthy check -> remaining enabled check is Healthy, so Entity Health is Healthy.
	rec = env.doJSON(t, http.MethodPatch, "/api/v1/checks/"+chk2ID, map[string]any{"enabled": false}, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("pause chk2: expected 200, got %d", rec.Code)
	}
	if h := getHealth("service", svcID); h.Health != checks.HealthHealthy || h.PausedChecks != 1 || h.EnabledChecks != 1 {
		t.Fatalf("expected healthy when unhealthy check is paused, got %+v", h)
	}

	// 6. Pause the remaining check too -> all Checks paused -> Entity Health is Paused.
	rec = env.doJSON(t, http.MethodPatch, "/api/v1/checks/"+chk1ID, map[string]any{"enabled": false}, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("pause chk1: expected 200, got %d", rec.Code)
	}
	if h := getHealth("service", svcID); h.Health != checks.HealthPaused || h.PausedChecks != 2 || h.EnabledChecks != 0 {
		t.Fatalf("expected paused when all checks are paused, got %+v", h)
	}
}

func TestCheckSuggestionRulesAndHiding(t *testing.T) {
	env := newChecksTestEnv(t)

	// Set up Subnet, Nodes (one with IP, one without), Services (URL, TCP-only, UDP-only),
	// DNS Zone + Records (A, AAAA, CNAME, TXT), and a Proxy Route.
	subnetID := createTestSubnet(t, env, "LAN", "10.30.0.0/24")
	nodeWithIP := createTestNode(t, env, "nas-01")
	_ = createTestNode(t, env, "unassigned-node")
	ipID := createTestIPAllocation(t, env, subnetID, "10.30.0.10", nodeWithIP)

	svcHTTP := createTestService(t, env, map[string]any{
		"name":    "Jellyfin",
		"node_id": nodeWithIP,
		"url":     "http://10.30.0.10:8096",
	})
	svcTCP := createTestService(t, env, map[string]any{
		"name":             "Postgres",
		"node_id":          nodeWithIP,
		"ip_allocation_id": ipID,
		"port":             5432,
		"protocol":         "tcp",
	})
	_ = createTestService(t, env, map[string]any{
		"name":     "WireGuard",
		"node_id":  nodeWithIP,
		"port":     51820,
		"protocol": "udp",
	})

	zoneID := createTestDNSZone(t, env, "home.arpa")
	recA := createTestDNSRecord(t, env, zoneID, map[string]any{
		"record_type": "A",
		"name":        "nas",
		"value":       "10.30.0.10",
	})
	recAAAA := createTestDNSRecord(t, env, zoneID, map[string]any{
		"record_type": "AAAA",
		"name":        "nas6",
		"value":       "fd00:30::10",
	})
	recCNAME := createTestDNSRecord(t, env, zoneID, map[string]any{
		"record_type": "CNAME",
		"name":        "media",
		"value":       "nas.home.arpa",
	})
	_ = createTestDNSRecord(t, env, zoneID, map[string]any{
		"record_type": "TXT",
		"name":        "@",
		"value":       "v=spf1 -all",
	})

	routeID := createTestProxyRoute(t, env, map[string]any{
		"hostname":     "media.home.arpa",
		"upstream_url": "http://10.30.0.10:8096",
		"tls_mode":     "auto",
	})

	// Suggestions are never created automatically.
	rec := env.doJSON(t, http.MethodGet, "/api/v1/checks", nil, env.cookie, "")
	var checkList checks.CheckListResult
	_ = json.Unmarshal(rec.Body.Bytes(), &checkList)
	if checkList.Total != 0 {
		t.Fatalf("expected 0 auto-created checks, got %d", checkList.Total)
	}

	// Fetch all suggestions across the inventory.
	rec = env.doJSON(t, http.MethodGet, "/api/v1/checks/suggestions", nil, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list suggestions: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var suggestions checks.CheckSuggestionListResult
	if err := json.Unmarshal(rec.Body.Bytes(), &suggestions); err != nil {
		t.Fatalf("decode suggestions: %v", err)
	}

	// Expected suggestions (8 total):
	// 1. Node nas-01 -> ICMP 10.30.0.10
	// 2. Service Jellyfin -> HTTP http://10.30.0.10:8096 (2xx)
	// 3. Service Postgres -> TCP 10.30.0.10:5432
	// 4. DNS Record A nas.home.arpa -> DNS A nas.home.arpa (answer eq 10.30.0.10)
	// 5. DNS Record AAAA nas6.home.arpa -> DNS AAAA nas6.home.arpa (answer eq fd00:30::10)
	// 6. DNS Record CNAME media.home.arpa -> DNS CNAME media.home.arpa (answer eq nas.home.arpa)
	// 7. Proxy Route media.home.arpa -> HTTP https://media.home.arpa (2xx)
	// 8. Proxy Route media.home.arpa -> TLS media.home.arpa:443 (cert_days_remaining gte 14)
	if suggestions.Total != 8 {
		t.Fatalf("expected 8 suggestions, got %d: %+v", suggestions.Total, suggestions.Items)
	}

	findSug := func(entityType, entityID string, chkType checks.CheckType) *checks.CheckSuggestion {
		for i := range suggestions.Items {
			s := &suggestions.Items[i]
			if s.EntityType == entityType && s.EntityID == entityID && s.Type == chkType {
				return s
			}
		}
		return nil
	}

	if s := findSug("node", nodeWithIP, checks.CheckTypeICMP); s == nil || s.Target != "10.30.0.10" {
		t.Fatalf("missing/wrong node ICMP suggestion: %+v", s)
	}
	if s := findSug("service", svcHTTP, checks.CheckTypeHTTP); s == nil || s.Target != "http://10.30.0.10:8096" || len(s.Conditions) != 1 || s.Conditions[0].Value != "2xx" {
		t.Fatalf("missing/wrong service HTTP suggestion: %+v", s)
	}
	if s := findSug("service", svcTCP, checks.CheckTypeTCP); s == nil || s.Target != "10.30.0.10:5432" {
		t.Fatalf("missing/wrong service TCP suggestion: %+v", s)
	}
	if s := findSug("dns_record", recA, checks.CheckTypeDNS); s == nil || s.Target != "nas.home.arpa" || s.DNSRecordType != "A" || s.Conditions[0].Value != "10.30.0.10" {
		t.Fatalf("missing/wrong DNS A suggestion: %+v", s)
	}
	if s := findSug("dns_record", recAAAA, checks.CheckTypeDNS); s == nil || s.Target != "nas6.home.arpa" || s.DNSRecordType != "AAAA" || s.Conditions[0].Value != "fd00:30::10" {
		t.Fatalf("missing/wrong DNS AAAA suggestion: %+v", s)
	}
	if s := findSug("dns_record", recCNAME, checks.CheckTypeDNS); s == nil || s.Target != "media.home.arpa" || s.DNSRecordType != "CNAME" || s.Conditions[0].Value != "nas.home.arpa" {
		t.Fatalf("missing/wrong DNS CNAME suggestion: %+v", s)
	}
	if s := findSug("proxy_route", routeID, checks.CheckTypeHTTP); s == nil || s.Target != "https://media.home.arpa" {
		t.Fatalf("missing/wrong proxy route HTTPS suggestion: %+v", s)
	}
	if s := findSug("proxy_route", routeID, checks.CheckTypeTLS); s == nil || s.Target != "media.home.arpa:443" || s.Conditions[0].Field != "cert_days_remaining" || s.Conditions[0].Value != "14" {
		t.Fatalf("missing/wrong proxy route TLS suggestion: %+v", s)
	}

	// DNS Zone produces zero suggestions.
	rec = env.doJSON(t, http.MethodGet, "/api/v1/checks/suggestions?entity_type=dns_zone&entity_id="+zoneID, nil, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("zone suggestions: expected 200, got %d", rec.Code)
	}
	var zoneSugs checks.CheckSuggestionListResult
	_ = json.Unmarshal(rec.Body.Bytes(), &zoneSugs)
	if zoneSugs.Total != 0 {
		t.Fatalf("expected 0 suggestions for DNS zone, got %d", zoneSugs.Total)
	}

	// Create a standalone Check covering https://media.home.arpa -> HTTPS suggestion disappears, TLS remains.
	rec = env.doJSON(t, http.MethodPost, "/api/v1/checks", map[string]any{
		"name":   "Standalone Media HTTPS",
		"type":   "http",
		"target": "https://media.home.arpa",
	}, env.cookie, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("create covering check: expected 201, got %d: %s", rec.Code, rec.Body.String())
	}

	rec = env.doJSON(t, http.MethodGet, "/api/v1/checks/suggestions?entity_type=proxy_route&entity_id="+routeID, nil, env.cookie, "")
	var routeSugs checks.CheckSuggestionListResult
	_ = json.Unmarshal(rec.Body.Bytes(), &routeSugs)
	if routeSugs.Total != 1 || routeSugs.Items[0].Type != checks.CheckTypeTLS {
		t.Fatalf("expected only TLS suggestion left after HTTPS covered, got %+v", routeSugs.Items)
	}
}

func TestCheckTargetDriftAndOneClickUpdate(t *testing.T) {
	env := newChecksTestEnv(t)

	nodeID := createTestNode(t, env, "app-node")
	svcID := createTestService(t, env, map[string]any{
		"name":    "API",
		"node_id": nodeID,
		"url":     "http://10.40.0.10:8080",
	})

	// Create linked Check matching the Service's initial URL.
	rec := env.doJSON(t, http.MethodPost, "/api/v1/checks", map[string]any{
		"name":        "API HTTP",
		"type":        "http",
		"target":      "http://10.40.0.10:8080",
		"entity_type": "service",
		"entity_id":   svcID,
	}, env.cookie, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("create check: expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var created checks.Check
	_ = json.Unmarshal(rec.Body.Bytes(), &created)
	if created.Drift != nil {
		t.Fatalf("expected no drift initially, got %+v", created.Drift)
	}

	// Change the Service's URL. Check target must NOT change silently, and drift hint must appear.
	rec = env.doJSON(t, http.MethodPatch, "/api/v1/services/"+svcID, map[string]any{
		"url": "https://api.home.arpa",
	}, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("update service url: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	rec = env.doJSON(t, http.MethodGet, "/api/v1/checks/"+created.ID, nil, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get drifted check: expected 200, got %d", rec.Code)
	}
	var drifted checks.Check
	_ = json.Unmarshal(rec.Body.Bytes(), &drifted)
	if drifted.Target != "http://10.40.0.10:8080" {
		t.Fatalf("check target changed silently! expected http://10.40.0.10:8080, got %q", drifted.Target)
	}
	if drifted.Drift == nil || drifted.Drift.ExpectedTarget != "https://api.home.arpa" {
		t.Fatalf("expected drift pointing to https://api.home.arpa, got %+v", drifted.Drift)
	}

	// One-click update via PATCH sets target to expected_target and clears drift.
	rec = env.doJSON(t, http.MethodPatch, "/api/v1/checks/"+created.ID, map[string]any{
		"target": drifted.Drift.ExpectedTarget,
	}, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("resolve drift: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var resolved checks.Check
	_ = json.Unmarshal(rec.Body.Bytes(), &resolved)
	if resolved.Target != "https://api.home.arpa" || resolved.Drift != nil {
		t.Fatalf("expected drift cleared after update, got target=%q drift=%+v", resolved.Target, resolved.Drift)
	}
}

func createTestNode(t *testing.T, env *checksTestEnv, name string) string {
	t.Helper()
	rec := env.doJSON(t, http.MethodPost, "/api/v1/nodes", map[string]any{
		"name":      name,
		"node_type": "vm",
		"status":    "active",
	}, env.cookie, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("create node %s: expected 201, got %d: %s", name, rec.Code, rec.Body.String())
	}
	var out struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return out.ID
}

func createTestSubnet(t *testing.T, env *checksTestEnv, name, cidr string) string {
	t.Helper()
	rec := env.doJSON(t, http.MethodPost, "/api/v1/subnets", map[string]any{
		"name": name,
		"cidr": cidr,
	}, env.cookie, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("create subnet %s: expected 201, got %d: %s", name, rec.Code, rec.Body.String())
	}
	var out struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return out.ID
}

func createTestIPAllocation(t *testing.T, env *checksTestEnv, subnetID, address, nodeID string) string {
	t.Helper()
	rec := env.doJSON(t, http.MethodPost, "/api/v1/ip-allocations", map[string]any{
		"subnet_id":       subnetID,
		"address":         address,
		"allocation_type": "static",
		"status":          "active",
		"node_id":         nodeID,
	}, env.cookie, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("create ip %s: expected 201, got %d: %s", address, rec.Code, rec.Body.String())
	}
	var out struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return out.ID
}

func createTestService(t *testing.T, env *checksTestEnv, body map[string]any) string {
	t.Helper()
	rec := env.doJSON(t, http.MethodPost, "/api/v1/services", body, env.cookie, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("create service: expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var out struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return out.ID
}

func createTestDNSZone(t *testing.T, env *checksTestEnv, name string) string {
	t.Helper()
	rec := env.doJSON(t, http.MethodPost, "/api/v1/dns/zones", map[string]any{
		"name": name,
	}, env.cookie, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("create dns zone %s: expected 201, got %d: %s", name, rec.Code, rec.Body.String())
	}
	var out struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return out.ID
}

func createTestDNSRecord(t *testing.T, env *checksTestEnv, zoneID string, body map[string]any) string {
	t.Helper()
	payload := map[string]any{"zone_id": zoneID}
	for k, v := range body {
		payload[k] = v
	}
	rec := env.doJSON(t, http.MethodPost, "/api/v1/dns/records", payload, env.cookie, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("create dns record: expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var out struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return out.ID
}

func createTestProxyRoute(t *testing.T, env *checksTestEnv, body map[string]any) string {
	t.Helper()
	rec := env.doJSON(t, http.MethodPost, "/api/v1/proxy-routes", body, env.cookie, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("create proxy route: expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var out struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return out.ID
}

func TestIgnoreAndRestoreSuggestions(t *testing.T) {
	env := newChecksTestEnv(t)

	nodeID := createTestNode(t, env, "app-node")
	svcID := createTestService(t, env, map[string]any{
		"name":    "Jellyfin",
		"node_id": nodeID,
		"url":     "http://10.50.0.10:8096",
	})
	zoneID := createTestDNSZone(t, env, "home.arpa")
	recAID := createTestDNSRecord(t, env, zoneID, map[string]any{
		"record_type": "A",
		"name":        "media",
		"value":       "10.50.0.10",
	})

	// Initially both suggestions are active and none are ignored.
	rec := env.doJSON(t, http.MethodGet, "/api/v1/checks/suggestions", nil, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list active suggestions: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var active checks.CheckSuggestionListResult
	_ = json.Unmarshal(rec.Body.Bytes(), &active)
	if active.Total != 2 {
		t.Fatalf("expected 2 active suggestions initially, got %d: %+v", active.Total, active.Items)
	}

	rec = env.doJSON(t, http.MethodGet, "/api/v1/checks/suggestions?ignored=true", nil, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list ignored suggestions: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var ignored checks.CheckSuggestionListResult
	_ = json.Unmarshal(rec.Body.Bytes(), &ignored)
	if ignored.Total != 0 {
		t.Fatalf("expected 0 ignored suggestions initially, got %d: %+v", ignored.Total, ignored.Items)
	}

	// Ignore the service HTTP suggestion (idempotent).
	ignoreSvcBody := map[string]any{
		"entity_type": "service",
		"entity_id":   svcID,
		"type":        "http",
		"target":      "http://10.50.0.10:8096",
	}
	rec = env.doJSON(t, http.MethodPost, "/api/v1/checks/suggestions/ignore", ignoreSvcBody, env.cookie, "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("ignore service suggestion: expected 204, got %d: %s", rec.Code, rec.Body.String())
	}
	rec = env.doJSON(t, http.MethodPost, "/api/v1/checks/suggestions/ignore", ignoreSvcBody, env.cookie, "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("ignore service suggestion (idempotent): expected 204, got %d: %s", rec.Code, rec.Body.String())
	}

	// Ignore the DNS A suggestion (with dns_record_type).
	ignoreDNSBody := map[string]any{
		"entity_type":     "dns_record",
		"entity_id":       recAID,
		"type":            "dns",
		"target":          "media.home.arpa",
		"dns_record_type": "A",
	}
	rec = env.doJSON(t, http.MethodPost, "/api/v1/checks/suggestions/ignore", ignoreDNSBody, env.cookie, "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("ignore dns suggestion: expected 204, got %d: %s", rec.Code, rec.Body.String())
	}

	// Active list (default and ignored=false) is now empty; ignored=true returns both.
	for _, path := range []string{"/api/v1/checks/suggestions", "/api/v1/checks/suggestions?ignored=false"} {
		rec = env.doJSON(t, http.MethodGet, path, nil, env.cookie, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s: expected 200, got %d", path, rec.Code)
		}
		var list checks.CheckSuggestionListResult
		_ = json.Unmarshal(rec.Body.Bytes(), &list)
		if list.Total != 0 {
			t.Fatalf("GET %s: expected 0 active suggestions, got %d: %+v", path, list.Total, list.Items)
		}
	}

	rec = env.doJSON(t, http.MethodGet, "/api/v1/checks/suggestions?ignored=true", nil, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET ignored=true: expected 200, got %d", rec.Code)
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &ignored)
	if ignored.Total != 2 {
		t.Fatalf("expected 2 ignored suggestions, got %d: %+v", ignored.Total, ignored.Items)
	}

	// Entity Health summary omits ignored suggestions.
	rec = env.doJSON(t, http.MethodGet, "/api/v1/entities/service/"+svcID+"/health", nil, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get service health: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var health checks.EntityHealthSummary
	_ = json.Unmarshal(rec.Body.Bytes(), &health)
	if len(health.Suggestions) != 0 {
		t.Fatalf("expected 0 suggestions in entity health after ignore, got %+v", health.Suggestions)
	}

	// Restore the service suggestion (idempotent).
	rec = env.doJSON(t, http.MethodDelete, "/api/v1/checks/suggestions/ignore", ignoreSvcBody, env.cookie, "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("restore service suggestion: expected 204, got %d: %s", rec.Code, rec.Body.String())
	}
	rec = env.doJSON(t, http.MethodDelete, "/api/v1/checks/suggestions/ignore", ignoreSvcBody, env.cookie, "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("restore service suggestion (idempotent): expected 204, got %d: %s", rec.Code, rec.Body.String())
	}

	// Service suggestion is back in active list and Entity Health; DNS suggestion stays ignored.
	rec = env.doJSON(t, http.MethodGet, "/api/v1/checks/suggestions", nil, env.cookie, "")
	_ = json.Unmarshal(rec.Body.Bytes(), &active)
	if active.Total != 1 || active.Items[0].EntityID != svcID {
		t.Fatalf("expected only restored service suggestion active, got %+v", active.Items)
	}

	rec = env.doJSON(t, http.MethodGet, "/api/v1/checks/suggestions?ignored=true", nil, env.cookie, "")
	_ = json.Unmarshal(rec.Body.Bytes(), &ignored)
	if ignored.Total != 1 || ignored.Items[0].EntityID != recAID {
		t.Fatalf("expected only dns suggestion ignored, got %+v", ignored.Items)
	}

	rec = env.doJSON(t, http.MethodGet, "/api/v1/entities/service/"+svcID+"/health", nil, env.cookie, "")
	_ = json.Unmarshal(rec.Body.Bytes(), &health)
	if len(health.Suggestions) != 1 || health.Suggestions[0].Target != "http://10.50.0.10:8096" {
		t.Fatalf("expected restored service suggestion in entity health, got %+v", health.Suggestions)
	}
}

func TestIgnoredSuggestionsEdgeCases(t *testing.T) {
	env := newChecksTestEnv(t)

	nodeID := createTestNode(t, env, "edge-node")
	svcID := createTestService(t, env, map[string]any{
		"name":    "Grafana",
		"node_id": nodeID,
		"url":     "http://10.60.0.10:3000",
	})
	routeID := createTestProxyRoute(t, env, map[string]any{
		"hostname":     "grafana.home.arpa",
		"upstream_url": "http://10.60.0.10:3000",
		"tls_mode":     "auto",
	})

	// 1. Ignore Service suggestion, then change Service URL -> new target appears as active Suggestion.
	rec := env.doJSON(t, http.MethodPost, "/api/v1/checks/suggestions/ignore", map[string]any{
		"entity_type": "service",
		"entity_id":   svcID,
		"type":        "http",
		"target":      "http://10.60.0.10:3000",
	}, env.cookie, "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("ignore service suggestion: expected 204, got %d: %s", rec.Code, rec.Body.String())
	}

	rec = env.doJSON(t, http.MethodPatch, "/api/v1/services/"+svcID, map[string]any{
		"url": "http://10.60.0.11:3000",
	}, env.cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("update service url: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	rec = env.doJSON(t, http.MethodGet, "/api/v1/checks/suggestions?entity_type=service&entity_id="+svcID, nil, env.cookie, "")
	var activeSvc checks.CheckSuggestionListResult
	_ = json.Unmarshal(rec.Body.Bytes(), &activeSvc)
	if activeSvc.Total != 1 || activeSvc.Items[0].Target != "http://10.60.0.11:3000" {
		t.Fatalf("expected changed target to appear as new active suggestion, got %+v", activeSvc.Items)
	}

	rec = env.doJSON(t, http.MethodGet, "/api/v1/checks/suggestions?entity_type=service&entity_id="+svcID+"&ignored=true", nil, env.cookie, "")
	var ignoredSvc checks.CheckSuggestionListResult
	_ = json.Unmarshal(rec.Body.Bytes(), &ignoredSvc)
	if ignoredSvc.Total != 0 {
		t.Fatalf("expected old ignored target not to be listed after target change, got %+v", ignoredSvc.Items)
	}

	// 2. Ignore Proxy Route HTTPS suggestion, then create a Check covering it -> appears in neither active nor ignored list.
	rec = env.doJSON(t, http.MethodPost, "/api/v1/checks/suggestions/ignore", map[string]any{
		"entity_type": "proxy_route",
		"entity_id":   routeID,
		"type":        "http",
		"target":      "https://grafana.home.arpa",
	}, env.cookie, "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("ignore route https suggestion: expected 204, got %d: %s", rec.Code, rec.Body.String())
	}

	rec = env.doJSON(t, http.MethodPost, "/api/v1/checks", map[string]any{
		"name":   "Grafana HTTPS",
		"type":   "http",
		"target": "https://grafana.home.arpa",
	}, env.cookie, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("create covering check: expected 201, got %d: %s", rec.Code, rec.Body.String())
	}

	rec = env.doJSON(t, http.MethodGet, "/api/v1/checks/suggestions?entity_type=proxy_route&entity_id="+routeID, nil, env.cookie, "")
	var activeRoute checks.CheckSuggestionListResult
	_ = json.Unmarshal(rec.Body.Bytes(), &activeRoute)
	if activeRoute.Total != 1 || activeRoute.Items[0].Type != checks.CheckTypeTLS {
		t.Fatalf("expected only TLS suggestion active after HTTPS covered, got %+v", activeRoute.Items)
	}

	rec = env.doJSON(t, http.MethodGet, "/api/v1/checks/suggestions?entity_type=proxy_route&entity_id="+routeID+"&ignored=true", nil, env.cookie, "")
	var ignoredRoute checks.CheckSuggestionListResult
	_ = json.Unmarshal(rec.Body.Bytes(), &ignoredRoute)
	if ignoredRoute.Total != 0 {
		t.Fatalf("expected covered ignored suggestion to appear in neither list, got %+v", ignoredRoute.Items)
	}

	// 3. Ignore remaining Proxy Route TLS suggestion, then delete Proxy Route -> dismissal is removed and not listed.
	rec = env.doJSON(t, http.MethodPost, "/api/v1/checks/suggestions/ignore", map[string]any{
		"entity_type": "proxy_route",
		"entity_id":   routeID,
		"type":        "tls",
		"target":      "grafana.home.arpa:443",
	}, env.cookie, "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("ignore route tls suggestion: expected 204, got %d: %s", rec.Code, rec.Body.String())
	}

	rec = env.doJSON(t, http.MethodDelete, "/api/v1/proxy-routes/"+routeID, nil, env.cookie, "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete proxy route: expected 204, got %d: %s", rec.Code, rec.Body.String())
	}

	rec = env.doJSON(t, http.MethodGet, "/api/v1/checks/suggestions?ignored=true", nil, env.cookie, "")
	var ignoredAll checks.CheckSuggestionListResult
	_ = json.Unmarshal(rec.Body.Bytes(), &ignoredAll)
	if ignoredAll.Total != 0 {
		t.Fatalf("expected 0 ignored suggestions after entity deletion, got %+v", ignoredAll.Items)
	}

	rec = env.doJSON(t, http.MethodGet, "/api/v1/checks/suggestions?entity_type=proxy_route&entity_id="+routeID, nil, env.cookie, "")
	var deletedRouteActive checks.CheckSuggestionListResult
	_ = json.Unmarshal(rec.Body.Bytes(), &deletedRouteActive)
	if deletedRouteActive.Total != 0 {
		t.Fatalf("expected 0 active suggestions for deleted proxy_route, got %+v", deletedRouteActive.Items)
	}
}
