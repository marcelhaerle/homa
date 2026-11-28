package api_test

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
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

type fakeTechRecord struct {
	Name     string         `json:"name"`
	Type     string         `json:"type"`
	TTL      int            `json:"ttl"`
	RData    map[string]any `json:"rData"`
	Comments string         `json:"comments"`
	Disabled bool           `json:"disabled"`
}

type fakeTechnitiumServer struct {
	mu            sync.Mutex
	token         string
	zones         map[string][]fakeTechRecord
	mutationCalls int
	server        *httptest.Server
}

func newFakeTechnitiumServer(t *testing.T, token string) *fakeTechnitiumServer {
	t.Helper()
	f := &fakeTechnitiumServer{
		token: token,
		zones: make(map[string][]fakeTechRecord),
	}
	f.server = httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fakeTechnitiumServer) URL() string {
	return f.server.URL
}

func (f *fakeTechnitiumServer) AddZone(zone string, initial ...fakeTechRecord) {
	f.mu.Lock()
	defer f.mu.Unlock()
	recs := append([]fakeTechRecord(nil), initial...)
	f.zones[strings.ToLower(zone)] = recs
}

func (f *fakeTechnitiumServer) Records(zone string) []fakeTechRecord {
	f.mu.Lock()
	defer f.mu.Unlock()
	recs := f.zones[strings.ToLower(zone)]
	out := make([]fakeTechRecord, len(recs))
	copy(out, recs)
	return out
}

func (f *fakeTechnitiumServer) MutationCalls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.mutationCalls
}

func (f *fakeTechnitiumServer) ExternalMutateA(zone, fqdn, newIP string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	recs := f.zones[strings.ToLower(zone)]
	for i := range recs {
		if strings.EqualFold(recs[i].Name, fqdn) && strings.EqualFold(recs[i].Type, "A") {
			recs[i].RData = map[string]any{"ipAddress": newIP}
			return
		}
	}
}

func (f *fakeTechnitiumServer) ExternalDelete(zone, fqdn, recType string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	z := strings.ToLower(zone)
	recs := f.zones[z]
	next := make([]fakeTechRecord, 0, len(recs))
	for _, r := range recs {
		if strings.EqualFold(r.Name, fqdn) && strings.EqualFold(r.Type, recType) {
			continue
		}
		next = append(next, r)
	}
	f.zones[z] = next
}

func (f *fakeTechnitiumServer) ExternalDisable(zone, fqdn, recType string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	recs := f.zones[strings.ToLower(zone)]
	for i := range recs {
		if strings.EqualFold(recs[i].Name, fqdn) && strings.EqualFold(recs[i].Type, recType) {
			recs[i].Disabled = true
			return
		}
	}
}

func (f *fakeTechnitiumServer) handle(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	tok := r.FormValue("token")
	w.Header().Set("Content-Type", "application/json")
	if tok != f.token {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":       "invalid-token",
			"errorMessage": "Invalid API token.",
		})
		return
	}

	switch r.URL.Path {
	case "/api/zones/list":
		f.mu.Lock()
		zones := make([]map[string]any, 0, len(f.zones))
		for z := range f.zones {
			zones = append(zones, map[string]any{"name": z, "type": "Primary"})
		}
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":   "ok",
			"response": map[string]any{"zones": zones},
		})

	case "/api/zones/records/get":
		zone := strings.ToLower(strings.TrimSpace(r.FormValue("zone")))
		if zone == "" {
			zone = strings.ToLower(strings.TrimSpace(r.FormValue("domain")))
		}
		f.mu.Lock()
		recs, exists := f.zones[zone]
		f.mu.Unlock()
		if !exists {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status":       "error",
				"errorMessage": fmt.Sprintf("No such zone was found: %s", zone),
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status": "ok",
			"response": map[string]any{
				"zone":    map[string]any{"name": zone, "type": "Primary"},
				"records": recs,
			},
		})

	case "/api/zones/records/add":
		f.mu.Lock()
		defer f.mu.Unlock()
		f.mutationCalls++
		zone := strings.ToLower(strings.TrimSpace(r.FormValue("zone")))
		if _, exists := f.zones[zone]; !exists {
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "error", "errorMessage": "zone not found"})
			return
		}
		rec := fakeTechRecord{
			Name:     strings.ToLower(strings.TrimSpace(r.FormValue("domain"))),
			Type:     strings.ToUpper(strings.TrimSpace(r.FormValue("type"))),
			TTL:      parseIntDefault(r.FormValue("ttl"), 300),
			RData:    extractFakeRData(r, false),
			Comments: r.FormValue("comments"),
		}
		f.zones[zone] = append(f.zones[zone], rec)
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "response": map[string]any{"addedRecord": rec}})

	case "/api/zones/records/update":
		f.mu.Lock()
		defer f.mu.Unlock()
		f.mutationCalls++
		zone := strings.ToLower(strings.TrimSpace(r.FormValue("zone")))
		domain := strings.ToLower(strings.TrimSpace(r.FormValue("domain")))
		recType := strings.ToUpper(strings.TrimSpace(r.FormValue("type")))
		oldRData := extractFakeRData(r, false)
		newRData := extractFakeRData(r, true)
		if len(newRData) == 0 {
			newRData = oldRData
		}
		recs := f.zones[zone]
		found := false
		for i := range recs {
			if strings.EqualFold(recs[i].Name, domain) && strings.EqualFold(recs[i].Type, recType) {
				if recType == "CNAME" || fakeRDataMatches(recType, recs[i].RData, oldRData) {
					recs[i].TTL = parseIntDefault(r.FormValue("ttl"), recs[i].TTL)
					recs[i].RData = newRData
					if comments := r.FormValue("comments"); comments != "" {
						recs[i].Comments = comments
					}
					if disableVal := r.FormValue("disable"); disableVal != "" {
						recs[i].Disabled = strings.EqualFold(disableVal, "true")
					}
					found = true
					break
				}
			}
		}
		if !found {
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "error", "errorMessage": "record not found for update"})
			return
		}
		f.zones[zone] = recs
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "response": map[string]any{}})

	case "/api/zones/records/delete":
		f.mu.Lock()
		defer f.mu.Unlock()
		f.mutationCalls++
		zone := strings.ToLower(strings.TrimSpace(r.FormValue("zone")))
		domain := strings.ToLower(strings.TrimSpace(r.FormValue("domain")))
		recType := strings.ToUpper(strings.TrimSpace(r.FormValue("type")))
		targetRData := extractFakeRData(r, false)
		recs := f.zones[zone]
		next := make([]fakeTechRecord, 0, len(recs))
		deleted := false
		for _, rec := range recs {
			if !deleted && strings.EqualFold(rec.Name, domain) && strings.EqualFold(rec.Type, recType) && fakeRDataMatches(recType, rec.RData, targetRData) {
				deleted = true
				continue
			}
			next = append(next, rec)
		}
		if !deleted {
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "error", "errorMessage": "record not found for delete"})
			return
		}
		f.zones[zone] = next
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "response": map[string]any{}})

	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func parseIntDefault(raw string, def int) int {
	v, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || v <= 0 {
		return def
	}
	return v
}

