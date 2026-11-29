package api_test

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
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
)

// fakeNetProber is a thin network-edge test double implementing discovery.NetProber.
// It simulates privilege states (privileged ARP/ICMP vs unprivileged CAP_NET_RAW fallback),
// ARP MAC lookups, reverse DNS, and mDNS, while routing TCP dials to real loopback TCP/HTTP/TLS test listeners.
type fakeNetProber struct {
	mu          sync.RWMutex
	rawOK       bool
	rawMode     string
	rawReason   string
	rawProbeErr error
	rawHosts    map[string]discovery.HostProbeResult
	macs        map[string]string
	rdns        map[string][]string
	mdns        map[string]string
	tcpRoutes   map[string]string // "ip:port" -> "127.0.0.1:ephemeralPort"
	dialHook    func(ctx context.Context, ip netip.Addr, port int)
}

func newFakeNetProber() *fakeNetProber {
	return &fakeNetProber{
		rawHosts:  make(map[string]discovery.HostProbeResult),
		macs:      make(map[string]string),
		rdns:      make(map[string][]string),
		mdns:      make(map[string]string),
		tcpRoutes: make(map[string]string),
	}
}

func (f *fakeNetProber) CheckRawPrivileges(_ context.Context) (string, string, bool) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	if f.rawOK {
		mode := f.rawMode
		if mode == "" {
			mode = discovery.DiscoveryModeARPICMP
		}
		reason := f.rawReason
		if reason == "" {
			reason = "CAP_NET_RAW available; using ARP/ICMP host discovery"
		}
		return mode, reason, true
	}
	reason := f.rawReason
	if reason == "" {
		reason = "CAP_NET_RAW unavailable; falling back to concurrent TCP connect discovery"
	}
	return discovery.DiscoveryModeTCPConnect, reason, false
}

func (f *fakeNetProber) ProbeHostRaw(_ context.Context, ip netip.Addr, _ time.Duration) (discovery.HostProbeResult, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	if f.rawProbeErr != nil {
		return discovery.HostProbeResult{}, f.rawProbeErr
	}
	if res, ok := f.rawHosts[ip.String()]; ok {
		return res, nil
	}
	return discovery.HostProbeResult{Alive: false}, nil
}

func (f *fakeNetProber) LookupMAC(_ context.Context, ip netip.Addr) string {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.macs[ip.String()]
}

func (f *fakeNetProber) DialTCP(ctx context.Context, ip netip.Addr, port int, timeout time.Duration) (net.Conn, error) {
	f.mu.RLock()
	route, ok := f.tcpRoutes[fmt.Sprintf("%s:%d", ip.String(), port)]
	hook := f.dialHook
	f.mu.RUnlock()

	if hook != nil {
		hook(ctx, ip, port)
	}
	if !ok {
		return nil, errors.New("connection refused")
	}
	dialer := &net.Dialer{Timeout: timeout}
	return dialer.DialContext(ctx, "tcp", route)
}

func (f *fakeNetProber) ReverseDNS(_ context.Context, ip netip.Addr, _ time.Duration) ([]string, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.rdns[ip.String()], nil
}

func (f *fakeNetProber) LookupMDNS(_ context.Context, ip netip.Addr, _ time.Duration) (string, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.mdns[ip.String()], nil
}

type discoveryTestEnv struct {
	handler   http.Handler
	runner    *jobs.Runner
	discovery *discovery.Service
	cookie    *http.Cookie
	prober    *fakeNetProber
}

func newDiscoveryTestEnv(t *testing.T, prober *fakeNetProber, extraProviders ...discovery.Provider) discoveryTestEnv {
	t.Helper()

	if prober == nil {
		prober = newFakeNetProber()
	}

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

	jobRunner := jobs.NewRunner(db.NewSQLiteJobRepository(conn), jobs.Options{
		WorkerCount:       2,
		SchedulerInterval: time.Hour,
	})
	reg := discovery.DefaultRegistry(prober)
	for _, p := range extraProviders {
		if err := reg.Register(p); err != nil {
			t.Fatalf("register extra discovery provider: %v", err)
		}
	}
	discSvc := discovery.NewService(db.NewSQLiteDiscoveryRepository(conn), reg)
	discSvc.ConfigureEngine(invSvc, jobRunner)

	if err := jobRunner.Start(ctx); err != nil {
		t.Fatalf("start jobs runner: %v", err)
	}
	t.Cleanup(jobRunner.Stop)

	handler := api.NewServer(api.Dependencies{
		System:     sysSvc,
		Auth:       authSvc,
		Inventory:  invSvc,
		Automation: autoSvc,
		Discovery:  discSvc,
		Jobs:       jobRunner,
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

	return discoveryTestEnv{
		handler:   handler,
		runner:    jobRunner,
		discovery: discSvc,
		cookie:    cookie,
		prober:    prober,
	}
}

func startLoopbackHTTPListener(t *testing.T, handler http.Handler) string {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return srv.Listener.Addr().String()
}

func startLoopbackTLSListener(t *testing.T, cn string, dnsSANs []string, ipSANs []net.IP, handler http.Handler) string {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate ecdsa key: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: cn, Organization: []string{"Homelab Self-Signed"}},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     dnsSANs,
		IPAddresses:  ipSANs,
	}
	derBytes, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatalf("create self-signed cert: %v", err)
	}
	cert := tls.Certificate{
		Certificate: [][]byte{derBytes},
		PrivateKey:  priv,
	}

	srv := httptest.NewUnstartedServer(handler)
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{cert}}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv.Listener.Addr().String()
}

