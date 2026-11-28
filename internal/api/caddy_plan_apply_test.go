package api_test

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"homa/internal/jobs"
)

type fakeCaddyAdminServer struct {
	mu                 sync.Mutex
	token              string
	configDoc          map[string]any
	lastLoadedCaddy    string
	lastLoadCT         string
	loadCalls          int
	rejectNextLoad     bool
	rejectNextLoadBody string
	server             *httptest.Server
}

func newFakeCaddyAdminServer(t *testing.T, token string) *fakeCaddyAdminServer {
	t.Helper()
	f := &fakeCaddyAdminServer{
		token: token,
		configDoc: map[string]any{
			"apps": map[string]any{
				"http": map[string]any{
					"servers": map[string]any{},
				},
			},
		},
	}
	f.server = httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fakeCaddyAdminServer) URL() string { return f.server.URL }

func (f *fakeCaddyAdminServer) LoadCalls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.loadCalls
}

func (f *fakeCaddyAdminServer) LastLoadedCaddyfile() (string, string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lastLoadedCaddy, f.lastLoadCT
}

func (f *fakeCaddyAdminServer) SetExternalDrift(extraHost, dial string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.configDoc = map[string]any{
		"apps": map[string]any{
			"http": map[string]any{
				"servers": map[string]any{
					"srv0": map[string]any{
						"listen": []string{":443"},
						"routes": []map[string]any{
							{
								"match": []map[string]any{{"host": []string{extraHost}}},
								"handle": []map[string]any{
									{
										"handler":   "reverse_proxy",
										"upstreams": []map[string]any{{"dial": dial}},
									},
								},
							},
						},
					},
				},
			},
		},
	}
}

func (f *fakeCaddyAdminServer) RejectNextLoad(errMsg string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rejectNextLoad = true
	f.rejectNextLoadBody = errMsg
}