func extractFakeRData(r *http.Request, updated bool) map[string]any {
	recType := strings.ToUpper(strings.TrimSpace(r.FormValue("type")))
	get := func(oldKey, newKey string) string {
		if updated {
			if v := r.FormValue(newKey); v != "" {
				return v
			}
			return ""
		}
		return r.FormValue(oldKey)
	}
	switch recType {
	case "A", "AAAA":
		if v := get("ipAddress", "newIpAddress"); v != "" {
			return map[string]any{"ipAddress": v}
		}
	case "CNAME":
		if updated {
			if v := r.FormValue("cname"); v != "" {
				return map[string]any{"cname": v}
			}
		} else if v := r.FormValue("cname"); v != "" {
			return map[string]any{"cname": v}
		}
	case "TXT":
		if v := get("text", "newText"); v != "" {
			return map[string]any{"text": v}
		}
	case "PTR":
		if v := get("ptrName", "newPtrName"); v != "" {
			return map[string]any{"ptrName": v}
		}
	case "NS":
		if v := get("nameServer", "newNameServer"); v != "" {
			return map[string]any{"nameServer": v}
		}
	case "MX":
		ex := get("exchange", "newExchange")
		pref := get("preference", "newPreference")
		if ex != "" {
			return map[string]any{"exchange": ex, "preference": parseIntDefault(pref, 10)}
		}
	case "SRV":
		target := get("target", "newTarget")
		if target != "" {
			return map[string]any{
				"priority": parseIntDefault(get("priority", "newPriority"), 0),
				"weight":   parseIntDefault(get("weight", "newWeight"), 0),
				"port":     parseIntDefault(get("port", "newPort"), 0),
				"target":   target,
			}
		}
	case "CAA":
		val := get("value", "newValue")
		if val != "" {
			return map[string]any{
				"flags": parseIntDefault(get("flags", "newFlags"), 0),
				"tag":   get("tag", "newTag"),
				"value": val,
			}
		}
	}
	return map[string]any{}
}

func fakeRDataMatches(recType string, a, b map[string]any) bool {
	if len(b) == 0 {
		return true
	}
	switch recType {
	case "A", "AAAA":
		return fmt.Sprint(a["ipAddress"]) == fmt.Sprint(b["ipAddress"])
	case "CNAME":
		return strings.EqualFold(fmt.Sprint(a["cname"]), fmt.Sprint(b["cname"]))
	case "TXT":
		return fmt.Sprint(a["text"]) == fmt.Sprint(b["text"])
	case "PTR":
		return strings.EqualFold(fmt.Sprint(a["ptrName"]), fmt.Sprint(b["ptrName"]))
	case "NS":
		return strings.EqualFold(fmt.Sprint(a["nameServer"]), fmt.Sprint(b["nameServer"]))
	case "MX":
		return strings.EqualFold(fmt.Sprint(a["exchange"]), fmt.Sprint(b["exchange"])) &&
			fmt.Sprint(a["preference"]) == fmt.Sprint(b["preference"])
	default:
		ab, _ := json.Marshal(a)
		bb, _ := json.Marshal(b)
		return string(ab) == string(bb)
	}
}

type planApplyTestEnv struct {
	handler http.Handler
	conn    *sql.DB
	runner  *jobs.Runner
	cookie  *http.Cookie
}

func newPlanApplyTestEnv(t *testing.T) planApplyTestEnv {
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
	invRepo := db.NewSQLiteInventoryRepository(conn)
	invSvc := inventory.NewService(invRepo)
	vault := secrets.NewVault(generateTestHexKey(t))
	autoRepo := db.NewSQLiteAutomationRepository(conn)
	jobRepo := db.NewSQLiteJobRepository(conn)
	runner := jobs.NewRunner(jobRepo, jobs.Options{WorkerCount: 2, SchedulerInterval: time.Hour})

	autoSvc := automation.NewService(autoRepo, vault, automation.DefaultRegistry(nil))
	autoSvc.ConfigureEngine(invSvc, runner)
	invSvc.SetDNSChangeHook(autoSvc.HandleDNSInventoryChange)
	invSvc.SetProxyRouteChangeHook(autoSvc.HandleProxyInventoryChange)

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

	return planApplyTestEnv{
		handler: handler,
		conn:    conn,
		runner:  runner,
		cookie:  cookie,
	}
}