func startLoopbackTCPBannerListener(t *testing.T, banner string) string {
	t.Helper()
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen tcp banner: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })

	go func() {
		for {
			conn, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}
			go func(c net.Conn) {
				defer func() { _ = c.Close() }()
				_, _ = c.Write([]byte(banner))
			}(conn)
		}
	}()
	return ln.Addr().String()
}

func TestDiscoveryProvidersAndScanProfileCRUDAndCronSync(t *testing.T) {
	t.Parallel()

	env := newDiscoveryTestEnv(t, nil)

	// 1. Verify built-in discovery provider descriptor.
	provRec := getRequest(t, env.handler, "/api/v1/discovery/providers", "", env.cookie)
	if provRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/discovery/providers status=%d body=%s", provRec.Code, provRec.Body.String())
	}
	var provBody struct {
		Providers []discovery.ScanProviderDescriptor `json:"providers"`
	}
	if err := json.Unmarshal(provRec.Body.Bytes(), &provBody); err != nil {
		t.Fatalf("decode providers: %v", err)
	}
	if len(provBody.Providers) != 1 || provBody.Providers[0].Type != discovery.ProviderTypePureGoActive {
		t.Fatalf("expected pure_go_active provider, got %+v", provBody.Providers)
	}
	if len(provBody.Providers[0].PortPresets) == 0 || len(provBody.Providers[0].DefaultPorts) == 0 {
		t.Fatalf("expected default ports and presets, got %+v", provBody.Providers[0])
	}

	// 2. Create an inventory subnet to reference from the scan profile.
	subRec := postJSON(t, env.handler, "/api/v1/subnets", map[string]any{
		"name": "Lab Services VLAN",
		"cidr": "10.0.40.0/29",
	}, env.cookie)
	if subRec.Code != http.StatusCreated {
		t.Fatalf("create subnet status=%d body=%s", subRec.Code, subRec.Body.String())
	}
	var subnet struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(subRec.Body.Bytes(), &subnet); err != nil {
		t.Fatalf("decode subnet: %v", err)
	}

	// 3. Validation checks.
	emptyTargetRec := postJSON(t, env.handler, "/api/v1/discovery/profiles", map[string]any{
		"name": "No Targets",
	}, env.cookie)
	if emptyTargetRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for missing targets, got %d: %s", emptyTargetRec.Code, emptyTargetRec.Body.String())
	}

	oversizedRec := postJSON(t, env.handler, "/api/v1/discovery/profiles", map[string]any{
		"name":  "Too Big",
		"cidrs": []string{"10.0.0.0/8"},
	}, env.cookie)
	if oversizedRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for oversized CIDR, got %d: %s", oversizedRec.Code, oversizedRec.Body.String())
	}

	badCronRec := postJSON(t, env.handler, "/api/v1/discovery/profiles", map[string]any{
		"name":      "Bad Cron",
		"cidrs":     []string{"10.0.40.1/32"},
		"cron_expr": "not a cron",
	}, env.cookie)
	if badCronRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for invalid cron, got %d: %s", badCronRec.Code, badCronRec.Body.String())
	}

	// 4. Create scan profile targeting both an inventory subnet and an explicit CIDR with cron schedule.
	createRec := postJSON(t, env.handler, "/api/v1/discovery/profiles", map[string]any{
		"name":        "Core Homelab Scan",
		"description": "Scans core services VLAN plus gateway",
		"subnet_ids":  []string{subnet.ID},
		"cidrs":       []string{"10.0.50.1/32"},
		"ports":       []int{22, 80, 443, 8006, 3000},
		"concurrency": 32,
		"timeout_ms":  800,
		"cron_expr":   "*/15 * * * *",
	}, env.cookie)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create profile status=%d body=%s", createRec.Code, createRec.Body.String())
	}
	var created discovery.ScanProfile
	if err := json.Unmarshal(createRec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode profile: %v", err)
	}
	if created.ScheduleID == nil || *created.ScheduleID == "" {
		t.Fatalf("expected linked schedule_id when cron_expr is set")
	}
	if created.NextRunAt == nil {
		t.Fatalf("expected next_run_at populated for enabled scheduled profile")
	}
	if len(created.Subnets) != 1 || created.Subnets[0].CIDR != "10.0.40.0/29" {
		t.Fatalf("expected resolved subnet metadata, got %+v", created.Subnets)
	}

	// Duplicate name returns 409 Conflict.
	dupRec := postJSON(t, env.handler, "/api/v1/discovery/profiles", map[string]any{
		"name":  "Core Homelab Scan",
		"cidrs": []string{"10.0.50.1/32"},
	}, env.cookie)
	if dupRec.Code != http.StatusConflict {
		t.Fatalf("expected 409 for duplicate profile name, got %d", dupRec.Code)
	}

	// Verify linked schedule exists in job_schedules.
	schedRec := getRequest(t, env.handler, "/api/v1/jobs/schedules", "", env.cookie)
	if schedRec.Code != http.StatusOK {
		t.Fatalf("list schedules status=%d", schedRec.Code)
	}
	if !strings.Contains(schedRec.Body.String(), *created.ScheduleID) {
		t.Fatalf("expected linked schedule %s in /api/v1/jobs/schedules: %s", *created.ScheduleID, schedRec.Body.String())
	}

	// 5. Update profile: rename and clear cron_expr -> linked schedule removed.
	patchRec := patchJSON(t, env.handler, "/api/v1/discovery/profiles/"+created.ID, map[string]any{
		"name":      "Core Lab Manual",
		"cron_expr": "",
		"ports":     []int{80, 443},
	}, env.cookie)
	if patchRec.Code != http.StatusOK {
		t.Fatalf("patch profile status=%d body=%s", patchRec.Code, patchRec.Body.String())
	}
	var updated discovery.ScanProfile
	if err := json.Unmarshal(patchRec.Body.Bytes(), &updated); err != nil {
		t.Fatalf("decode updated profile: %v", err)
	}
	if updated.Name != "Core Lab Manual" || updated.ScheduleID != nil || updated.CronExpr != "" {
		t.Fatalf("expected cleared schedule after patch, got %+v", updated)
	}

	// 6. Re-enable cron, then delete profile and verify linked schedule is cleaned up.
	patchCronRec := patchJSON(t, env.handler, "/api/v1/discovery/profiles/"+created.ID, map[string]any{
		"cron_expr": "0 * * * *",
	}, env.cookie)
	if patchCronRec.Code != http.StatusOK {
		t.Fatalf("re-add cron status=%d body=%s", patchCronRec.Code, patchCronRec.Body.String())
	}
	var withCron discovery.ScanProfile
	_ = json.Unmarshal(patchCronRec.Body.Bytes(), &withCron)
	if withCron.ScheduleID == nil {
		t.Fatalf("expected recreated schedule_id")
	}

	delRec := deleteRequest(t, env.handler, "/api/v1/discovery/profiles/"+created.ID, "", env.cookie)
	if delRec.Code != http.StatusNoContent {
		t.Fatalf("delete profile status=%d body=%s", delRec.Code, delRec.Body.String())
	}

	schedAfterDel := getRequest(t, env.handler, "/api/v1/jobs/schedules", "", env.cookie)
	if strings.Contains(schedAfterDel.Body.String(), *withCron.ScheduleID) {
		t.Fatalf("expected linked schedule %s to be deleted with profile", *withCron.ScheduleID)
	}
}