func (f *fakeCaddyAdminServer) handle(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	token := f.token
	f.mu.Unlock()

	if token != "" && r.Header.Get("Authorization") != "Bearer "+token {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"unauthorized"}`))
		return
	}

	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/config/":
		f.mu.Lock()
		doc := f.configDoc
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(doc)

	case r.Method == http.MethodPost && r.URL.Path == "/load":
		bodyBytes, err := io.ReadAll(r.Body)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		f.loadCalls++
		if f.rejectNextLoad {
			f.rejectNextLoad = false
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": f.rejectNextLoadBody})
			return
		}
		f.lastLoadedCaddy = string(bodyBytes)
		f.lastLoadCT = r.Header.Get("Content-Type")
		sum := sha256.Sum256(bodyBytes)
		f.configDoc = map[string]any{
			"apps": map[string]any{
				"http": map[string]any{
					"servers": map[string]any{
						"srv0": map[string]any{
							"caddyfile_sha256": hex.EncodeToString(sum[:]),
						},
					},
				},
			},
		}
		w.WriteHeader(http.StatusOK)

	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func TestCaddyAdminAPIRenderingPlanDiffDriftAndApply(t *testing.T) {
	t.Parallel()

	env := newPlanApplyTestEnv(t)
	caddySrv := newFakeCaddyAdminServer(t, "caddy-admin-secret-123")

	// 1. Create Caddy Admin API target with custom_import_path to preserve user-owned directives.
	tgtRec := postJSON(t, env.handler, "/api/v1/automation/targets", map[string]any{
		"name":          "caddy-edge",
		"provider_type": "caddy",
		"config": map[string]any{
			"delivery_mode":      "admin_api",
			"admin_url":          caddySrv.URL(),
			"custom_import_path": "/etc/caddy/custom.caddy",
		},
		"secrets": map[string]string{
			"admin_api_token": "caddy-admin-secret-123",
		},
	}, env.cookie)
	if tgtRec.Code != http.StatusCreated {
		t.Fatalf("create caddy target: %d %s", tgtRec.Code, tgtRec.Body.String())
	}
	var target struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(tgtRec.Body.Bytes(), &target)

	// 2. Create Node + Subnet + IP + Service for dynamically resolved proxy route upstream.
	nodeRec := postJSON(t, env.handler, "/api/v1/nodes", map[string]any{
		"name":      "app-vm-01",
		"node_type": "vm",
	}, env.cookie)
	if nodeRec.Code != http.StatusCreated {
		t.Fatalf("create node: %d %s", nodeRec.Code, nodeRec.Body.String())
	}
	var node struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(nodeRec.Body.Bytes(), &node)

	subRec := postJSON(t, env.handler, "/api/v1/subnets", map[string]any{
		"name": "Services LAN",
		"cidr": "10.0.20.0/24",
	}, env.cookie)
	var subnet struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(subRec.Body.Bytes(), &subnet)

	ipRec := postJSON(t, env.handler, "/api/v1/ip-allocations", map[string]any{
		"subnet_id": subnet.ID,
		"address":   "10.0.20.15",
		"node_id":   node.ID,
		"status":    "active",
	}, env.cookie)
	var ipAlloc struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(ipRec.Body.Bytes(), &ipAlloc)

	svcRec := postJSON(t, env.handler, "/api/v1/services", map[string]any{
		"name":             "Grafana",
		"node_id":          node.ID,
		"ip_allocation_id": ipAlloc.ID,
		"port":             3000,
		"protocol":         "http",
	}, env.cookie)
	if svcRec.Code != http.StatusCreated {
		t.Fatalf("create service: %d %s", svcRec.Code, svcRec.Body.String())
	}
	var svc struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(svcRec.Body.Bytes(), &svc)

	// 3. Create Reverse Proxy Routes covering all TLS modes, linked service, explicit URL, custom directives, and disabled route.
	routesToCreate := []map[string]any{
		{
			"hostname":          "grafana.homelab.local",
			"service_id":        svc.ID,
			"target_id":         target.ID,
			"tls_mode":          "internal",
			"custom_directives": "encode zstd gzip\nheader {\n\tX-Frame-Options \"SAMEORIGIN\"\n}",
			"enabled":           true,
		},
		{
			"hostname":     "status.homelab.local",
			"upstream_url": "http://10.0.20.30:8080",
			"target_id":    target.ID,
			"tls_mode":     "off",
			"enabled":      true,
		},
		{
			"hostname":          "auth.homelab.local",
			"upstream_url":      "https://10.0.20.40:9443",
			"target_id":         target.ID,
			"tls_mode":          "custom",
			"custom_directives": "tls /etc/certs/auth.crt /etc/certs/auth.key",
			"enabled":           true,
		},
		{
			"hostname":     "disabled.homelab.local",
			"upstream_url": "http://10.0.20.99:8000",
			"target_id":    target.ID,
			"tls_mode":     "auto",
			"enabled":      false,
		},
	}
	for _, body := range routesToCreate {
		rec := postJSON(t, env.handler, "/api/v1/proxy-routes", body, env.cookie)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create proxy route %+v: %d %s", body, rec.Code, rec.Body.String())
		}
	}

	// 4. Run Plan -> no mutation on Caddy Admin API, clean deterministic Caddyfile + unified diff.
	planID := triggerAndWaitForPlan(t, env.handler, env.cookie, target.ID)
	if caddySrv.LoadCalls() != 0 {
		t.Fatalf("Plan must not call /load, got %d calls", caddySrv.LoadCalls())
	}

	planRec := getRequest(t, env.handler, "/api/v1/automation/plans/"+planID, "", env.cookie)
	if planRec.Code != http.StatusOK {
		t.Fatalf("GET plan: %d %s", planRec.Code, planRec.Body.String())
	}
	var planDetail struct {
		Status string `json:"status"`
		Plan   struct {
			HasChanges       bool   `json:"has_changes"`
			HasDrift         bool   `json:"has_drift"`
			UnifiedDiff      string `json:"unified_diff"`
			RenderedDocument string `json:"rendered_document"`
			DriftWarning     string `json:"drift_warning"`
			Summary          struct {
				Creates int `json:"creates"`
				Updates int `json:"updates"`
				Deletes int `json:"deletes"`
				NoOps   int `json:"no_ops"`
				Drifts  int `json:"drifts"`
			} `json:"summary"`
		} `json:"plan"`
	}
	if err := json.Unmarshal(planRec.Body.Bytes(), &planDetail); err != nil {
		t.Fatalf("decode plan: %v", err)
	}
	if planDetail.Status != "pending" || !planDetail.Plan.HasChanges {
		t.Fatalf("expected pending plan with changes, got %+v", planDetail)
	}
	if planDetail.Plan.Summary.Creates != 3 || planDetail.Plan.Summary.Updates != 0 || planDetail.Plan.Summary.Deletes != 0 {
		t.Fatalf("expected 3 enabled route creates (disabled excluded), got %+v", planDetail.Plan.Summary)
	}

	rendered := planDetail.Plan.RenderedDocument
	// Verify deterministic ordering: auth -> grafana -> status; disabled route omitted; custom import preserved.
	if !strings.HasPrefix(rendered, "import /etc/caddy/custom.caddy\n") {
		t.Fatalf("expected custom_import_path directive at top of rendered Caddyfile:\n%s", rendered)
	}
	authIdx := strings.Index(rendered, "auth.homelab.local {")
	grafanaIdx := strings.Index(rendered, "grafana.homelab.local {")
	statusIdx := strings.Index(rendered, "http://status.homelab.local {")
	if authIdx < 0 || grafanaIdx < 0 || statusIdx < 0 || authIdx >= grafanaIdx || grafanaIdx >= statusIdx {
		t.Fatalf("expected deterministic alphabetical route order (auth < grafana < http://status), got:\n%s", rendered)
	}
	if strings.Contains(rendered, "disabled.homelab.local") {
		t.Fatalf("disabled route should not be rendered in Caddyfile:\n%s", rendered)
	}
	if !strings.Contains(rendered, "\ttls internal\n") {
		t.Fatalf("expected tls internal for grafana route:\n%s", rendered)
	}
	if !strings.Contains(rendered, "\treverse_proxy http://10.0.20.15:3000\n") {
		t.Fatalf("expected dynamically resolved linked Service upstream http://10.0.20.15:3000:\n%s", rendered)
	}
	if !strings.Contains(rendered, "\tencode zstd gzip\n") || !strings.Contains(rendered, "\t\tX-Frame-Options \"SAMEORIGIN\"\n") {
		t.Fatalf("expected custom_directives indentation preserved:\n%s", rendered)
	}
	if !strings.Contains(planDetail.Plan.UnifiedDiff, "+grafana.homelab.local {") {
		t.Fatalf("expected line-by-line unified diff to contain +grafana.homelab.local, got:\n%s", planDetail.Plan.UnifiedDiff)
	}

	// 5. Apply Plan -> pushes text/caddyfile via POST /load with Bearer auth.
	triggerAndWaitForApply(t, env.handler, env.cookie, planID)
	if caddySrv.LoadCalls() != 1 {
		t.Fatalf("expected 1 /load call on Apply, got %d", caddySrv.LoadCalls())
	}
	pushedBody, pushedCT := caddySrv.LastLoadedCaddyfile()
	if pushedCT != "text/caddyfile" {
		t.Fatalf("expected Content-Type text/caddyfile, got %q", pushedCT)
	}
	if pushedBody != rendered {
		t.Fatalf("pushed Caddyfile did not match reviewed plan rendered document.\nGot:\n%s\nWant:\n%s", pushedBody, rendered)
	}

	// 6. Re-running Plan immediately reports no_changes and empty diff.
	cleanPlanID := triggerAndWaitForPlan(t, env.handler, env.cookie, target.ID)
	cleanRec := getRequest(t, env.handler, "/api/v1/automation/plans/"+cleanPlanID, "", env.cookie)
	cleanDetail := planDetail
	cleanDetail.Plan.UnifiedDiff = ""
	cleanDetail.Plan.DriftWarning = ""
	cleanDetail.Status = ""
	if err := json.Unmarshal(cleanRec.Body.Bytes(), &cleanDetail); err != nil {
		t.Fatalf("decode clean plan: %v", err)
	}
	if cleanDetail.Status != "no_changes" || cleanDetail.Plan.HasChanges || cleanDetail.Plan.HasDrift || cleanDetail.Plan.UnifiedDiff != "" {
		t.Fatalf("expected clean no_changes plan after Apply, got %+v", cleanDetail)
	}

	// 7. External drift on Caddy Admin API -> Plan detects drift and warns operator.
	caddySrv.SetExternalDrift("rogue.homelab.local", "10.0.20.250:80")
	driftPlanID := triggerAndWaitForPlan(t, env.handler, env.cookie, target.ID)
	driftRec := getRequest(t, env.handler, "/api/v1/automation/plans/"+driftPlanID, "", env.cookie)
	driftDetail := cleanDetail
	driftDetail.Plan.UnifiedDiff = ""
	driftDetail.Plan.DriftWarning = ""
	driftDetail.Status = ""
	if err := json.Unmarshal(driftRec.Body.Bytes(), &driftDetail); err != nil {
		t.Fatalf("decode drift plan: %v", err)
	}
	if driftDetail.Status != "pending" || !driftDetail.Plan.HasChanges || !driftDetail.Plan.HasDrift {
		t.Fatalf("expected pending plan with has_drift=true after external Caddy Admin API change, got %+v", driftDetail)
	}
	if driftDetail.Plan.DriftWarning == "" {
		t.Fatalf("expected non-empty drift_warning on external drift")
	}
	if driftDetail.Plan.UnifiedDiff == "" {
		t.Fatalf("expected non-empty unified_diff on external drift")
	}

	// 8. If Caddy Admin API changes again before Apply, stale plan is rejected with 409 Conflict.
	caddySrv.SetExternalDrift("another.homelab.local", "10.0.20.251:80")
	staleApplyRec := postJSON(t, env.handler, "/api/v1/automation/plans/"+driftPlanID+"/apply", nil, env.cookie)
	if staleApplyRec.Code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict for stale Caddy plan, got %d: %s", staleApplyRec.Code, staleApplyRec.Body.String())
	}

	// 9. Re-plan and test Caddy Admin API /load rejection -> Apply job fails cleanly without marking applied.
	replanID := triggerAndWaitForPlan(t, env.handler, env.cookie, target.ID)
	caddySrv.RejectNextLoad("adapting caddyfile: unrecognized directive")
	failApplyRec := postJSON(t, env.handler, "/api/v1/automation/plans/"+replanID+"/apply", nil, env.cookie)
	if failApplyRec.Code != http.StatusAccepted {
		t.Fatalf("expected 202 for apply job, got %d: %s", failApplyRec.Code, failApplyRec.Body.String())
	}
	var failJob struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(failApplyRec.Body.Bytes(), &failJob)
	waitForJobStatus(t, env.handler, env.cookie, failJob.ID, jobs.StatusFailed)
}

func TestCaddyLocalFileAtomicWriteReloadRollbackDriftAndUserDirectives(t *testing.T) {
	t.Parallel()

	env := newPlanApplyTestEnv(t)
	tmpDir := t.TempDir()
	snippetPath := filepath.Join(tmpDir, "homa.caddy")
	reloadMarkerPath := filepath.Join(tmpDir, "reload-ran.txt")

	var reloadEndpointCalls atomic.Int32
	reloadSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		reloadEndpointCalls.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(reloadSrv.Close)

	// Pre-populate file with user-owned directives outside Homa's managed markers to verify preservation.
	userHeader := "{\n\temail ops@homelab.local\n}\n\nimport /etc/caddy/custom/*.caddy\n\n"
	userFooter := "\n# User-owned custom site block\nstatic.homelab.local {\n\trespond \"ok\" 200\n}\n"
	initialFile := userHeader +
		"# Managed by Homa (target: caddy-local)\n" +
		"# Do not edit manually; changes will be overwritten by Homa Plan & Apply.\n" +
		"# BEGIN HOMA MANAGED ROUTES\n" +
		"# No enabled reverse proxy routes assigned to this target.\n" +
		"# END HOMA MANAGED ROUTES\n" +
		userFooter
	if err := os.WriteFile(snippetPath, []byte(initialFile), 0o600); err != nil {
		t.Fatalf("seed snippet file: %v", err)
	}

	// 1. Create Local File Caddy target with both reload_command and reload_url.
	tgtRec := postJSON(t, env.handler, "/api/v1/automation/targets", map[string]any{
		"name":          "caddy-local",
		"provider_type": "caddy",
		"config": map[string]any{
			"delivery_mode":  "local_file",
			"file_path":      snippetPath,
			"reload_command": "echo reloaded > " + reloadMarkerPath,
			"reload_url":     reloadSrv.URL + "/reload",
		},
	}, env.cookie)
	if tgtRec.Code != http.StatusCreated {
		t.Fatalf("create local_file target: %d %s", tgtRec.Code, tgtRec.Body.String())
	}
	var target struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(tgtRec.Body.Bytes(), &target)

	// 2. Create a route assigned to caddy-local.
	routeRec := postJSON(t, env.handler, "/api/v1/proxy-routes", map[string]any{
		"hostname":     "jellyfin.homelab.local",
		"upstream_url": "http://10.0.30.10:8096",
		"target_id":    target.ID,
		"tls_mode":     "auto",
		"enabled":      true,
	}, env.cookie)
	if routeRec.Code != http.StatusCreated {
		t.Fatalf("create route: %d %s", routeRec.Code, routeRec.Body.String())
	}
	var route struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(routeRec.Body.Bytes(), &route)

	// 3. Plan -> shows unified diff adding jellyfin, does NOT touch file on disk.
	planID := triggerAndWaitForPlan(t, env.handler, env.cookie, target.ID)
	diskBeforeApply, _ := os.ReadFile(snippetPath)
	if string(diskBeforeApply) != initialFile {
		t.Fatalf("Plan mutated local file on disk")
	}

	// 4. Apply -> atomically writes managed block, preserves userHeader & userFooter verbatim, runs reload_command & reload_url.
	triggerAndWaitForApply(t, env.handler, env.cookie, planID)
	diskAfterApply, err := os.ReadFile(snippetPath)
	if err != nil {
		t.Fatalf("read snippet after apply: %v", err)
	}
	contentAfter := string(diskAfterApply)
	if !strings.HasPrefix(contentAfter, userHeader) {
		t.Fatalf("user-owned header outside Homa markers was clobbered:\n%s", contentAfter)
	}
	if !strings.HasSuffix(contentAfter, userFooter) {
		t.Fatalf("user-owned footer outside Homa markers was clobbered:\n%s", contentAfter)
	}
	if !strings.Contains(contentAfter, "jellyfin.homelab.local {\n\treverse_proxy http://10.0.30.10:8096\n}") {
		t.Fatalf("expected jellyfin route block inside managed section:\n%s", contentAfter)
	}
	if _, statErr := os.Stat(reloadMarkerPath); statErr != nil {
		t.Fatalf("expected reload_command to execute and create %s: %v", reloadMarkerPath, statErr)
	}
	if reloadEndpointCalls.Load() != 1 {
		t.Fatalf("expected 1 POST to reload_url, got %d", reloadEndpointCalls.Load())
	}
	// Verify no leftover temp files in tmpDir.
	entries, _ := os.ReadDir(tmpDir)
	for _, e := range entries {
		if strings.Contains(e.Name(), ".tmp") {
			t.Fatalf("found leftover temp file after atomic write: %s", e.Name())
		}
	}

	// 5. Simulate external drift on disk -> Plan flags has_drift=true with line-by-line diff.
	driftedContent := strings.Replace(contentAfter, "http://10.0.30.10:8096", "http://10.0.30.99:8096", 1)
	if err := os.WriteFile(snippetPath, []byte(driftedContent), 0o600); err != nil {
		t.Fatalf("write drifted file: %v", err)
	}
	driftPlanID := triggerAndWaitForPlan(t, env.handler, env.cookie, target.ID)
	driftRec := getRequest(t, env.handler, "/api/v1/automation/plans/"+driftPlanID, "", env.cookie)
	var driftDetail struct {
		Status string `json:"status"`
		Plan   struct {
			HasChanges   bool   `json:"has_changes"`
			HasDrift     bool   `json:"has_drift"`
			DriftWarning string `json:"drift_warning"`
			UnifiedDiff  string `json:"unified_diff"`
		} `json:"plan"`
	}
	_ = json.Unmarshal(driftRec.Body.Bytes(), &driftDetail)
	if !driftDetail.Plan.HasDrift || driftDetail.Plan.DriftWarning == "" {
		t.Fatalf("expected external drift detection on modified local file, got %+v", driftDetail)
	}
	if !strings.Contains(driftDetail.Plan.UnifiedDiff, "-\treverse_proxy http://10.0.30.99:8096") ||
		!strings.Contains(driftDetail.Plan.UnifiedDiff, "+\treverse_proxy http://10.0.30.10:8096") {
		t.Fatalf("expected unified diff showing drifted upstream line, got:\n%s", driftDetail.Plan.UnifiedDiff)
	}

	// 6. Configure a failing reload_command and update route -> Apply fails and ROLLS BACK snippetPath to exact pre-apply content!
	patchTargetRec := doRequest(t, env.handler, http.MethodPatch, "/api/v1/automation/targets/"+target.ID, map[string]any{
		"config": map[string]any{
			"delivery_mode":  "local_file",
			"file_path":      snippetPath,
			"reload_command": "echo 'invalid caddyfile syntax' >&2 && exit 1",
		},
	}, "", env.cookie)
	if patchTargetRec.Code != http.StatusOK {
		t.Fatalf("patch target reload_command: %d %s", patchTargetRec.Code, patchTargetRec.Body.String())
	}

	rollbackPlanID := triggerAndWaitForPlan(t, env.handler, env.cookie, target.ID)
	failApplyRec := postJSON(t, env.handler, "/api/v1/automation/plans/"+rollbackPlanID+"/apply", nil, env.cookie)
	var failJob struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(failApplyRec.Body.Bytes(), &failJob)
	waitForJobStatus(t, env.handler, env.cookie, failJob.ID, jobs.StatusFailed)

	afterRollback, _ := os.ReadFile(snippetPath)
	if string(afterRollback) != driftedContent {
		t.Fatalf("expected local_file rollback to restore exact pre-apply file content.\nGot:\n%s\nWant:\n%s", string(afterRollback), driftedContent)
	}

	// 7. Enable Auto-Sync with working reload -> updating route automatically reconciles local file!
	autoPatchRec := doRequest(t, env.handler, http.MethodPatch, "/api/v1/automation/targets/"+target.ID, map[string]any{
		"auto_sync": true,
		"config": map[string]any{
			"delivery_mode": "local_file",
			"file_path":     snippetPath,
		},
	}, "", env.cookie)
	if autoPatchRec.Code != http.StatusOK {
		t.Fatalf("enable auto_sync: %d %s", autoPatchRec.Code, autoPatchRec.Body.String())
	}
	updRouteRec := doRequest(t, env.handler, http.MethodPatch, "/api/v1/proxy-routes/"+route.ID, map[string]any{
		"upstream_url": "http://10.0.30.12:8096",
	}, "", env.cookie)
	if updRouteRec.Code != http.StatusOK {
		t.Fatalf("update route for auto-sync: %d %s", updRouteRec.Code, updRouteRec.Body.String())
	}

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		b, _ := os.ReadFile(snippetPath)
		if strings.Contains(string(b), "http://10.0.30.12:8096") {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	finalBytes, _ := os.ReadFile(snippetPath)
	t.Fatalf("expected Auto-Sync to reconcile updated upstream http://10.0.30.12:8096, file content:\n%s", string(finalBytes))
}

type fakeCaddySSHServer struct {
	mu               sync.Mutex
	rootDir          string
	host             string
	port             int
	clientKeyPEM     string
	passphrase       string
	serverHostKey    string
	commands         []string
	failNextValidate bool
	validateErrText  string
	sftpWrites       int
}

func startFakeCaddySSHServer(t *testing.T, expectedUser string) *fakeCaddySSHServer {
	t.Helper()

	rootDir := t.TempDir()
	passphrase := "ssh-caddy-passphrase-123"

	clientPub, clientPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate client key: %v", err)
	}
	sshClientPub, err := ssh.NewPublicKey(clientPub)
	if err != nil {
		t.Fatalf("ssh client pub: %v", err)
	}
	pemBlock, err := ssh.MarshalPrivateKeyWithPassphrase(clientPriv, "caddy-client", []byte(passphrase))
	if err != nil {
		t.Fatalf("marshal client key: %v", err)
	}

	_, hostPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate host key: %v", err)
	}
	hostSigner, err := ssh.NewSignerFromKey(hostPriv)
	if err != nil {
		t.Fatalf("host signer: %v", err)
	}

	srv := &fakeCaddySSHServer{
		rootDir:       rootDir,
		clientKeyPEM:  string(pem.EncodeToMemory(pemBlock)),
		passphrase:    passphrase,
		serverHostKey: strings.TrimSpace(string(ssh.MarshalAuthorizedKey(hostSigner.PublicKey()))),
	}

	cfg := &ssh.ServerConfig{
		PublicKeyCallback: func(conn ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if conn.User() == expectedUser && string(key.Marshal()) == string(sshClientPub.Marshal()) {
				return &ssh.Permissions{}, nil
			}
			return nil, ssh.ErrNoAuth
		},
	}
	cfg.AddHostKey(hostSigner)

	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen ssh: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })

	host, portStr, _ := net.SplitHostPort(ln.Addr().String())
	port, _ := strconv.Atoi(portStr)
	srv.host = host
	srv.port = port

	go func() {
		for {
			conn, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}
			go srv.handleConn(conn, cfg)
		}
	}()

	return srv
}

func (s *fakeCaddySSHServer) mapRemotePath(remotePath string) string {
	clean := filepath.Clean("/" + remotePath)
	return filepath.Join(s.rootDir, filepath.FromSlash(strings.TrimPrefix(clean, "/")))
}

func (s *fakeCaddySSHServer) ReadRemoteFile(remotePath string) (string, error) {
	b, err := os.ReadFile(s.mapRemotePath(remotePath))
	return string(b), err
}

func (s *fakeCaddySSHServer) WriteRemoteFile(t *testing.T, remotePath, content string) {
	t.Helper()
	local := s.mapRemotePath(remotePath)
	if err := os.MkdirAll(filepath.Dir(local), 0o750); err != nil {
		t.Fatalf("mkdir remote path: %v", err)
	}
	if err := os.WriteFile(local, []byte(content), 0o600); err != nil {
		t.Fatalf("write remote path: %v", err)
	}
}

func (s *fakeCaddySSHServer) Commands() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, len(s.commands))
	copy(out, s.commands)
	return out
}

func (s *fakeCaddySSHServer) ResetCommands() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.commands = nil
}

func (s *fakeCaddySSHServer) SetFailNextValidate(errText string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failNextValidate = true
	s.validateErrText = errText
}

func (s *fakeCaddySSHServer) handleConn(c net.Conn, cfg *ssh.ServerConfig) {
	defer func() { _ = c.Close() }()
	srvConn, chans, reqs, err := ssh.NewServerConn(c, cfg)
	if err != nil {
		return
	}
	defer func() { _ = srvConn.Close() }()
	go ssh.DiscardRequests(reqs)

	for newCh := range chans {
		if newCh.ChannelType() != "session" {
			_ = newCh.Reject(ssh.UnknownChannelType, "unsupported channel")
			continue
		}
		ch, requests, acceptErr := newCh.Accept()
		if acceptErr != nil {
			continue
		}
		go s.handleSession(ch, requests)
	}
}

func (s *fakeCaddySSHServer) handleSession(ch ssh.Channel, requests <-chan *ssh.Request) {
	defer func() { _ = ch.Close() }()

	for req := range requests {
		switch req.Type {
		case "subsystem":
			var sub struct{ Name string }
			if err := ssh.Unmarshal(req.Payload, &sub); err == nil && sub.Name == "sftp" {
				_ = req.Reply(true, nil)
				s.serveSFTP(ch)
				return
			}
			_ = req.Reply(false, nil)

		case "exec":
			var execReq struct{ Command string }
			if err := ssh.Unmarshal(req.Payload, &execReq); err != nil {
				_ = req.Reply(false, nil)
				continue
			}
			_ = req.Reply(true, nil)

			cmd := strings.TrimSpace(execReq.Command)
			s.mu.Lock()
			s.commands = append(s.commands, cmd)
			shouldFailValidate := s.failNextValidate && strings.Contains(cmd, "caddy validate")
			errText := s.validateErrText
			if shouldFailValidate {
				s.failNextValidate = false
			}
			s.mu.Unlock()

			exitCode := uint32(0)
			if shouldFailValidate {
				exitCode = 1
				_, _ = ch.Stderr().Write([]byte(errText + "\n"))
			} else {
				_, _ = ch.Write([]byte("ok\n"))
			}
			_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{Status: exitCode}))
			return

		default:
			_ = req.Reply(false, nil)
		}
	}
}

func (s *fakeCaddySSHServer) serveSFTP(rw io.ReadWriter) {
	const (
		fxpInit     = 1
		fxpVersion  = 2
		fxpOpen     = 3
		fxpClose    = 4
		fxpRead     = 5
		fxpWrite    = 6
		fxpRemove   = 13
		fxpRename   = 18
		fxpStatus   = 101
		fxpHandle   = 102
		fxpData     = 103
		fxpExtended = 200

		fxOK      = 0
		fxEOF     = 1
		fxNoSuch  = 2
		fxFailure = 4
		fxfWrite  = 0x02
		fxfCreat  = 0x08
		fxfTrunc  = 0x10
	)

	handles := make(map[string]*os.File)
	nextHandle := 1
	defer func() {
		for _, f := range handles {
			_ = f.Close()
		}
	}()

	writePacket := func(pktType byte, payload []byte) error {
		header := make([]byte, 5)
		binary.BigEndian.PutUint32(header[0:4], uint32(1+len(payload)))
		header[4] = pktType
		if _, err := rw.Write(header); err != nil {
			return err
		}
		_, err := rw.Write(payload)
		return err
	}

	appendString := func(buf []byte, str string) []byte {
		b := make([]byte, 4)
		binary.BigEndian.PutUint32(b, uint32(len(str)))
		buf = append(buf, b...)
		return append(buf, str...)
	}

	readString := func(b []byte) (string, []byte, bool) {
		if len(b) < 4 {
			return "", nil, false
		}
		n := binary.BigEndian.Uint32(b[:4])
		if uint32(len(b)-4) < n {
			return "", nil, false
		}
		return string(b[4 : 4+n]), b[4+n:], true
	}

	sendStatus := func(reqID, code uint32, msg string) {
		var buf []byte
		idBuf := make([]byte, 8)
		binary.BigEndian.PutUint32(idBuf[0:4], reqID)
		binary.BigEndian.PutUint32(idBuf[4:8], code)
		buf = append(buf, idBuf...)
		buf = appendString(buf, msg)
		buf = appendString(buf, "")
		_ = writePacket(fxpStatus, buf)
	}

	for {
		lenBuf := make([]byte, 4)
		if _, err := io.ReadFull(rw, lenBuf); err != nil {
			return
		}
		pktLen := binary.BigEndian.Uint32(lenBuf)
		if pktLen == 0 || pktLen > 4<<20 {
			return
		}
		body := make([]byte, pktLen)
		if _, err := io.ReadFull(rw, body); err != nil {
			return
		}
		pktType := body[0]
		payload := body[1:]

		if pktType == fxpInit {
			var resp []byte
			vBuf := make([]byte, 4)
			binary.BigEndian.PutUint32(vBuf, 3)
			resp = append(resp, vBuf...)
			resp = appendString(resp, "posix-rename@openssh.com")
			resp = appendString(resp, "1")
			_ = writePacket(fxpVersion, resp)
			continue
		}

		if len(payload) < 4 {
			return
		}
		reqID := binary.BigEndian.Uint32(payload[:4])
		rest := payload[4:]

		switch pktType {
		case fxpOpen:
			filename, rem, ok := readString(rest)
			if !ok || len(rem) < 4 {
				sendStatus(reqID, fxFailure, "bad open")
				continue
			}
			pflags := binary.BigEndian.Uint32(rem[:4])
			localPath := s.mapRemotePath(filename)
			flags := os.O_RDONLY
			if pflags&fxfWrite != 0 {
				flags = os.O_RDWR
				if pflags&fxfCreat != 0 {
					flags |= os.O_CREATE
				}
				if pflags&fxfTrunc != 0 {
					flags |= os.O_TRUNC
				}
				_ = os.MkdirAll(filepath.Dir(localPath), 0o750)
			}
			f, err := os.OpenFile(localPath, flags, 0o600)
			if err != nil {
				if os.IsNotExist(err) {
					sendStatus(reqID, fxNoSuch, err.Error())
				} else {
					sendStatus(reqID, fxFailure, err.Error())
				}
				continue
			}
			hid := strconv.Itoa(nextHandle)
			nextHandle++
			handles[hid] = f
			var resp []byte
			idBuf := make([]byte, 4)
			binary.BigEndian.PutUint32(idBuf, reqID)
			resp = append(resp, idBuf...)
			resp = appendString(resp, hid)
			_ = writePacket(fxpHandle, resp)

		case fxpRead:
			hid, rem, ok := readString(rest)
			if !ok || len(rem) < 12 {
				sendStatus(reqID, fxFailure, "bad read")
				continue
			}
			offset := binary.BigEndian.Uint64(rem[0:8])
			readLen := binary.BigEndian.Uint32(rem[8:12])
			f, exists := handles[hid]
			if !exists {
				sendStatus(reqID, fxFailure, "invalid handle")
				continue
			}
			buf := make([]byte, min(readLen, 65536))
			n, err := f.ReadAt(buf, int64(offset))
			if n > 0 {
				var resp []byte
				idBuf := make([]byte, 4)
				binary.BigEndian.PutUint32(idBuf, reqID)
				resp = append(resp, idBuf...)
				resp = appendString(resp, string(buf[:n]))
				_ = writePacket(fxpData, resp)
				continue
			}
			if err == io.EOF {
				sendStatus(reqID, fxEOF, "eof")
			} else {
				sendStatus(reqID, fxFailure, err.Error())
			}

		case fxpWrite:
			hid, rem, ok := readString(rest)
			if !ok || len(rem) < 8 {
				sendStatus(reqID, fxFailure, "bad write")
				continue
			}
			offset := binary.BigEndian.Uint64(rem[0:8])
			data, _, ok := readString(rem[8:])
			if !ok {
				sendStatus(reqID, fxFailure, "bad write data")
				continue
			}
			f, exists := handles[hid]
			if !exists {
				sendStatus(reqID, fxFailure, "invalid handle")
				continue
			}
			if _, err := f.WriteAt([]byte(data), int64(offset)); err != nil {
				sendStatus(reqID, fxFailure, err.Error())
				continue
			}
			s.mu.Lock()
			s.sftpWrites++
			s.mu.Unlock()
			sendStatus(reqID, fxOK, "ok")

		case fxpClose:
			hid, _, ok := readString(rest)
			if !ok {
				sendStatus(reqID, fxFailure, "bad close")
				continue
			}
			if f, exists := handles[hid]; exists {
				_ = f.Close()
				delete(handles, hid)
			}
			sendStatus(reqID, fxOK, "ok")

		case fxpRemove:
			filename, _, ok := readString(rest)
			if !ok {
				sendStatus(reqID, fxFailure, "bad remove")
				continue
			}
			if err := os.Remove(s.mapRemotePath(filename)); err != nil {
				if os.IsNotExist(err) {
					sendStatus(reqID, fxNoSuch, err.Error())
				} else {
					sendStatus(reqID, fxFailure, err.Error())
				}
				continue
			}
			sendStatus(reqID, fxOK, "ok")

		case fxpRename:
			oldPath, rem, ok1 := readString(rest)
			newPath, _, ok2 := readString(rem)
			if !ok1 || !ok2 {
				sendStatus(reqID, fxFailure, "bad rename")
				continue
			}
			if err := os.Rename(s.mapRemotePath(oldPath), s.mapRemotePath(newPath)); err != nil {
				sendStatus(reqID, fxFailure, err.Error())
				continue
			}
			sendStatus(reqID, fxOK, "ok")

		case fxpExtended:
			extName, rem, ok := readString(rest)
			if !ok || extName != "posix-rename@openssh.com" {
				sendStatus(reqID, fxFailure, "unsupported extension")
				continue
			}
			oldPath, rem2, ok1 := readString(rem)
			newPath, _, ok2 := readString(rem2)
			if !ok1 || !ok2 {
				sendStatus(reqID, fxFailure, "bad posix-rename")
				continue
			}
			if err := os.Rename(s.mapRemotePath(oldPath), s.mapRemotePath(newPath)); err != nil {
				sendStatus(reqID, fxFailure, err.Error())
				continue
			}
			sendStatus(reqID, fxOK, "ok")

		default:
			sendStatus(reqID, fxFailure, "unsupported op")
		}
	}
}

func TestCaddySSHSFTPAtomicUploadValidateReloadAndAbortOnValidationFailure(t *testing.T) {
	t.Parallel()

	env := newPlanApplyTestEnv(t)
	sshSrv := startFakeCaddySSHServer(t, "caddy")
	const remoteSnippetPath = "/etc/caddy/conf.d/homa.caddy"
	const rootCaddyfilePath = "/etc/caddy/Caddyfile"

	// 1. Create SSH/SFTP Caddy target with encrypted SSH key, passphrase, pinned host key, and root Caddyfile path.
	tgtRec := postJSON(t, env.handler, "/api/v1/automation/targets", map[string]any{
		"name":          "caddy-dmz-ssh",
		"provider_type": "caddy",
		"config": map[string]any{
			"delivery_mode":     "ssh_sftp",
			"ssh_host":          sshSrv.host,
			"ssh_port":          sshSrv.port,
			"ssh_user":          "caddy",
			"remote_file_path":  remoteSnippetPath,
			"caddy_config_path": rootCaddyfilePath,
			"ssh_host_key":      sshSrv.serverHostKey,
		},
		"secrets": map[string]string{
			"ssh_private_key": sshSrv.clientKeyPEM,
			"ssh_passphrase":  sshSrv.passphrase,
		},
	}, env.cookie)
	if tgtRec.Code != http.StatusCreated {
		t.Fatalf("create caddy ssh_sftp target: %d %s", tgtRec.Code, tgtRec.Body.String())
	}
	var target struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(tgtRec.Body.Bytes(), &target)

	// 2. Create reverse proxy route for caddy-dmz-ssh.
	routeRec := postJSON(t, env.handler, "/api/v1/proxy-routes", map[string]any{
		"hostname":     "vault.homelab.local",
		"upstream_url": "http://10.0.50.20:8200",
		"target_id":    target.ID,
		"tls_mode":     "internal",
		"enabled":      true,
	}, env.cookie)
	if routeRec.Code != http.StatusCreated {
		t.Fatalf("create proxy route: %d %s", routeRec.Code, routeRec.Body.String())
	}
	var route struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(routeRec.Body.Bytes(), &route)

	// 3. Plan -> inspects remote over SFTP without mutating or executing any remote commands.
	planID := triggerAndWaitForPlan(t, env.handler, env.cookie, target.ID)
	if len(sshSrv.Commands()) != 0 {
		t.Fatalf("Plan executed remote commands: %v", sshSrv.Commands())
	}

	// 4. Apply -> atomically uploads snippet via SFTP, executes `caddy validate` BEFORE `caddy reload`.
	triggerAndWaitForApply(t, env.handler, env.cookie, planID)

	cmds := sshSrv.Commands()
	if len(cmds) != 2 {
		t.Fatalf("expected 2 remote SSH commands (validate then reload), got %v", cmds)
	}
	if !strings.Contains(cmds[0], "caddy validate") || !strings.Contains(cmds[0], rootCaddyfilePath) {
		t.Fatalf("expected first command to be caddy validate on %s, got %q", rootCaddyfilePath, cmds[0])
	}
	if !strings.Contains(cmds[1], "caddy reload") || !strings.Contains(cmds[1], rootCaddyfilePath) {
		t.Fatalf("expected second command to be caddy reload on %s, got %q", rootCaddyfilePath, cmds[1])
	}

	uploaded, err := sshSrv.ReadRemoteFile(remoteSnippetPath)
	if err != nil {
		t.Fatalf("read uploaded remote snippet: %v", err)
	}
	if !strings.Contains(uploaded, "vault.homelab.local {\n\ttls internal\n\treverse_proxy http://10.0.50.20:8200\n}") {
		t.Fatalf("unexpected uploaded remote snippet:\n%s", uploaded)
	}

	// Verify no leftover temp files in remote directory.
	remoteDirEntries, _ := os.ReadDir(filepath.Dir(sshSrv.mapRemotePath(remoteSnippetPath)))
	for _, e := range remoteDirEntries {
		if strings.Contains(e.Name(), ".tmp") {
			t.Fatalf("found leftover temp file in remote SFTP dir: %s", e.Name())
		}
	}

	// 5. Re-run Plan -> reports no_changes cleanly.
	cleanPlanID := triggerAndWaitForPlan(t, env.handler, env.cookie, target.ID)
	cleanRec := getRequest(t, env.handler, "/api/v1/automation/plans/"+cleanPlanID, "", env.cookie)
	var cleanPlan struct {
		Status string `json:"status"`
		Plan   struct {
			HasChanges bool `json:"has_changes"`
			HasDrift   bool `json:"has_drift"`
		} `json:"plan"`
	}
	_ = json.Unmarshal(cleanRec.Body.Bytes(), &cleanPlan)
	if cleanPlan.Status != "no_changes" || cleanPlan.Plan.HasChanges || cleanPlan.Plan.HasDrift {
		t.Fatalf("expected no_changes after SSH/SFTP apply, got %+v", cleanPlan)
	}

	// 6. Update route in Homa, inject `caddy validate` failure -> Apply MUST abort WITHOUT calling `caddy reload`
	// and MUST roll back remote file to previous known-good content!
	updRec := doRequest(t, env.handler, http.MethodPatch, "/api/v1/proxy-routes/"+route.ID, map[string]any{
		"custom_directives": "bad_directive_xyz",
	}, "", env.cookie)
	if updRec.Code != http.StatusOK {
		t.Fatalf("update route: %d %s", updRec.Code, updRec.Body.String())
	}

	badPlanID := triggerAndWaitForPlan(t, env.handler, env.cookie, target.ID)
	sshSrv.ResetCommands()
	sshSrv.SetFailNextValidate("Error: adapting config using caddyfile: unrecognized directive: bad_directive_xyz")

	failApplyRec := postJSON(t, env.handler, "/api/v1/automation/plans/"+badPlanID+"/apply", nil, env.cookie)
	if failApplyRec.Code != http.StatusAccepted {
		t.Fatalf("expected 202 for apply job, got %d: %s", failApplyRec.Code, failApplyRec.Body.String())
	}
	var failJob struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(failApplyRec.Body.Bytes(), &failJob)
	waitForJobStatus(t, env.handler, env.cookie, failJob.ID, jobs.StatusFailed)

	cmdsAfterFail := sshSrv.Commands()
	if len(cmdsAfterFail) != 1 || !strings.Contains(cmdsAfterFail[0], "caddy validate") {
		t.Fatalf("expected ONLY caddy validate to run and abort before caddy reload, got %v", cmdsAfterFail)
	}
	rolledBack, err := sshSrv.ReadRemoteFile(remoteSnippetPath)
	if err != nil {
		t.Fatalf("read remote file after failed validate: %v", err)
	}
	if rolledBack != uploaded {
		t.Fatalf("expected remote snippet rolled back to previous valid content.\nGot:\n%s\nWant:\n%s", rolledBack, uploaded)
	}

	// 7. External edit on remote server -> Plan detects external drift over SFTP.
	sshSrv.WriteRemoteFile(t, remoteSnippetPath, strings.Replace(uploaded, "10.0.50.20:8200", "10.0.50.99:8200", 1))
	driftPlanID := triggerAndWaitForPlan(t, env.handler, env.cookie, target.ID)
	driftRec := getRequest(t, env.handler, "/api/v1/automation/plans/"+driftPlanID, "", env.cookie)
	var driftPlan struct {
		Plan struct {
			HasDrift     bool   `json:"has_drift"`
			DriftWarning string `json:"drift_warning"`
			UnifiedDiff  string `json:"unified_diff"`
		} `json:"plan"`
	}
	_ = json.Unmarshal(driftRec.Body.Bytes(), &driftPlan)
	if !driftPlan.Plan.HasDrift || driftPlan.Plan.DriftWarning == "" {
		t.Fatalf("expected external drift detected over SFTP, got %+v", driftPlan)
	}
	if !strings.Contains(driftPlan.Plan.UnifiedDiff, "10.0.50.99:8200") {
		t.Fatalf("expected unified diff to show externally drifted remote line, got:\n%s", driftPlan.Plan.UnifiedDiff)
	}
}