func TestTechnitiumPlanApplyUnmanagedPreservationAndSSELogs(t *testing.T) {
	t.Parallel()

	env := newPlanApplyTestEnv(t)
	tech := newFakeTechnitiumServer(t, "tech-api-token-secret")
	tech.AddZone("homelab.local",
		fakeTechRecord{
			Name:  "homelab.local",
			Type:  "SOA",
			TTL:   900,
			RData: map[string]any{"primaryNameServer": "ns1.homelab.local"},
		},
		fakeTechRecord{
			Name:  "router.homelab.local",
			Type:  "A",
			TTL:   300,
			RData: map[string]any{"ipAddress": "10.0.10.1"},
		},
		fakeTechRecord{
			Name:  "manual.homelab.local",
			Type:  "A",
			TTL:   300,
			RData: map[string]any{"ipAddress": "10.0.10.5"},
		},
	)

	// 1. Create Technitium target.
	tgtRec := postJSON(t, env.handler, "/api/v1/automation/targets", map[string]any{
		"name":          "technitium-primary",
		"provider_type": "technitium_dns",
		"config":        map[string]any{"base_url": tech.URL()},
		"secrets":       map[string]string{"api_token": "tech-api-token-secret"},
	}, env.cookie)
	if tgtRec.Code != http.StatusCreated {
		t.Fatalf("create target: %d %s", tgtRec.Code, tgtRec.Body.String())
	}
	var target struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(tgtRec.Body.Bytes(), &target)

	// 2. Create Subnet + IP Allocation for dynamically linked DNS record.
	subRec := postJSON(t, env.handler, "/api/v1/subnets", map[string]any{
		"name": "Homelab LAN",
		"cidr": "10.0.10.0/24",
	}, env.cookie)
	if subRec.Code != http.StatusCreated {
		t.Fatalf("create subnet: %d %s", subRec.Code, subRec.Body.String())
	}
	var subnet struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(subRec.Body.Bytes(), &subnet)

	ipRec := postJSON(t, env.handler, "/api/v1/ip-allocations", map[string]any{
		"subnet_id": subnet.ID,
		"address":   "10.0.10.10",
		"status":    "active",
	}, env.cookie)
	if ipRec.Code != http.StatusCreated {
		t.Fatalf("create ip allocation: %d %s", ipRec.Code, ipRec.Body.String())
	}
	var ipAlloc struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(ipRec.Body.Bytes(), &ipAlloc)

	// 3. Create DNS Zone assigned to Technitium target + managed & unmanaged records.
	zoneRec := postJSON(t, env.handler, "/api/v1/dns/zones", map[string]any{
		"name":        "homelab.local",
		"default_ttl": 300,
		"target_id":   target.ID,
	}, env.cookie)
	if zoneRec.Code != http.StatusCreated {
		t.Fatalf("create dns zone: %d %s", zoneRec.Code, zoneRec.Body.String())
	}
	var zone struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(zoneRec.Body.Bytes(), &zone)

	for _, body := range []map[string]any{
		{"zone_id": zone.ID, "record_type": "A", "name": "grafana", "value": "10.0.10.20", "ttl": 600, "managed": true},
		{"zone_id": zone.ID, "record_type": "CNAME", "name": "wiki", "value": "grafana.homelab.local", "managed": true},
		{"zone_id": zone.ID, "record_type": "A", "name": "proxmox", "ip_allocation_id": ipAlloc.ID, "managed": true},
		{"zone_id": zone.ID, "record_type": "A", "name": "manual", "value": "10.0.10.5", "managed": false},
	} {
		rec := postJSON(t, env.handler, "/api/v1/dns/records", body, env.cookie)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create dns record %+v: %d %s", body, rec.Code, rec.Body.String())
		}
	}

	// 4. Trigger Plan via HTTP endpoint -> executes through job runner without mutating Technitium.
	planTriggerRec := postJSON(t, env.handler, "/api/v1/automation/targets/"+target.ID+"/plan", nil, env.cookie)
	if planTriggerRec.Code != http.StatusAccepted {
		t.Fatalf("POST /plan: expected 202, got %d: %s", planTriggerRec.Code, planTriggerRec.Body.String())
	}
	var planJob struct {
		ID      string `json:"id"`
		JobType string `json:"job_type"`
	}
	_ = json.Unmarshal(planTriggerRec.Body.Bytes(), &planJob)
	if planJob.JobType != "automation_plan" {
		t.Fatalf("expected job_type=automation_plan, got %q", planJob.JobType)
	}

	planJobDetail := waitForJobStatus(t, env.handler, env.cookie, planJob.ID, jobs.StatusSucceeded)
	planRunObj := planJobDetail["run"].(map[string]any)
	planSummaryObj := planRunObj["summary"].(map[string]any)
	planID, _ := planSummaryObj["plan_id"].(string)
	if planID == "" {
		t.Fatalf("expected plan_id in job run summary, got %+v", planSummaryObj)
	}
	if tech.MutationCalls() != 0 {
		t.Fatalf("Plan mutated remote Technitium DNS (%d calls)", tech.MutationCalls())
	}

	// 5. Inspect immutable Plan snapshot.
	planRec := getRequest(t, env.handler, "/api/v1/automation/plans/"+planID, "", env.cookie)
	if planRec.Code != http.StatusOK {
		t.Fatalf("GET /plans/%s: expected 200, got %d: %s", planID, planRec.Code, planRec.Body.String())
	}
	var planDetail struct {
		ID     string `json:"id"`
		Status string `json:"status"`
		Plan   struct {
			HasChanges bool `json:"has_changes"`
			Summary    struct {
				Creates   int `json:"creates"`
				Updates   int `json:"updates"`
				Deletes   int `json:"deletes"`
				NoOps     int `json:"no_ops"`
				Drifts    int `json:"drifts"`
				Unmanaged int `json:"unmanaged"`
			} `json:"summary"`
			Changes   []map[string]any `json:"changes"`
			Unmanaged []map[string]any `json:"unmanaged"`
		} `json:"plan"`
	}
	if err := json.Unmarshal(planRec.Body.Bytes(), &planDetail); err != nil {
		t.Fatalf("decode plan detail: %v", err)
	}
	if planDetail.Status != "pending" || !planDetail.Plan.HasChanges {
		t.Fatalf("expected pending plan with changes, got %+v", planDetail)
	}
	if planDetail.Plan.Summary.Creates != 3 || planDetail.Plan.Summary.Updates != 0 || planDetail.Plan.Summary.Deletes != 0 {
		t.Fatalf("expected 3 creates / 0 updates / 0 deletes, got %+v", planDetail.Plan.Summary)
	}
	if planDetail.Plan.Summary.Unmanaged != 2 {
		t.Fatalf("expected 2 unmanaged records surfaced (router & manual), got %+v", planDetail.Plan.Summary)
	}

	// 6. Explicitly Apply the reviewed Plan and verify live SSE streaming logs + progress.
	srv := httptest.NewServer(env.handler)
	t.Cleanup(srv.Close)

	applyTriggerRec := postJSON(t, env.handler, "/api/v1/automation/plans/"+planID+"/apply", nil, env.cookie)
	if applyTriggerRec.Code != http.StatusAccepted {
		t.Fatalf("POST /apply: expected 202, got %d: %s", applyTriggerRec.Code, applyTriggerRec.Body.String())
	}
	var applyJob struct {
		ID      string `json:"id"`
		JobType string `json:"job_type"`
	}
	_ = json.Unmarshal(applyTriggerRec.Body.Bytes(), &applyJob)
	if applyJob.JobType != "automation_apply" {
		t.Fatalf("expected job_type=automation_apply, got %q", applyJob.JobType)
	}

	// Subscribe to SSE stream for the Apply job (replays persisted logs + live events).
	sseCtx, cancelSSE := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancelSSE()
	sseReq, err := http.NewRequestWithContext(sseCtx, http.MethodGet, srv.URL+"/api/v1/jobs/"+applyJob.ID+"/events", nil)
	if err != nil {
		t.Fatalf("new sse req: %v", err)
	}
	sseReq.AddCookie(env.cookie)
	sseResp, err := srv.Client().Do(sseReq)
	if err != nil {
		t.Fatalf("connect apply sse: %v", err)
	}
	defer func() { _ = sseResp.Body.Close() }()

	scanner := bufio.NewScanner(sseResp.Body)
	var curEvent string
	var sawCreateLog, sawSucceeded bool
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "event: ") {
			curEvent = strings.TrimSpace(strings.TrimPrefix(line, "event: "))
			continue
		}
		if strings.HasPrefix(line, "data: ") {
			data := strings.TrimPrefix(line, "data: ")
			if curEvent == "log" && strings.Contains(data, "grafana.homelab.local") {
				sawCreateLog = true
			}
			if (curEvent == "snapshot" || curEvent == "status") && strings.Contains(data, `"status":"succeeded"`) {
				sawSucceeded = true
				if sawCreateLog {
					break
				}
			}
		}
	}
	if !sawSucceeded {
		t.Fatalf("expected SSE stream to report apply job succeeded")
	}
	if !sawCreateLog {
		t.Fatalf("expected SSE log stream to contain per-resource apply log for grafana.homelab.local")
	}

	// 7. Verify remote Technitium state: 3 managed records created AND unmanaged records untouched!
	remoteRecs := tech.Records("homelab.local")
	findRec := func(name, recType string) *fakeTechRecord {
		for i := range remoteRecs {
			if strings.EqualFold(remoteRecs[i].Name, name) && strings.EqualFold(remoteRecs[i].Type, recType) {
				return &remoteRecs[i]
			}
		}
		return nil
	}
	if r := findRec("grafana.homelab.local", "A"); r == nil || r.RData["ipAddress"] != "10.0.10.20" || r.TTL != 600 {
		t.Fatalf("expected grafana A 10.0.10.20 TTL=600 on Technitium, got %+v", r)
	}
	if r := findRec("wiki.homelab.local", "CNAME"); r == nil || r.RData["cname"] != "grafana.homelab.local" {
		t.Fatalf("expected wiki CNAME grafana.homelab.local on Technitium, got %+v", r)
	}
	if r := findRec("proxmox.homelab.local", "A"); r == nil || r.RData["ipAddress"] != "10.0.10.10" {
		t.Fatalf("expected dynamically IP-linked proxmox A 10.0.10.10 on Technitium, got %+v", r)
	}
	if r := findRec("router.homelab.local", "A"); r == nil || r.RData["ipAddress"] != "10.0.10.1" {
		t.Fatalf("expected unmanaged router.homelab.local to remain untouched, got %+v", r)
	}
	if r := findRec("manual.homelab.local", "A"); r == nil || r.RData["ipAddress"] != "10.0.10.5" {
		t.Fatalf("expected Homa managed=false manual.homelab.local to remain untouched, got %+v", r)
	}

	// 8. Verify target sync status updated to ok and plan status updated to applied.
	tgtGetRec := getRequest(t, env.handler, "/api/v1/automation/targets/"+target.ID, "", env.cookie)
	var tgtAfter struct {
		LastSyncStatus string  `json:"last_sync_status"`
		LastSyncedAt   *string `json:"last_synced_at"`
	}
	_ = json.Unmarshal(tgtGetRec.Body.Bytes(), &tgtAfter)
	if tgtAfter.LastSyncStatus != "ok" || tgtAfter.LastSyncedAt == nil {
		t.Fatalf("expected target last_sync_status=ok and last_synced_at populated, got %+v", tgtAfter)
	}

	planAfterRec := getRequest(t, env.handler, "/api/v1/automation/plans/"+planID, "", env.cookie)
	var planAfter struct {
		Status        string  `json:"status"`
		ApplyJobRunID *string `json:"apply_job_run_id"`
	}
	_ = json.Unmarshal(planAfterRec.Body.Bytes(), &planAfter)
	if planAfter.Status != "applied" || planAfter.ApplyJobRunID == nil || *planAfter.ApplyJobRunID != applyJob.ID {
		t.Fatalf("expected plan status=applied with apply_job_run_id=%s, got %+v", applyJob.ID, planAfter)
	}

	// 9. Re-applying an already-applied plan is rejected with 409 Conflict.
	reapplyRec := postJSON(t, env.handler, "/api/v1/automation/plans/"+planID+"/apply", nil, env.cookie)
	if reapplyRec.Code != http.StatusConflict {
		t.Fatalf("expected 409 re-applying applied plan, got %d: %s", reapplyRec.Code, reapplyRec.Body.String())
	}

	// 10. Re-running Plan now reports 0 changes (no_changes status, 3 no_ops, 2 unmanaged).
	noChangePlanID := triggerAndWaitForPlan(t, env.handler, env.cookie, target.ID)
	noChangeRec := getRequest(t, env.handler, "/api/v1/automation/plans/"+noChangePlanID, "", env.cookie)
	var noChangePlan struct {
		Status string `json:"status"`
		Plan   struct {
			HasChanges bool `json:"has_changes"`
			HasDrift   bool `json:"has_drift"`
			Summary    struct {
				Creates   int `json:"creates"`
				Updates   int `json:"updates"`
				Deletes   int `json:"deletes"`
				NoOps     int `json:"no_ops"`
				Unmanaged int `json:"unmanaged"`
			} `json:"summary"`
		} `json:"plan"`
	}
	_ = json.Unmarshal(noChangeRec.Body.Bytes(), &noChangePlan)
	if noChangePlan.Status != "no_changes" || noChangePlan.Plan.HasChanges || noChangePlan.Plan.Summary.NoOps != 3 || noChangePlan.Plan.Summary.Unmanaged != 2 {
		t.Fatalf("expected clean no_changes plan with 3 no_ops and 2 unmanaged, got %+v", noChangePlan)
	}
}