func TestDiscoveryScanUnprivilegedFallbackSSEAndHomelabAppFingerprinting(t *testing.T) {
	t.Parallel()

	prober := newFakeNetProber()
	prober.rawOK = false // Simulate running without CAP_NET_RAW -> automatic TCP connect fallback.

	// Spin up real loopback TCP, HTTP, and TLS listeners simulating 7 homelab apps + SSH across 4 hosts.
	proxmoxAddr := startLoopbackTLSListener(
		t,
		"pve-01.homelab.local",
		[]string{"pve-01.homelab.local", "pve.internal"},
		[]net.IP{net.ParseIP("10.0.40.1")},
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/favicon.ico" {
				w.Header().Set("Content-Type", "image/x-icon")
				_, _ = w.Write([]byte("PROXMOX-ICON-BYTES"))
				return
			}
			w.Header().Set("Server", "pve-api-daemon/3.0")
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<html><head><title>pve-01 - Proxmox Virtual Environment</title><link rel="icon" href="/favicon.ico"></head><body>/pve2/ext6</body></html>`))
		}),
	)
	sshAddr := startLoopbackTCPBannerListener(t, "SSH-2.0-OpenSSH_9.6p1 Debian-3\r\n")

	haAddr := startLoopbackHTTPListener(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/static/icons/favicon.ico" {
			w.Header().Set("Content-Type", "image/x-icon")
			_, _ = w.Write([]byte("HA-ICON-BYTES"))
			return
		}
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><head><title>Home Assistant</title><link rel="shortcut icon" href="/static/icons/favicon.ico"></head><body><home-assistant></home-assistant></body></html>`))
	}))

	grafanaAddr := startLoopbackHTTPListener(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/favicon.ico" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Set-Cookie", "grafana_session=super-secret-cookie-value; Path=/; HttpOnly")
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><head><title>Grafana</title></head><body><script>window.grafanaBootData = {};</script></body></html>`))
	}))

	jellyfinAddr := startLoopbackHTTPListener(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/favicon.ico" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("X-Application", "Jellyfin")
		w.Header().Set("Server", "Kestrel")
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><head><title>Jellyfin</title></head><body>Jellyfin Media Server</body></html>`))
	}))

	technitiumAddr := startLoopbackHTTPListener(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/favicon.ico" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><head><title>Technitium DNS Server v13.0</title></head><body>/api/user/login</body></html>`))
	}))

	portainerAddr := startLoopbackHTTPListener(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/favicon.ico" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html ng-app="portainer"><head><title>Portainer</title></head><body>Portainer CE</body></html>`))
	}))

	caddyAddr := startLoopbackHTTPListener(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Server", "Caddy")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"apps":{"http":{}}}`))
	}))

	// Wire 10.0.40.0/29 (hosts .1 .. .6) on the thin network-probe edge.
	prober.tcpRoutes["10.0.40.1:8006"] = proxmoxAddr
	prober.tcpRoutes["10.0.40.1:22"] = sshAddr
	prober.macs["10.0.40.1"] = "52:54:00:aa:bb:01"
	prober.rdns["10.0.40.1"] = []string{"pve-01.homelab.local"}

	prober.tcpRoutes["10.0.40.2:8123"] = haAddr
	prober.tcpRoutes["10.0.40.2:3000"] = grafanaAddr
	prober.macs["10.0.40.2"] = "dc:a6:32:11:22:02"
	prober.mdns["10.0.40.2"] = "ha-pi.local"

	prober.tcpRoutes["10.0.40.3:8096"] = jellyfinAddr
	prober.tcpRoutes["10.0.40.3:5380"] = technitiumAddr

	prober.tcpRoutes["10.0.40.4:9000"] = portainerAddr
	prober.tcpRoutes["10.0.40.4:2019"] = caddyAddr

	env := newDiscoveryTestEnv(t, prober)

	// Create inventory subnet 10.0.40.0/29 and scan profile targeting it.
	subRec := postJSON(t, env.handler, "/api/v1/subnets", map[string]any{
		"name": "Homelab LAN",
		"cidr": "10.0.40.0/29",
	}, env.cookie)
	if subRec.Code != http.StatusCreated {
		t.Fatalf("create subnet failed: %d %s", subRec.Code, subRec.Body.String())
	}
	var sub struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(subRec.Body.Bytes(), &sub)

	profRec := postJSON(t, env.handler, "/api/v1/discovery/profiles", map[string]any{
		"name":        "Unprivileged Homelab Scan",
		"subnet_ids":  []string{sub.ID},
		"ports":       []int{22, 2019, 3000, 5380, 8006, 8096, 8123, 9000},
		"concurrency": 16,
		"timeout_ms":  1500,
	}, env.cookie)
	if profRec.Code != http.StatusCreated {
		t.Fatalf("create profile failed: %d %s", profRec.Code, profRec.Body.String())
	}
	var profile discovery.ScanProfile
	_ = json.Unmarshal(profRec.Body.Bytes(), &profile)

	// Trigger on-demand scan over HTTP.
	httpSrv := httptest.NewServer(env.handler)
	t.Cleanup(httpSrv.Close)

	trigRec := postJSON(t, env.handler, "/api/v1/discovery/profiles/"+profile.ID+"/run", nil, env.cookie)
	if trigRec.Code != http.StatusAccepted {
		t.Fatalf("trigger scan status=%d body=%s", trigRec.Code, trigRec.Body.String())
	}
	var triggered discovery.TriggerScanResult
	if err := json.Unmarshal(trigRec.Body.Bytes(), &triggered); err != nil {
		t.Fatalf("decode trigger response: %v", err)
	}

	// Open real SSE stream for the background job run and collect events until terminal status.
	sseCtx, cancelSSE := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancelSSE()
	sseReq, err := http.NewRequestWithContext(sseCtx, http.MethodGet, httpSrv.URL+"/api/v1/jobs/"+triggered.JobRun.ID+"/events", nil)
	if err != nil {
		t.Fatalf("new sse request: %v", err)
	}
	sseReq.AddCookie(env.cookie)
	sseResp, err := httpSrv.Client().Do(sseReq)
	if err != nil {
		t.Fatalf("connect sse: %v", err)
	}
	defer func() { _ = sseResp.Body.Close() }()

	if sseResp.StatusCode != http.StatusOK {
		t.Fatalf("sse status=%d", sseResp.StatusCode)
	}

	var (
		sawFallbackLog bool
		sawProgress    bool
		sawSucceeded   bool
	)
	scanner := bufio.NewScanner(sseResp.Body)
	var curEvent string
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "event: ") {
			curEvent = strings.TrimPrefix(line, "event: ")
			continue
		}
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		data := strings.TrimPrefix(line, "data: ")
		switch curEvent {
		case "log":
			if strings.Contains(data, "tcp_connect") && strings.Contains(data, "CAP_NET_RAW") {
				sawFallbackLog = true
			}
		case "progress":
			sawProgress = true
		case "status", "snapshot":
			var jr jobs.JobRun
			if json.Unmarshal([]byte(data), &jr) == nil && jr.Status == jobs.StatusSucceeded {
				sawSucceeded = true
			}
		}
		if sawSucceeded && sawFallbackLog {
			break
		}
	}

	// Wait for job completion in case snapshot arrived before replayed logs finished.
	detailJob := waitForJobStatus(t, env.handler, env.cookie, triggered.JobRun.ID, jobs.StatusSucceeded)
	logsRaw, _ := json.Marshal(detailJob["logs"])
	if !sawFallbackLog && strings.Contains(string(logsRaw), "CAP_NET_RAW") && strings.Contains(string(logsRaw), "tcp_connect") {
		sawFallbackLog = true
	}
	if !sawFallbackLog {
		t.Fatalf("expected unprivileged fallback log mentioning CAP_NET_RAW and tcp_connect, logs=%s", string(logsRaw))
	}
	if !sawProgress {
		// Fast loopback scans may already be terminal before SSE connects; check persisted progress counters on job run.
		runObj, _ := detailJob["run"].(map[string]any)
		if completed, _ := runObj["progress_completed"].(float64); completed <= 0 {
			t.Fatalf("expected progress counters > 0, got %+v", runObj)
		}
	}

	// Fetch persisted scan run detail and verify structured findings.
	runRec := getRequest(t, env.handler, "/api/v1/discovery/runs/"+triggered.ScanRun.ID, "", env.cookie)
	if runRec.Code != http.StatusOK {
		t.Fatalf("get scan run status=%d body=%s", runRec.Code, runRec.Body.String())
	}
	if strings.Contains(runRec.Body.String(), "super-secret-cookie-value") {
		t.Fatalf("cookie secret value leaked into scan findings response")
	}

	var runDetail discovery.ScanRunDetail
	if err := json.Unmarshal(runRec.Body.Bytes(), &runDetail); err != nil {
		t.Fatalf("decode scan run detail: %v", err)
	}

	if runDetail.Run.Status != jobs.StatusSucceeded {
		t.Fatalf("expected scan run succeeded, got %q", runDetail.Run.Status)
	}
	if runDetail.Run.DiscoveryMode != discovery.DiscoveryModeTCPConnect {
		t.Fatalf("expected discovery_mode=tcp_connect, got %q", runDetail.Run.DiscoveryMode)
	}
	if runDetail.Run.HostsTotal != 6 || runDetail.Run.LiveHosts != 4 || runDetail.Run.OpenPorts != 8 || runDetail.Run.FindingsCount != 4 {
		t.Fatalf("unexpected scan run counters: %+v", runDetail.Run)
	}

	byIP := make(map[string]discovery.ScanFinding, len(runDetail.Findings))
	for _, f := range runDetail.Findings {
		byIP[f.IPAddress] = f
	}

	// Host 1: Proxmox VE (TLS SANs + favicon + rDNS + MAC) + OpenSSH banner.
	h1, ok := byIP["10.0.40.1"]
	if !ok {
		t.Fatalf("missing finding for 10.0.40.1")
	}
	if h1.MACAddress != "52:54:00:aa:bb:01" || h1.ReverseDNS != "pve-01.homelab.local" {
		t.Fatalf("unexpected h1 MAC/rDNS: %+v", h1)
	}
	if h1.SubnetID == nil || *h1.SubnetID != sub.ID {
		t.Fatalf("expected subnet_id=%s on finding, got %v", sub.ID, h1.SubnetID)
	}
	if !containsString(h1.TLSSANs, "pve-01.homelab.local") || !containsString(h1.TLSSANs, "pve.internal") {
		t.Fatalf("expected TLS SANs extracted on h1, got %v", h1.TLSSANs)
	}
	if h1.PrimaryApp != "Proxmox VE" {
		t.Fatalf("expected PrimaryApp=Proxmox VE on h1, got %q", h1.PrimaryApp)
	}
	assertPortApp(t, h1, 8006, "proxmox")
	assertPortApp(t, h1, 22, "openssh")
	p8006 := findPort(t, h1, 8006)
	if p8006.HTTP == nil || !strings.HasPrefix(p8006.HTTP.FaviconHash, "sha256:") {
		t.Fatalf("expected favicon SHA-256 hash on Proxmox port 8006, got %+v", p8006.HTTP)
	}
	if p8006.TLS == nil || !p8006.TLS.SelfSigned {
		t.Fatalf("expected self_signed TLS info on Proxmox port 8006, got %+v", p8006.TLS)
	}

	// Host 2: Home Assistant (mDNS + favicon) + Grafana (Set-Cookie name without value).
	h2, ok := byIP["10.0.40.2"]
	if !ok {
		t.Fatalf("missing finding for 10.0.40.2")
	}
	if h2.MDNSHostname != "ha-pi.local" || !containsString(h2.Hostnames, "ha-pi.local") {
		t.Fatalf("expected mDNS hostname ha-pi.local on h2, got %+v", h2)
	}
	assertPortApp(t, h2, 8123, "home_assistant")
	assertPortApp(t, h2, 3000, "grafana")
	p8123 := findPort(t, h2, 8123)
	if p8123.HTTP == nil || !strings.HasPrefix(p8123.HTTP.FaviconHash, "sha256:") {
		t.Fatalf("expected favicon hash on Home Assistant port 8123, got %+v", p8123.HTTP)
	}

	// Host 3: Jellyfin + Technitium DNS.
	h3, ok := byIP["10.0.40.3"]
	if !ok {
		t.Fatalf("missing finding for 10.0.40.3")
	}
	assertPortApp(t, h3, 8096, "jellyfin")
	assertPortApp(t, h3, 5380, "technitium")

	// Host 4: Portainer + Caddy.
	h4, ok := byIP["10.0.40.4"]
	if !ok {
		t.Fatalf("missing finding for 10.0.40.4")
	}
	assertPortApp(t, h4, 9000, "portainer")
	assertPortApp(t, h4, 2019, "caddy")
}