func triggerAndWaitForPlan(t *testing.T, handler http.Handler, cookie *http.Cookie, targetID string) string {
	t.Helper()
	rec := postJSON(t, handler, "/api/v1/automation/targets/"+targetID+"/plan", nil, cookie)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("POST /plan: expected 202, got %d: %s", rec.Code, rec.Body.String())
	}
	var job struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &job)
	detail := waitForJobStatus(t, handler, cookie, job.ID, jobs.StatusSucceeded)
	summary := detail["run"].(map[string]any)["summary"].(map[string]any)
	planID, _ := summary["plan_id"].(string)
	if planID == "" {
		t.Fatalf("missing plan_id in summary: %+v", summary)
	}
	return planID
}

func triggerAndWaitForApply(t *testing.T, handler http.Handler, cookie *http.Cookie, planID string) {
	t.Helper()
	rec := postJSON(t, handler, "/api/v1/automation/plans/"+planID+"/apply", nil, cookie)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("POST /apply: expected 202, got %d: %s", rec.Code, rec.Body.String())
	}
	var job struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &job)
	waitForJobStatus(t, handler, cookie, job.ID, jobs.StatusSucceeded)
}

func TestTechnitiumExternalDriftDetectionAndStalePlanRejection(t *testing.T) {
	t.Parallel()

	env := newPlanApplyTestEnv(t)
	tech := newFakeTechnitiumServer(t, "drift-token")
	tech.AddZone("homelab.local",
		fakeTechRecord{
			Name:  "router.homelab.local",
			Type:  "A",
			TTL:   300,
			RData: map[string]any{"ipAddress": "10.0.10.1"},
		},
	)

	tgtRec := postJSON(t, env.handler, "/api/v1/automation/targets", map[string]any{
		"name":          "technitium-drift",
		"provider_type": "technitium_dns",
		"config":        map[string]any{"base_url": tech.URL()},
		"secrets":       map[string]string{"api_token": "drift-token"},
	}, env.cookie)
	var target struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(tgtRec.Body.Bytes(), &target)

	zoneRec := postJSON(t, env.handler, "/api/v1/dns/zones", map[string]any{
		"name":        "homelab.local",
		"default_ttl": 300,
		"target_id":   target.ID,
	}, env.cookie)
	var zone struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(zoneRec.Body.Bytes(), &zone)

	createRec := func(name, recType, val string) string {
		r := postJSON(t, env.handler, "/api/v1/dns/records", map[string]any{
			"zone_id":     zone.ID,
			"record_type": recType,
			"name":        name,
			"value":       val,
			"managed":     true,
		}, env.cookie)
		if r.Code != http.StatusCreated {
			t.Fatalf("create record %s: %d %s", name, r.Code, r.Body.String())
		}
		var out struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(r.Body.Bytes(), &out)
		return out.ID
	}

	grafanaID := createRec("grafana", "A", "10.0.10.20")
	_ = createRec("wiki", "CNAME", "grafana.homelab.local")
	obsoleteID := createRec("obsolete", "A", "10.0.10.90")

	// Initial Plan & Apply establishes baseline managed state.
	initialPlanID := triggerAndWaitForPlan(t, env.handler, env.cookie, target.ID)
	triggerAndWaitForApply(t, env.handler, env.cookie, initialPlanID)

	// Introduce external drift directly on Technitium + delete one managed record in Homa.
	tech.ExternalMutateA("homelab.local", "grafana.homelab.local", "10.0.10.99")
	tech.ExternalDelete("homelab.local", "wiki.homelab.local", "CNAME")
	delRec := doRequest(t, env.handler, http.MethodDelete, "/api/v1/dns/records/"+obsoleteID, nil, "", env.cookie)
	if delRec.Code != http.StatusNoContent {
		t.Fatalf("delete obsolete record: %d", delRec.Code)
	}

	// Run Plan -> must detect 2 external drifts (update grafana, recreate wiki) + 1 intentional delete (obsolete).
	driftPlanID := triggerAndWaitForPlan(t, env.handler, env.cookie, target.ID)
	driftRec := getRequest(t, env.handler, "/api/v1/automation/plans/"+driftPlanID, "", env.cookie)
	var driftPlan struct {
		Status string `json:"status"`
		Plan   struct {
			HasDrift bool `json:"has_drift"`
			Summary  struct {
				Creates   int `json:"creates"`
				Updates   int `json:"updates"`
				Deletes   int `json:"deletes"`
				Drifts    int `json:"drifts"`
				Unmanaged int `json:"unmanaged"`
			} `json:"summary"`
		} `json:"plan"`
	}
	_ = json.Unmarshal(driftRec.Body.Bytes(), &driftPlan)
	if !driftPlan.Plan.HasDrift || driftPlan.Plan.Summary.Drifts != 2 ||
		driftPlan.Plan.Summary.Creates != 1 || driftPlan.Plan.Summary.Updates != 1 || driftPlan.Plan.Summary.Deletes != 1 {
		t.Fatalf("unexpected drift plan summary: %+v", driftPlan)
	}

	// Target status should reflect drift detected.
	tgtDriftRec := getRequest(t, env.handler, "/api/v1/automation/targets/"+target.ID, "", env.cookie)
	var tgtDrift struct {
		LastSyncStatus string `json:"last_sync_status"`
	}
	_ = json.Unmarshal(tgtDriftRec.Body.Bytes(), &tgtDrift)
	if tgtDrift.LastSyncStatus != "drift" {
		t.Fatalf("expected target last_sync_status=drift, got %q", tgtDrift.LastSyncStatus)
	}

	// Stale Plan Rejection #1: Desired inventory state changes after Plan was generated.
	mutationsBefore := tech.MutationCalls()
	patchRec := doRequest(t, env.handler, http.MethodPatch, "/api/v1/dns/records/"+grafanaID, map[string]any{
		"value": "10.0.10.25",
	}, "", env.cookie)
	if patchRec.Code != http.StatusOK {
		t.Fatalf("patch grafana record: %d %s", patchRec.Code, patchRec.Body.String())
	}

	staleDesiredApply := postJSON(t, env.handler, "/api/v1/automation/plans/"+driftPlanID+"/apply", nil, env.cookie)
	if staleDesiredApply.Code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict for stale plan (desired changed), got %d: %s", staleDesiredApply.Code, staleDesiredApply.Body.String())
	}
	if !strings.Contains(strings.ToLower(staleDesiredApply.Body.String()), "re-run plan") {
		t.Fatalf("expected actionable re-plan prompt, got: %s", staleDesiredApply.Body.String())
	}
	if tech.MutationCalls() != mutationsBefore {
		t.Fatalf("stale plan apply sent mutations to Technitium!")
	}

	// Verify plan status transitioned to stale.
	staleCheckRec := getRequest(t, env.handler, "/api/v1/automation/plans/"+driftPlanID, "", env.cookie)
	var stalePlanObj struct {
		Status      string `json:"status"`
		StaleReason string `json:"stale_reason"`
	}
	_ = json.Unmarshal(staleCheckRec.Body.Bytes(), &stalePlanObj)
	if stalePlanObj.Status != "stale" || stalePlanObj.StaleReason == "" {
		t.Fatalf("expected plan status=stale with reason, got %+v", stalePlanObj)
	}

	// Re-plan -> fresh plan2.
	plan2ID := triggerAndWaitForPlan(t, env.handler, env.cookie, target.ID)

	// Stale Plan Rejection #2: Remote Technitium state changes externally after plan2 was generated.
	tech.ExternalMutateA("homelab.local", "grafana.homelab.local", "10.0.10.88")
	staleRemoteApply := postJSON(t, env.handler, "/api/v1/automation/plans/"+plan2ID+"/apply", nil, env.cookie)
	if staleRemoteApply.Code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict for stale plan (remote changed), got %d: %s", staleRemoteApply.Code, staleRemoteApply.Body.String())
	}
	if !strings.Contains(strings.ToLower(staleRemoteApply.Body.String()), "remote") {
		t.Fatalf("expected stale remote state message, got: %s", staleRemoteApply.Body.String())
	}
	if tech.MutationCalls() != mutationsBefore {
		t.Fatalf("stale remote plan apply sent mutations to Technitium!")
	}

	// Re-plan -> plan3 -> Apply succeeds and reconciles everything cleanly while leaving router untouched!
	plan3ID := triggerAndWaitForPlan(t, env.handler, env.cookie, target.ID)
	triggerAndWaitForApply(t, env.handler, env.cookie, plan3ID)

	recs := tech.Records("homelab.local")
	findRec := func(name, recType string) *fakeTechRecord {
		for i := range recs {
			if strings.EqualFold(recs[i].Name, name) && strings.EqualFold(recs[i].Type, recType) {
				return &recs[i]
			}
		}
		return nil
	}
	if r := findRec("grafana.homelab.local", "A"); r == nil || r.RData["ipAddress"] != "10.0.10.25" {
		t.Fatalf("expected reconciled grafana A=10.0.10.25, got %+v", r)
	}
	if r := findRec("wiki.homelab.local", "CNAME"); r == nil || r.RData["cname"] != "grafana.homelab.local" {
		t.Fatalf("expected recreated wiki CNAME, got %+v", r)
	}
	if r := findRec("obsolete.homelab.local", "A"); r != nil {
		t.Fatalf("expected deleted managed obsolete record to be removed, still present: %+v", r)
	}
	if r := findRec("router.homelab.local", "A"); r == nil || r.RData["ipAddress"] != "10.0.10.1" {
		t.Fatalf("expected unmanaged router record untouched, got %+v", r)
	}

	// Externally disabling a managed record is detected as drift and re-enabled on Apply!
	tech.ExternalDisable("homelab.local", "grafana.homelab.local", "A")
	reEnablePlanID := triggerAndWaitForPlan(t, env.handler, env.cookie, target.ID)
	reEnableRec := getRequest(t, env.handler, "/api/v1/automation/plans/"+reEnablePlanID, "", env.cookie)
	var reEnablePlan struct {
		Plan struct {
			HasDrift bool `json:"has_drift"`
			Summary  struct {
				Updates int `json:"updates"`
				Drifts  int `json:"drifts"`
			} `json:"summary"`
		} `json:"plan"`
	}
	_ = json.Unmarshal(reEnableRec.Body.Bytes(), &reEnablePlan)
	if !reEnablePlan.Plan.HasDrift || reEnablePlan.Plan.Summary.Updates != 1 || reEnablePlan.Plan.Summary.Drifts != 1 {
		t.Fatalf("expected disabled record to be detected as 1 update / 1 drift, got %+v", reEnablePlan)
	}
	triggerAndWaitForApply(t, env.handler, env.cookie, reEnablePlanID)
	for _, rec := range tech.Records("homelab.local") {
		if strings.EqualFold(rec.Name, "grafana.homelab.local") && rec.Disabled {
			t.Fatalf("expected grafana record to be re-enabled after apply")
		}
	}
}