func TestDiscoveryPrivilegedARPICMPAndScheduledExecutionAndRuntimeFallback(t *testing.T) {
	t.Parallel()

	prober := newFakeNetProber()
	prober.rawOK = true
	prober.rawMode = discovery.DiscoveryModeARPICMP
	prober.rawHosts["10.0.60.2"] = discovery.HostProbeResult{
		Alive:  true,
		MAC:    "aa:bb:cc:dd:ee:02",
		Method: discovery.DiscoveryModeARPICMP,
		RTT:    3 * time.Millisecond,
	}

	caddyAddr := startLoopbackHTTPListener(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Server", "Caddy")
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><head><title>Caddy</title></head><body>ok</body></html>`))
	}))
	prober.tcpRoutes["10.0.60.2:80"] = caddyAddr

	env := newDiscoveryTestEnv(t, prober)

	// Create scheduled scan profile.
	profRec := postJSON(t, env.handler, "/api/v1/discovery/profiles", map[string]any{
		"name":      "Scheduled ARP Scan",
		"cidrs":     []string{"10.0.60.0/30"},
		"ports":     []int{80},
		"cron_expr": "* * * * *",
	}, env.cookie)
	if profRec.Code != http.StatusCreated {
		t.Fatalf("create scheduled profile status=%d body=%s", profRec.Code, profRec.Body.String())
	}
	var profile discovery.ScanProfile
	_ = json.Unmarshal(profRec.Body.Bytes(), &profile)

	// Advance scheduler deterministically to trigger the cron-scheduled scan.
	triggered, err := env.runner.TickScheduler(t.Context(), time.Now().UTC().Add(2*time.Minute))
	if err != nil {
		t.Fatalf("TickScheduler error: %v", err)
	}
	if triggered != 1 {
		t.Fatalf("expected 1 scheduled scan triggered, got %d", triggered)
	}

	// Poll scan runs list until scheduled run completes.
	var scheduledRun discovery.ScanRun
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		rec := getRequest(t, env.handler, "/api/v1/discovery/runs?profile_id="+profile.ID, "", env.cookie)
		var list discovery.ScanRunListResult
		if rec.Code == http.StatusOK && json.Unmarshal(rec.Body.Bytes(), &list) == nil && len(list.Items) > 0 {
			if list.Items[0].Status == jobs.StatusSucceeded {
				scheduledRun = list.Items[0]
				break
			}
		}
		time.Sleep(15 * time.Millisecond)
	}
	if scheduledRun.ID == "" {
		t.Fatalf("timed out waiting for scheduled scan run to succeed")
	}
	if scheduledRun.JobRunID != nil {
		waitForJobStatus(t, env.handler, env.cookie, *scheduledRun.JobRunID, jobs.StatusSucceeded)
	}
	if scheduledRun.TriggerSource != jobs.TriggerSchedule {
		t.Fatalf("expected trigger_source=schedule, got %q", scheduledRun.TriggerSource)
	}
	if scheduledRun.DiscoveryMode != discovery.DiscoveryModeARPICMP {
		t.Fatalf("expected discovery_mode=arp_icmp, got %q", scheduledRun.DiscoveryMode)
	}
	if scheduledRun.LiveHosts != 1 || scheduledRun.OpenPorts != 1 {
		t.Fatalf("unexpected scheduled run counters: %+v", scheduledRun)
	}

	detailRec := getRequest(t, env.handler, "/api/v1/discovery/runs/"+scheduledRun.ID, "", env.cookie)
	var detail discovery.ScanRunDetail
	_ = json.Unmarshal(detailRec.Body.Bytes(), &detail)
	if len(detail.Findings) != 1 || detail.Findings[0].MACAddress != "aa:bb:cc:dd:ee:02" {
		t.Fatalf("expected ARP MAC finding for 10.0.60.2, got %+v", detail.Findings)
	}

	// Now simulate runtime EPERM during ProbeHostRaw -> verifies graceful runtime fallback to tcp_connect.
	prober.mu.Lock()
	prober.rawProbeErr = discovery.ErrPermissionDenied
	prober.mu.Unlock()

	trigRec := postJSON(t, env.handler, "/api/v1/discovery/profiles/"+profile.ID+"/run", nil, env.cookie)
	if trigRec.Code != http.StatusAccepted {
		t.Fatalf("trigger runtime fallback scan status=%d body=%s", trigRec.Code, trigRec.Body.String())
	}
	var trig discovery.TriggerScanResult
	_ = json.Unmarshal(trigRec.Body.Bytes(), &trig)

	waitForJobStatus(t, env.handler, env.cookie, trig.JobRun.ID, jobs.StatusSucceeded)
	fbRec := getRequest(t, env.handler, "/api/v1/discovery/runs/"+trig.ScanRun.ID, "", env.cookie)
	var fbDetail discovery.ScanRunDetail
	_ = json.Unmarshal(fbRec.Body.Bytes(), &fbDetail)
	if fbDetail.Run.DiscoveryMode != discovery.DiscoveryModeTCPConnect || fbDetail.Run.LiveHosts != 1 {
		t.Fatalf("expected runtime fallback to tcp_connect with 1 live host, got %+v", fbDetail.Run)
	}
}

type mockAPIProvider struct{}

func (m mockAPIProvider) Descriptor() discovery.ScanProviderDescriptor {
	return discovery.ScanProviderDescriptor{
		Type:         "docker_collector",
		DisplayName:  "Docker Collector (Mock)",
		Description:  "Mock API collector verifying Discovery Provider extensibility.",
		Capabilities: []string{"api_inventory"},
		DefaultPorts: []int{2375},
	}
}

func (m mockAPIProvider) Scan(_ context.Context, req discovery.ScanRequest, emit func(discovery.ScanProgress)) (discovery.ScanResult, error) {
	finding := discovery.ScanFinding{
		IPAddress:       "10.0.99.10",
		Hostnames:       []string{"docker-host.local"},
		DiscoveryMethod: "api",
		OpenPorts: []discovery.DiscoveredPort{
			{
				Port:        9000,
				Protocol:    "tcp",
				ServiceName: "portainer",
				AppFingerprint: &discovery.AppFingerprint{
					AppType:    "portainer",
					AppName:    "Portainer",
					Confidence: "high",
				},
			},
		},
		PrimaryApp:   "Portainer",
		DiscoveredAt: time.Now().UTC(),
	}
	emit(discovery.ScanProgress{
		Phase:         "fingerprint",
		DiscoveryMode: "api",
		HostsTotal:    1,
		HostsChecked:  1,
		LiveHosts:     1,
		OpenPorts:     1,
		Completed:     1,
		Total:         1,
		Level:         "info",
		Message:       "Collected 1 container host from mock Docker API",
	})
	return discovery.ScanResult{
		DiscoveryMode: "api",
		HostsTotal:    1,
		HostsChecked:  1,
		LiveHosts:     1,
		OpenPorts:     1,
		Findings:      []discovery.ScanFinding{finding},
	}, nil
}

func TestDiscoveryProviderExtensibilityAndOverlapAndDisabledProfile(t *testing.T) {
	t.Parallel()

	prober := newFakeNetProber()
	blockCh := make(chan struct{})
	startedCh := make(chan struct{}, 1)
	prober.dialHook = func(ctx context.Context, _ netip.Addr, _ int) {
		select {
		case startedCh <- struct{}{}:
		default:
		}
		select {
		case <-blockCh:
		case <-ctx.Done():
		}
	}

	env := newDiscoveryTestEnv(t, prober, mockAPIProvider{})

	var (
		hookMu       sync.Mutex
		hookFindings []discovery.ScanFinding
	)
	env.discovery.OnScanComplete(func(_ context.Context, _ discovery.ScanRun, findings []discovery.ScanFinding) {
		hookMu.Lock()
		defer hookMu.Unlock()
		hookFindings = append(hookFindings, findings...)
	})

	// 1. Custom Discovery Provider plugs into the exact same pipeline.
	customProfRec := postJSON(t, env.handler, "/api/v1/discovery/profiles", map[string]any{
		"name":          "Docker API Sync",
		"provider_type": "docker_collector",
		"cidrs":         []string{"10.0.99.10/32"},
	}, env.cookie)
	if customProfRec.Code != http.StatusCreated {
		t.Fatalf("create custom provider profile status=%d body=%s", customProfRec.Code, customProfRec.Body.String())
	}
	var customProfile discovery.ScanProfile
	_ = json.Unmarshal(customProfRec.Body.Bytes(), &customProfile)

	customTrig := postJSON(t, env.handler, "/api/v1/discovery/profiles/"+customProfile.ID+"/run", nil, env.cookie)
	if customTrig.Code != http.StatusAccepted {
		t.Fatalf("trigger custom provider status=%d body=%s", customTrig.Code, customTrig.Body.String())
	}
	var customRes discovery.TriggerScanResult
	_ = json.Unmarshal(customTrig.Body.Bytes(), &customRes)
	waitForJobStatus(t, env.handler, env.cookie, customRes.JobRun.ID, jobs.StatusSucceeded)

	hookMu.Lock()
	gotHookCount := len(hookFindings)
	hookMu.Unlock()
	if gotHookCount != 1 || hookFindings[0].PrimaryApp != "Portainer" {
		t.Fatalf("expected OnScanComplete hook to receive custom provider finding, got %+v", hookFindings)
	}

	// 2. Overlap rejection for concurrent runs of the same profile.
	activeProfRec := postJSON(t, env.handler, "/api/v1/discovery/profiles", map[string]any{
		"name":  "Slow Scan",
		"cidrs": []string{"10.0.70.1/32"},
		"ports": []int{80},
	}, env.cookie)
	var activeProfile discovery.ScanProfile
	_ = json.Unmarshal(activeProfRec.Body.Bytes(), &activeProfile)

	firstRun := postJSON(t, env.handler, "/api/v1/discovery/profiles/"+activeProfile.ID+"/run", nil, env.cookie)
	if firstRun.Code != http.StatusAccepted {
		t.Fatalf("first trigger failed: %d %s", firstRun.Code, firstRun.Body.String())
	}
	<-startedCh

	secondRun := postJSON(t, env.handler, "/api/v1/discovery/profiles/"+activeProfile.ID+"/run", nil, env.cookie)
	if secondRun.Code != http.StatusConflict {
		t.Fatalf("expected 409 overlap conflict for concurrent scan, got %d: %s", secondRun.Code, secondRun.Body.String())
	}
	close(blockCh)

	// 3. Disabled profile cannot be manually triggered.
	disabled := false
	disProfRec := postJSON(t, env.handler, "/api/v1/discovery/profiles", map[string]any{
		"name":    "Disabled Profile",
		"cidrs":   []string{"10.0.70.2/32"},
		"enabled": disabled,
	}, env.cookie)
	var disProfile discovery.ScanProfile
	_ = json.Unmarshal(disProfRec.Body.Bytes(), &disProfile)

	disTrig := postJSON(t, env.handler, "/api/v1/discovery/profiles/"+disProfile.ID+"/run", nil, env.cookie)
	if disTrig.Code != http.StatusConflict {
		t.Fatalf("expected 409 for disabled profile trigger, got %d: %s", disTrig.Code, disTrig.Body.String())
	}
}

func containsString(list []string, target string) bool {
	for _, s := range list {
		if s == target {
			return true
		}
	}
	return false
}

func findPort(t *testing.T, finding discovery.ScanFinding, port int) discovery.DiscoveredPort {
	t.Helper()
	for _, p := range finding.OpenPorts {
		if p.Port == port {
			return p
		}
	}
	t.Fatalf("port %d not found in finding %s (ports: %+v)", port, finding.IPAddress, finding.OpenPorts)
	return discovery.DiscoveredPort{}
}

func assertPortApp(t *testing.T, finding discovery.ScanFinding, port int, wantAppType string) {
	t.Helper()
	p := findPort(t, finding, port)
	if p.AppFingerprint == nil || p.AppFingerprint.AppType != wantAppType {
		t.Fatalf("host %s port %d: expected app_type=%q, got %+v", finding.IPAddress, port, wantAppType, p.AppFingerprint)
	}
}