func TestTechnitiumPerTargetAutoSync(t *testing.T) {
	t.Parallel()

	env := newPlanApplyTestEnv(t)
	tech := newFakeTechnitiumServer(t, "autosync-token")
	tech.AddZone("homelab.local",
		fakeTechRecord{
			Name:  "router.homelab.local",
			Type:  "A",
			TTL:   300,
			RData: map[string]any{"ipAddress": "10.0.10.1"},
		},
	)

	// Create Technitium target with auto_sync=true.
	tgtRec := postJSON(t, env.handler, "/api/v1/automation/targets", map[string]any{
		"name":          "technitium-autosync",
		"provider_type": "technitium_dns",
		"config":        map[string]any{"base_url": tech.URL()},
		"secrets":       map[string]string{"api_token": "autosync-token"},
		"auto_sync":     true,
		"enabled":       true,
	}, env.cookie)
	if tgtRec.Code != http.StatusCreated {
		t.Fatalf("create target: %d %s", tgtRec.Code, tgtRec.Body.String())
	}
	var target struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(tgtRec.Body.Bytes(), &target)

	zoneRec := postJSON(t, env.handler, "/api/v1/dns/zones", map[string]any{
		"name":        "homelab.local",
		"default_ttl": 300,
		"target_id":   target.ID,
	}, env.cookie)
	var zone struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(zoneRec.Body.Bytes(), &zone)

	waitForRemoteRecord := func(fqdn, recType, wantValue string, shouldExist bool) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			recs := tech.Records("homelab.local")
			matchedAny := false
			matchedVal := false
			for i := range recs {
				if strings.EqualFold(recs[i].Name, fqdn) && strings.EqualFold(recs[i].Type, recType) {
					matchedAny = true
					if fmt.Sprint(recs[i].RData["ipAddress"]) == wantValue {
						matchedVal = true
					}
				}
			}
			if !shouldExist && !matchedAny {
				return
			}
			if shouldExist && matchedVal {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s %s (exist=%v value=%q); remote=%+v", fqdn, recType, shouldExist, wantValue, tech.Records("homelab.local"))
	}

	// 1. Creating a managed DNS record triggers asynchronous Auto-Sync automatically!
	createRec := postJSON(t, env.handler, "/api/v1/dns/records", map[string]any{
		"zone_id":     zone.ID,
		"record_type": "A",
		"name":        "jellyfin",
		"value":       "10.0.10.30",
		"managed":     true,
	}, env.cookie)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create jellyfin record: %d %s", createRec.Code, createRec.Body.String())
	}
	var jellyfin struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(createRec.Body.Bytes(), &jellyfin)

	waitForRemoteRecord("jellyfin.homelab.local", "A", "10.0.10.30", true)

	// Verify audit trail recorded an auto_sync job run.
	jobsRec := getRequest(t, env.handler, "/api/v1/jobs?trigger_source=auto_sync&target_id="+target.ID, "", env.cookie)
	var jobsList struct {
		Total int `json:"total"`
	}
	_ = json.Unmarshal(jobsRec.Body.Bytes(), &jobsList)
	if jobsList.Total < 1 {
		t.Fatalf("expected at least 1 auto_sync job run in audit history, got %+v", jobsList)
	}

	// 2. Updating the managed DNS record triggers Auto-Sync again.
	patchRec := doRequest(t, env.handler, http.MethodPatch, "/api/v1/dns/records/"+jellyfin.ID, map[string]any{
		"value": "10.0.10.31",
	}, "", env.cookie)
	if patchRec.Code != http.StatusOK {
		t.Fatalf("update jellyfin record: %d %s", patchRec.Code, patchRec.Body.String())
	}
	waitForRemoteRecord("jellyfin.homelab.local", "A", "10.0.10.31", true)

	// 3. Creating an unmanaged record (managed=false) does NOT mutate Technitium!
	mutationsBeforeUnmanaged := tech.MutationCalls()
	unmanagedRec := postJSON(t, env.handler, "/api/v1/dns/records", map[string]any{
		"zone_id":     zone.ID,
		"record_type": "A",
		"name":        "printer",
		"value":       "10.0.10.77",
		"managed":     false,
	}, env.cookie)
	if unmanagedRec.Code != http.StatusCreated {
		t.Fatalf("create unmanaged record: %d %s", unmanagedRec.Code, unmanagedRec.Body.String())
	}
	time.Sleep(100 * time.Millisecond)
	if tech.MutationCalls() != mutationsBeforeUnmanaged {
		t.Fatalf("creating unmanaged DNS record should not mutate Technitium")
	}

	// 4. Deleting the managed DNS record triggers Auto-Sync delete while preserving unmanaged router!
	delRec := doRequest(t, env.handler, http.MethodDelete, "/api/v1/dns/records/"+jellyfin.ID, nil, "", env.cookie)
	if delRec.Code != http.StatusNoContent {
		t.Fatalf("delete jellyfin record: %d", delRec.Code)
	}
	waitForRemoteRecord("jellyfin.homelab.local", "A", "", false)
	waitForRemoteRecord("router.homelab.local", "A", "10.0.10.1", true)

	// 5. Rapid back-to-back saves coalesce cleanly so BOTH managed records converge on Technitium!
	r1 := postJSON(t, env.handler, "/api/v1/dns/records", map[string]any{
		"zone_id": zone.ID, "record_type": "A", "name": "burst1", "value": "10.0.10.41", "managed": true,
	}, env.cookie)
	r2 := postJSON(t, env.handler, "/api/v1/dns/records", map[string]any{
		"zone_id": zone.ID, "record_type": "A", "name": "burst2", "value": "10.0.10.42", "managed": true,
	}, env.cookie)
	if r1.Code != http.StatusCreated || r2.Code != http.StatusCreated {
		t.Fatalf("burst create failed: r1=%d r2=%d", r1.Code, r2.Code)
	}
	waitForRemoteRecord("burst1.homelab.local", "A", "10.0.10.41", true)
	waitForRemoteRecord("burst2.homelab.local", "A", "10.0.10.42", true)

	// 6. Creating a managed record with the SAME FQDN/type as an unmanaged remote record does NOT clobber the unmanaged record!
	r3 := postJSON(t, env.handler, "/api/v1/dns/records", map[string]any{
		"zone_id": zone.ID, "record_type": "A", "name": "router", "value": "10.0.10.2", "managed": true,
	}, env.cookie)
	if r3.Code != http.StatusCreated {
		t.Fatalf("create managed router secondary A: %d %s", r3.Code, r3.Body.String())
	}
	waitForRemoteRecord("router.homelab.local", "A", "10.0.10.2", true)
	// Verify original unmanaged 10.0.10.1 is STILL present alongside 10.0.10.2!
	var sawUnmanagedRouter, sawManagedRouter bool
	for _, rec := range tech.Records("homelab.local") {
		if strings.EqualFold(rec.Name, "router.homelab.local") && rec.Type == "A" {
			if rec.RData["ipAddress"] == "10.0.10.1" {
				sawUnmanagedRouter = true
			}
			if rec.RData["ipAddress"] == "10.0.10.2" {
				sawManagedRouter = true
			}
		}
	}
	if !sawUnmanagedRouter || !sawManagedRouter {
		t.Fatalf("expected unmanaged router 10.0.10.1 preserved alongside managed 10.0.10.2, got %+v", tech.Records("homelab.local"))
	}
}
