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
	mu               sync.RWMutex
	rawOK            bool
	rawMode          string
	rawReason        string
	rawProbeErr      error
	rawHosts         map[string]discovery.HostProbeResult
	unprivIPv4OK     bool
	unprivIPv6OK     bool
	unprivReason     string
	unprivProbeErr   error
	unprivHosts      map[string]discovery.HostProbeResult
	macs             map[string]string
	rdns             map[string][]string
	mdns             map[string]string
	tcpRoutes        map[string]string // "ip:port" -> "127.0.0.1:ephemeralPort"
	dialHook         func(ctx context.Context, ip netip.Addr, port int)
	checkRawCalls    int
	probeRawCalls    int
	checkUnprivCalls int
	probeUnprivCalls int
	checkOrder       []string
}

func newFakeNetProber() *fakeNetProber {
	return &fakeNetProber{
		rawHosts:    make(map[string]discovery.HostProbeResult),
		unprivHosts: make(map[string]discovery.HostProbeResult),
		macs:        make(map[string]string),
		rdns:        make(map[string][]string),
		mdns:        make(map[string]string),
		tcpRoutes:   make(map[string]string),
	}
}

func (f *fakeNetProber) CheckRawPrivileges(_ context.Context) (string, string, bool) {
	f.mu.Lock()
	f.checkRawCalls++
	f.checkOrder = append(f.checkOrder, "raw")
	rawOK := f.rawOK
	rawMode := f.rawMode
	rawReason := f.rawReason
	f.mu.Unlock()
	if rawOK {
		mode := rawMode
		if mode == "" {
			mode = discovery.DiscoveryModeARPICMP
		}
		reason := rawReason
		if reason == "" {
			reason = "CAP_NET_RAW available; using ARP/ICMP host discovery"
		}
		return mode, reason, true
	}
	reason := rawReason
	if reason == "" {
		reason = "CAP_NET_RAW unavailable; falling back to concurrent TCP connect discovery"
	}
	return discovery.DiscoveryModeTCPConnect, reason, false
}

func (f *fakeNetProber) CheckUnprivilegedICMP(_ context.Context) (bool, bool, string) {
	f.mu.Lock()
	f.checkUnprivCalls++
	f.checkOrder = append(f.checkOrder, "unprivileged")
	ipv4OK := f.unprivIPv4OK
	ipv6OK := f.unprivIPv6OK
	reason := f.unprivReason
	f.mu.Unlock()
	if reason == "" {
		switch {
		case ipv4OK && ipv6OK:
			reason = "Unprivileged datagram ICMP (SOCK_DGRAM) available for IPv4 and IPv6; using ICMP host discovery with local ARP enrichment"
		case ipv4OK:
			reason = "Unprivileged datagram ICMP (SOCK_DGRAM) available for IPv4; using ICMP host discovery with local ARP enrichment"
		case ipv6OK:
			reason = "Unprivileged datagram ICMP (SOCK_DGRAM) available for IPv6; using ICMPv6 host discovery"
		default:
			reason = "Unprivileged datagram ICMP (SOCK_DGRAM) unavailable (operation not permitted)"
		}
	}
	return ipv4OK, ipv6OK, reason
}

func (f *fakeNetProber) ProbeHostRaw(_ context.Context, ip netip.Addr, _ time.Duration) (discovery.HostProbeResult, error) {
	f.mu.Lock()
	f.probeRawCalls++
	rawProbeErr := f.rawProbeErr
	res, ok := f.rawHosts[ip.String()]
	f.mu.Unlock()
	if rawProbeErr != nil {
		return discovery.HostProbeResult{}, rawProbeErr
	}
	if ok {
		return res, nil
	}
	return discovery.HostProbeResult{Alive: false}, nil
}

func (f *fakeNetProber) ProbeHostUnprivilegedICMP(_ context.Context, ip netip.Addr, _ time.Duration) (discovery.HostProbeResult, error) {
	f.mu.Lock()
	f.probeUnprivCalls++
	unprivProbeErr := f.unprivProbeErr
	res, ok := f.unprivHosts[ip.String()]
	f.mu.Unlock()
	if unprivProbeErr != nil {
		return discovery.HostProbeResult{}, unprivProbeErr
	}
	if ok {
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

func TestScanProfileICMPPingCRUDDefaultsAndPartialUpdates(t *testing.T) {
	t.Parallel()

	prober := newFakeNetProber()
	prober.rawOK = true
	env := newDiscoveryTestEnv(t, prober)

	// 1. Creating a profile without icmp_ping defaults it to true.
	createDefaultRec := postJSON(t, env.handler, "/api/v1/discovery/profiles", map[string]any{
		"name":        "Default ICMP Profile",
		"cidrs":       []string{"10.0.80.1/32"},
		"ports":       []int{22, 80},
		"concurrency": 16,
		"timeout_ms":  900,
		"cron_expr":   "*/30 * * * *",
	}, env.cookie)
	if createDefaultRec.Code != http.StatusCreated {
		t.Fatalf("create default profile status=%d body=%s", createDefaultRec.Code, createDefaultRec.Body.String())
	}
	var defaultProf discovery.ScanProfile
	if err := json.Unmarshal(createDefaultRec.Body.Bytes(), &defaultProf); err != nil {
		t.Fatalf("decode default profile: %v", err)
	}
	if !defaultProf.ICMPPing {
		t.Fatalf("expected icmp_ping to default to true, got false")
	}
	if defaultProf.ScheduleID == nil || *defaultProf.ScheduleID == "" {
		t.Fatalf("expected schedule_id to be created")
	}

	// Trigger a run so the profile has run history before we update icmp_ping.
	trigRec := postJSON(t, env.handler, "/api/v1/discovery/profiles/"+defaultProf.ID+"/run", nil, env.cookie)
	if trigRec.Code != http.StatusAccepted {
		t.Fatalf("trigger run status=%d body=%s", trigRec.Code, trigRec.Body.String())
	}
	var trigRes discovery.TriggerScanResult
	_ = json.Unmarshal(trigRec.Body.Bytes(), &trigRes)
	waitForJobStatus(t, env.handler, env.cookie, trigRes.JobRun.ID, jobs.StatusSucceeded)

	// 2. Partial PATCH toggling icmp_ping=false preserves other fields, schedule, and run history.
	patchOffRec := patchJSON(t, env.handler, "/api/v1/discovery/profiles/"+defaultProf.ID, map[string]any{
		"icmp_ping": false,
	}, env.cookie)
	if patchOffRec.Code != http.StatusOK {
		t.Fatalf("patch icmp_ping=false status=%d body=%s", patchOffRec.Code, patchOffRec.Body.String())
	}
	var patchedOff discovery.ScanProfile
	if err := json.Unmarshal(patchOffRec.Body.Bytes(), &patchedOff); err != nil {
		t.Fatalf("decode patched profile: %v", err)
	}
	if patchedOff.ICMPPing {
		t.Fatalf("expected icmp_ping=false after patch")
	}
	if patchedOff.Name != "Default ICMP Profile" || patchedOff.Concurrency != 16 || patchedOff.TimeoutMs != 900 || patchedOff.CronExpr != "*/30 * * * *" {
		t.Fatalf("partial patch unexpectedly altered other fields: %+v", patchedOff)
	}
	if patchedOff.ScheduleID == nil || *patchedOff.ScheduleID != *defaultProf.ScheduleID {
		t.Fatalf("expected schedule_id %s to be preserved, got %v", *defaultProf.ScheduleID, patchedOff.ScheduleID)
	}
	if patchedOff.LastRunID == nil || *patchedOff.LastRunID != trigRes.ScanRun.ID {
		t.Fatalf("expected last_run_id %s to be preserved, got %v", trigRes.ScanRun.ID, patchedOff.LastRunID)
	}

	// 3. Partial PATCH on unrelated field does not reset icmp_ping=false.
	patchNameRec := patchJSON(t, env.handler, "/api/v1/discovery/profiles/"+defaultProf.ID, map[string]any{
		"name": "Renamed TCP Profile",
	}, env.cookie)
	if patchNameRec.Code != http.StatusOK {
		t.Fatalf("patch name status=%d body=%s", patchNameRec.Code, patchNameRec.Body.String())
	}
	var patchedName discovery.ScanProfile
	_ = json.Unmarshal(patchNameRec.Body.Bytes(), &patchedName)
	if patchedName.ICMPPing {
		t.Fatalf("expected icmp_ping=false to remain unchanged after renaming")
	}

	// Verify GET single and GET list reflect persisted icmp_ping=false.
	getRec := getRequest(t, env.handler, "/api/v1/discovery/profiles/"+defaultProf.ID, "", env.cookie)
	if getRec.Code != http.StatusOK {
		t.Fatalf("get profile status=%d body=%s", getRec.Code, getRec.Body.String())
	}
	var fetched discovery.ScanProfile
	_ = json.Unmarshal(getRec.Body.Bytes(), &fetched)
	if fetched.ICMPPing {
		t.Fatalf("expected GET profile to return icmp_ping=false")
	}

	listRec := getRequest(t, env.handler, "/api/v1/discovery/profiles", "", env.cookie)
	if listRec.Code != http.StatusOK {
		t.Fatalf("list profiles status=%d body=%s", listRec.Code, listRec.Body.String())
	}
	var listBody struct {
		Profiles []discovery.ScanProfile `json:"profiles"`
	}
	_ = json.Unmarshal(listRec.Body.Bytes(), &listBody)
	if len(listBody.Profiles) != 1 || listBody.Profiles[0].ICMPPing {
		t.Fatalf("expected GET profiles list to return icmp_ping=false, got %+v", listBody.Profiles)
	}

	// 4. Create profile explicitly with icmp_ping=false.
	createOffRec := postJSON(t, env.handler, "/api/v1/discovery/profiles", map[string]any{
		"name":      "TCP Only Profile",
		"cidrs":     []string{"10.0.80.2/32"},
		"ports":     []int{443},
		"icmp_ping": false,
	}, env.cookie)
	if createOffRec.Code != http.StatusCreated {
		t.Fatalf("create icmp_ping=false profile status=%d body=%s", createOffRec.Code, createOffRec.Body.String())
	}
	var createdOff discovery.ScanProfile
	_ = json.Unmarshal(createOffRec.Body.Bytes(), &createdOff)
	if createdOff.ICMPPing {
		t.Fatalf("expected created profile with icmp_ping=false to return false")
	}
}

func TestDiscoveryScanSkipsICMPWhenDisabledAndPreservesICMPWhenEnabled(t *testing.T) {
	t.Parallel()

	prober := newFakeNetProber()
	prober.rawOK = true // Privileged environment where ICMP would normally run.

	webAddr := startLoopbackHTTPListener(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><head><title>Firewalled Host</title></head></html>`))
	}))

	// 10.0.85.10 is a firewalled routed host that drops ICMP (absent from rawHosts and local ARP) but serves HTTP on port 80.
	prober.tcpRoutes["10.0.85.10:80"] = webAddr

	// 10.0.85.11 replies to ICMP and also serves HTTP on port 80.
	prober.rawHosts["10.0.85.11"] = discovery.HostProbeResult{
		Alive:  true,
		Method: "icmp",
		MAC:    "52:54:00:85:00:11",
		RTT:    2 * time.Millisecond,
	}
	prober.tcpRoutes["10.0.85.11:80"] = webAddr

	var dialedMu sync.Mutex
	dialedIPs := make(map[string]int)
	prober.dialHook = func(_ context.Context, ip netip.Addr, _ int) {
		dialedMu.Lock()
		dialedIPs[ip.String()]++
		dialedMu.Unlock()
	}

	env := newDiscoveryTestEnv(t, prober)

	// 1. Profile with icmp_ping=false skips ICMP completely and discovers firewalled host via TCP connect.
	createRec := postJSON(t, env.handler, "/api/v1/discovery/profiles", map[string]any{
		"name":      "Firewalled TCP Profile",
		"cidrs":     []string{"10.0.85.10/32"},
		"ports":     []int{80},
		"icmp_ping": false,
	}, env.cookie)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create profile status=%d body=%s", createRec.Code, createRec.Body.String())
	}
	var profile discovery.ScanProfile
	_ = json.Unmarshal(createRec.Body.Bytes(), &profile)

	trigRec := postJSON(t, env.handler, "/api/v1/discovery/profiles/"+profile.ID+"/run", nil, env.cookie)
	if trigRec.Code != http.StatusAccepted {
		t.Fatalf("trigger scan status=%d body=%s", trigRec.Code, trigRec.Body.String())
	}
	var trigRes discovery.TriggerScanResult
	_ = json.Unmarshal(trigRec.Body.Bytes(), &trigRes)
	waitForJobStatus(t, env.handler, env.cookie, trigRes.JobRun.ID, jobs.StatusSucceeded)

	prober.mu.RLock()
	checkCallsDisabled := prober.checkRawCalls
	probeCallsDisabled := prober.probeRawCalls
	prober.mu.RUnlock()
	if checkCallsDisabled != 0 || probeCallsDisabled != 0 {
		t.Fatalf("expected 0 ICMP capability checks and 0 ICMP probes when icmp_ping=false, got checks=%d probes=%d", checkCallsDisabled, probeCallsDisabled)
	}

	detailRec := getRequest(t, env.handler, "/api/v1/discovery/runs/"+trigRes.ScanRun.ID, "", env.cookie)
	if detailRec.Code != http.StatusOK {
		t.Fatalf("get scan run detail status=%d body=%s", detailRec.Code, detailRec.Body.String())
	}
	var detail discovery.ScanRunDetail
	_ = json.Unmarshal(detailRec.Body.Bytes(), &detail)
	if detail.Run.DiscoveryMode != discovery.DiscoveryModeTCPConnect {
		t.Fatalf("expected discovery_mode=tcp_connect, got %q", detail.Run.DiscoveryMode)
	}
	if detail.Run.DiscoveryModeReason == "" {
		t.Fatalf("expected non-empty informational discovery_mode_reason")
	}
	lowerReason := strings.ToLower(detail.Run.DiscoveryModeReason)
	if strings.Contains(lowerReason, "fallback") || strings.Contains(lowerReason, "fell back") || strings.Contains(lowerReason, "unavailable") || strings.Contains(lowerReason, "eperm") {
		t.Fatalf("expected configured non-warning discovery_mode_reason, got %q", detail.Run.DiscoveryModeReason)
	}
	if len(detail.Findings) != 1 || detail.Findings[0].IPAddress != "10.0.85.10" {
		t.Fatalf("expected 1 finding for 10.0.85.10 via TCP connect, got %+v", detail.Findings)
	}

	// Verify job logs contain no warning level entries for configured TCP connect.
	jobRec := getRequest(t, env.handler, "/api/v1/jobs/"+trigRes.JobRun.ID, "", env.cookie)
	if jobRec.Code != http.StatusOK {
		t.Fatalf("get job detail status=%d body=%s", jobRec.Code, jobRec.Body.String())
	}
	var jobDetail struct {
		Logs []jobs.JobLogEntry `json:"logs"`
	}
	_ = json.Unmarshal(jobRec.Body.Bytes(), &jobDetail)
	for _, entry := range jobDetail.Logs {
		if entry.Level == jobs.LogLevelWarn {
			t.Fatalf("expected no warn logs when icmp_ping=false, found: %+v", entry)
		}
	}

	// 2. Enable icmp_ping=true across both hosts -> ICMP runs and only ICMP-live host (10.0.85.11) is port-scanned.
	patchRec := patchJSON(t, env.handler, "/api/v1/discovery/profiles/"+profile.ID, map[string]any{
		"cidrs":     []string{"10.0.85.10/32", "10.0.85.11/32"},
		"icmp_ping": true,
	}, env.cookie)
	if patchRec.Code != http.StatusOK {
		t.Fatalf("patch profile icmp_ping=true status=%d body=%s", patchRec.Code, patchRec.Body.String())
	}

	dialedMu.Lock()
	dialedIPs = make(map[string]int)
	dialedMu.Unlock()

	trigEnabledRec := postJSON(t, env.handler, "/api/v1/discovery/profiles/"+profile.ID+"/run", nil, env.cookie)
	if trigEnabledRec.Code != http.StatusAccepted {
		t.Fatalf("trigger enabled scan status=%d body=%s", trigEnabledRec.Code, trigEnabledRec.Body.String())
	}
	var trigEnabledRes discovery.TriggerScanResult
	_ = json.Unmarshal(trigEnabledRec.Body.Bytes(), &trigEnabledRes)
	waitForJobStatus(t, env.handler, env.cookie, trigEnabledRes.JobRun.ID, jobs.StatusSucceeded)

	prober.mu.RLock()
	checkCallsEnabled := prober.checkRawCalls
	probeCallsEnabled := prober.probeRawCalls
	prober.mu.RUnlock()
	if checkCallsEnabled == 0 || probeCallsEnabled != 2 {
		t.Fatalf("expected ICMP capability check and 2 ICMP probes when icmp_ping=true, got checks=%d probes=%d", checkCallsEnabled, probeCallsEnabled)
	}

	enabledDetailRec := getRequest(t, env.handler, "/api/v1/discovery/runs/"+trigEnabledRes.ScanRun.ID, "", env.cookie)
	var enabledDetail discovery.ScanRunDetail
	_ = json.Unmarshal(enabledDetailRec.Body.Bytes(), &enabledDetail)
	if enabledDetail.Run.DiscoveryMode != discovery.DiscoveryModeARPICMP {
		t.Fatalf("expected discovery_mode=arp_icmp when icmp_ping=true, got %q", enabledDetail.Run.DiscoveryMode)
	}
	if len(enabledDetail.Findings) != 1 || enabledDetail.Findings[0].IPAddress != "10.0.85.11" {
		t.Fatalf("expected only ICMP-live host 10.0.85.11 to be discovered, got %+v", enabledDetail.Findings)
	}

	dialedMu.Lock()
	dialedFirewalled := dialedIPs["10.0.85.10"]
	dialedLive := dialedIPs["10.0.85.11"]
	dialedMu.Unlock()
	if dialedFirewalled != 0 || dialedLive == 0 {
		t.Fatalf("expected only ICMP-live host to be port-scanned, got 10.0.85.10=%d 10.0.85.11=%d", dialedFirewalled, dialedLive)
	}
}

func TestScanProfilePingOnlyCRUDAndEmptyPortValidation(t *testing.T) {
	t.Parallel()

	prober := newFakeNetProber()
	prober.rawOK = true
	env := newDiscoveryTestEnv(t, prober)

	// 1. Omitted ports still defaults to the curated homelab port set.
	omittedRec := postJSON(t, env.handler, "/api/v1/discovery/profiles", map[string]any{
		"name":  "Default Ports Profile",
		"cidrs": []string{"10.0.90.1/32"},
	}, env.cookie)
	if omittedRec.Code != http.StatusCreated {
		t.Fatalf("create omitted-ports profile status=%d body=%s", omittedRec.Code, omittedRec.Body.String())
	}
	var omittedProf discovery.ScanProfile
	if err := json.Unmarshal(omittedRec.Body.Bytes(), &omittedProf); err != nil {
		t.Fatalf("decode omitted-ports profile: %v", err)
	}
	if len(omittedProf.Ports) != len(discovery.DefaultHomelabPorts) {
		t.Fatalf("expected %d default ports when omitted, got %d (%v)", len(discovery.DefaultHomelabPorts), len(omittedProf.Ports), omittedProf.Ports)
	}

	// 2. Explicit ports: [] with icmp_ping: true persists and returns ports: [] without coalescing to defaults.
	pingOnlyRec := postJSON(t, env.handler, "/api/v1/discovery/profiles", map[string]any{
		"name":      "Ping Only Profile",
		"cidrs":     []string{"10.0.90.2/32"},
		"ports":     []int{},
		"icmp_ping": true,
		"cron_expr": "*/20 * * * *",
	}, env.cookie)
	if pingOnlyRec.Code != http.StatusCreated {
		t.Fatalf("create ping-only profile status=%d body=%s", pingOnlyRec.Code, pingOnlyRec.Body.String())
	}
	var pingOnlyProf discovery.ScanProfile
	if err := json.Unmarshal(pingOnlyRec.Body.Bytes(), &pingOnlyProf); err != nil {
		t.Fatalf("decode ping-only profile: %v", err)
	}
	if !pingOnlyProf.ICMPPing {
		t.Fatalf("expected icmp_ping=true on ping-only profile")
	}
	if len(pingOnlyProf.Ports) != 0 {
		t.Fatalf("expected explicit ports=[] to persist empty, got %v", pingOnlyProf.Ports)
	}

	// Verify GET single also returns ports: [].
	getRec := getRequest(t, env.handler, "/api/v1/discovery/profiles/"+pingOnlyProf.ID, "", env.cookie)
	if getRec.Code != http.StatusOK {
		t.Fatalf("get ping-only profile status=%d body=%s", getRec.Code, getRec.Body.String())
	}
	var fetchedPingOnly discovery.ScanProfile
	_ = json.Unmarshal(getRec.Body.Bytes(), &fetchedPingOnly)
	if len(fetchedPingOnly.Ports) != 0 {
		t.Fatalf("expected GET ping-only profile to return ports=[], got %v", fetchedPingOnly.Ports)
	}

	// 3. Creating with icmp_ping: false and explicit ports: [] returns 422.
	invalidCreateRec := postJSON(t, env.handler, "/api/v1/discovery/profiles", map[string]any{
		"name":      "Nothing Enabled",
		"cidrs":     []string{"10.0.90.3/32"},
		"ports":     []int{},
		"icmp_ping": false,
	}, env.cookie)
	if invalidCreateRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for icmp_ping=false with ports=[], got %d: %s", invalidCreateRec.Code, invalidCreateRec.Body.String())
	}

	// 4. Updating ping-only profile to disable icmp_ping without adding ports returns 422.
	invalidDisableRec := patchJSON(t, env.handler, "/api/v1/discovery/profiles/"+pingOnlyProf.ID, map[string]any{
		"icmp_ping": false,
	}, env.cookie)
	if invalidDisableRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 when disabling icmp_ping on ping-only profile, got %d: %s", invalidDisableRec.Code, invalidDisableRec.Body.String())
	}

	// 5. Updating a TCP-only profile (icmp_ping: false) to clear ports returns 422.
	tcpOnlyRec := postJSON(t, env.handler, "/api/v1/discovery/profiles", map[string]any{
		"name":      "TCP Only",
		"cidrs":     []string{"10.0.90.4/32"},
		"ports":     []int{80, 443},
		"icmp_ping": false,
	}, env.cookie)
	if tcpOnlyRec.Code != http.StatusCreated {
		t.Fatalf("create tcp-only profile status=%d body=%s", tcpOnlyRec.Code, tcpOnlyRec.Body.String())
	}
	var tcpOnlyProf discovery.ScanProfile
	_ = json.Unmarshal(tcpOnlyRec.Body.Bytes(), &tcpOnlyProf)

	invalidClearRec := patchJSON(t, env.handler, "/api/v1/discovery/profiles/"+tcpOnlyProf.ID, map[string]any{
		"ports": []int{},
	}, env.cookie)
	if invalidClearRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 when clearing ports on icmp_ping=false profile, got %d: %s", invalidClearRec.Code, invalidClearRec.Body.String())
	}

	// 6. Trigger a run on omittedProf (with cron_expr added) then clear ports to [] and restore ports,
	// verifying schedule_id and last_run_id are preserved.
	schedPatchRec := patchJSON(t, env.handler, "/api/v1/discovery/profiles/"+omittedProf.ID, map[string]any{
		"cron_expr": "*/30 * * * *",
	}, env.cookie)
	if schedPatchRec.Code != http.StatusOK {
		t.Fatalf("patch schedule status=%d body=%s", schedPatchRec.Code, schedPatchRec.Body.String())
	}
	var withSched discovery.ScanProfile
	_ = json.Unmarshal(schedPatchRec.Body.Bytes(), &withSched)
	if withSched.ScheduleID == nil || *withSched.ScheduleID == "" {
		t.Fatalf("expected schedule_id to be created")
	}

	trigRec := postJSON(t, env.handler, "/api/v1/discovery/profiles/"+omittedProf.ID+"/run", nil, env.cookie)
	if trigRec.Code != http.StatusAccepted {
		t.Fatalf("trigger run status=%d body=%s", trigRec.Code, trigRec.Body.String())
	}
	var trigRes discovery.TriggerScanResult
	_ = json.Unmarshal(trigRec.Body.Bytes(), &trigRes)
	waitForJobStatus(t, env.handler, env.cookie, trigRes.JobRun.ID, jobs.StatusSucceeded)

	// Clear ports to [] while icmp_ping is true.
	clearPortsRec := patchJSON(t, env.handler, "/api/v1/discovery/profiles/"+omittedProf.ID, map[string]any{
		"ports": []int{},
	}, env.cookie)
	if clearPortsRec.Code != http.StatusOK {
		t.Fatalf("clear ports status=%d body=%s", clearPortsRec.Code, clearPortsRec.Body.String())
	}
	var cleared discovery.ScanProfile
	_ = json.Unmarshal(clearPortsRec.Body.Bytes(), &cleared)
	if len(cleared.Ports) != 0 {
		t.Fatalf("expected ports=[] after clearing, got %v", cleared.Ports)
	}
	if cleared.ScheduleID == nil || *cleared.ScheduleID != *withSched.ScheduleID {
		t.Fatalf("expected schedule_id preserved after clearing ports, got %v", cleared.ScheduleID)
	}
	if cleared.LastRunID == nil || *cleared.LastRunID != trigRes.ScanRun.ID {
		t.Fatalf("expected last_run_id preserved after clearing ports, got %v", cleared.LastRunID)
	}

	// Restore ports on the same profile.
	restorePortsRec := patchJSON(t, env.handler, "/api/v1/discovery/profiles/"+omittedProf.ID, map[string]any{
		"ports": []int{22, 443},
	}, env.cookie)
	if restorePortsRec.Code != http.StatusOK {
		t.Fatalf("restore ports status=%d body=%s", restorePortsRec.Code, restorePortsRec.Body.String())
	}
	var restored discovery.ScanProfile
	_ = json.Unmarshal(restorePortsRec.Body.Bytes(), &restored)
	if len(restored.Ports) != 2 || restored.Ports[0] != 22 || restored.Ports[1] != 443 {
		t.Fatalf("expected restored ports [22 443], got %v", restored.Ports)
	}
	if restored.ScheduleID == nil || *restored.ScheduleID != *withSched.ScheduleID {
		t.Fatalf("expected schedule_id preserved after restoring ports, got %v", restored.ScheduleID)
	}
	if restored.LastRunID == nil || *restored.LastRunID != trigRes.ScanRun.ID {
		t.Fatalf("expected last_run_id preserved after restoring ports, got %v", restored.LastRunID)
	}
}

func TestDiscoveryPingOnlyScanSkipsTCPProbesAndEnrichesHosts(t *testing.T) {
	t.Parallel()

	prober := newFakeNetProber()
	prober.rawOK = true
	prober.rawHosts["10.0.91.10"] = discovery.HostProbeResult{
		Alive:  true,
		Method: "icmp",
		RTT:    3 * time.Millisecond,
	}
	prober.macs["10.0.91.10"] = "aa:bb:cc:91:00:10"
	prober.rdns["10.0.91.10"] = []string{"printer-01.homelab.local"}
	prober.mdns["10.0.91.10"] = "printer-01.local"

	var dialedMu sync.Mutex
	dialCount := 0
	prober.dialHook = func(_ context.Context, _ netip.Addr, _ int) {
		dialedMu.Lock()
		dialCount++
		dialedMu.Unlock()
	}

	env := newDiscoveryTestEnv(t, prober)

	createRec := postJSON(t, env.handler, "/api/v1/discovery/profiles", map[string]any{
		"name":      "Ping Only Enrichment",
		"cidrs":     []string{"10.0.91.10/32", "10.0.91.11/32"},
		"ports":     []int{},
		"icmp_ping": true,
	}, env.cookie)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create ping-only profile status=%d body=%s", createRec.Code, createRec.Body.String())
	}
	var profile discovery.ScanProfile
	_ = json.Unmarshal(createRec.Body.Bytes(), &profile)

	trigRec := postJSON(t, env.handler, "/api/v1/discovery/profiles/"+profile.ID+"/run", nil, env.cookie)
	if trigRec.Code != http.StatusAccepted {
		t.Fatalf("trigger ping-only scan status=%d body=%s", trigRec.Code, trigRec.Body.String())
	}
	var trigRes discovery.TriggerScanResult
	_ = json.Unmarshal(trigRec.Body.Bytes(), &trigRes)
	if len(trigRes.ScanRun.Ports) != 0 {
		t.Fatalf("expected queued scan run ports=[], got %v", trigRes.ScanRun.Ports)
	}

	waitForJobStatus(t, env.handler, env.cookie, trigRes.JobRun.ID, jobs.StatusSucceeded)

	dialedMu.Lock()
	totalDials := dialCount
	dialedMu.Unlock()
	if totalDials != 0 {
		t.Fatalf("expected 0 TCP port probes in ping-only scan, got %d", totalDials)
	}

	detailRec := getRequest(t, env.handler, "/api/v1/discovery/runs/"+trigRes.ScanRun.ID, "", env.cookie)
	if detailRec.Code != http.StatusOK {
		t.Fatalf("get scan run detail status=%d body=%s", detailRec.Code, detailRec.Body.String())
	}
	var detail discovery.ScanRunDetail
	_ = json.Unmarshal(detailRec.Body.Bytes(), &detail)

	if detail.Run.Status != jobs.StatusSucceeded {
		t.Fatalf("expected run status succeeded, got %q", detail.Run.Status)
	}
	if len(detail.Run.Ports) != 0 || detail.Run.PortsTotal != 0 || detail.Run.PortsChecked != 0 || detail.Run.OpenPorts != 0 {
		t.Fatalf("expected zero ports in ping-only run, got ports=%v total=%d checked=%d open=%d",
			detail.Run.Ports, detail.Run.PortsTotal, detail.Run.PortsChecked, detail.Run.OpenPorts)
	}
	if detail.Run.HostsTotal != 2 || detail.Run.LiveHosts != 1 || detail.Run.FindingsCount != 1 {
		t.Fatalf("expected 1 live host out of 2, got total=%d live=%d findings=%d",
			detail.Run.HostsTotal, detail.Run.LiveHosts, detail.Run.FindingsCount)
	}
	if len(detail.Findings) != 1 {
		t.Fatalf("expected 1 finding, got %+v", detail.Findings)
	}
	f := detail.Findings[0]
	if f.IPAddress != "10.0.91.10" {
		t.Fatalf("expected finding IP 10.0.91.10, got %q", f.IPAddress)
	}
	if len(f.OpenPorts) != 0 {
		t.Fatalf("expected 0 open ports, got %+v", f.OpenPorts)
	}
	if f.MACAddress != "aa:bb:cc:91:00:10" {
		t.Fatalf("expected enriched MAC aa:bb:cc:91:00:10, got %q", f.MACAddress)
	}
	if f.ReverseDNS != "printer-01.homelab.local" {
		t.Fatalf("expected enriched reverse DNS printer-01.homelab.local, got %q", f.ReverseDNS)
	}
	if f.MDNSHostname != "printer-01.local" {
		t.Fatalf("expected enriched mDNS printer-01.local, got %q", f.MDNSHostname)
	}
	if !containsString(f.Hostnames, "printer-01.homelab.local") || !containsString(f.Hostnames, "printer-01.local") {
		t.Fatalf("expected hostnames to include rDNS and mDNS, got %v", f.Hostnames)
	}
}

func TestDiscoveryPingOnlyScanFailsWhenICMPUnavailable(t *testing.T) {
	t.Parallel()

	// 1. ICMP unavailable at capability check -> scan run fails with clear permission error.
	prober := newFakeNetProber()
	prober.rawOK = false
	env := newDiscoveryTestEnv(t, prober)

	createRec := postJSON(t, env.handler, "/api/v1/discovery/profiles", map[string]any{
		"name":      "Ping Only No ICMP",
		"cidrs":     []string{"10.0.92.10/32"},
		"ports":     []int{},
		"icmp_ping": true,
	}, env.cookie)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create profile status=%d body=%s", createRec.Code, createRec.Body.String())
	}
	var profile discovery.ScanProfile
	_ = json.Unmarshal(createRec.Body.Bytes(), &profile)

	trigRec := postJSON(t, env.handler, "/api/v1/discovery/profiles/"+profile.ID+"/run", nil, env.cookie)
	if trigRec.Code != http.StatusAccepted {
		t.Fatalf("trigger scan status=%d body=%s", trigRec.Code, trigRec.Body.String())
	}
	var trigRes discovery.TriggerScanResult
	_ = json.Unmarshal(trigRec.Body.Bytes(), &trigRes)

	waitForJobStatus(t, env.handler, env.cookie, trigRes.JobRun.ID, jobs.StatusFailed)

	detailRec := getRequest(t, env.handler, "/api/v1/discovery/runs/"+trigRes.ScanRun.ID, "", env.cookie)
	if detailRec.Code != http.StatusOK {
		t.Fatalf("get scan run detail status=%d body=%s", detailRec.Code, detailRec.Body.String())
	}
	var detail discovery.ScanRunDetail
	_ = json.Unmarshal(detailRec.Body.Bytes(), &detail)

	if detail.Run.Status != jobs.StatusFailed {
		t.Fatalf("expected failed scan run when ICMP unavailable for ping-only scan, got %q", detail.Run.Status)
	}
	lowerErr := strings.ToLower(detail.Run.ErrorMessage)
	if !strings.Contains(lowerErr, "icmp") || !strings.Contains(lowerErr, "tcp port") {
		t.Fatalf("expected error message explaining how to enable ICMP or add TCP ports, got %q", detail.Run.ErrorMessage)
	}

	// 2. ICMP probe returns ErrPermissionDenied mid-scan -> ping-only scan run also fails cleanly.
	prober.mu.Lock()
	prober.rawOK = true
	prober.rawProbeErr = discovery.ErrPermissionDenied
	prober.mu.Unlock()

	trigMidRec := postJSON(t, env.handler, "/api/v1/discovery/profiles/"+profile.ID+"/run", nil, env.cookie)
	if trigMidRec.Code != http.StatusAccepted {
		t.Fatalf("trigger mid-scan EPERM status=%d body=%s", trigMidRec.Code, trigMidRec.Body.String())
	}
	var trigMidRes discovery.TriggerScanResult
	_ = json.Unmarshal(trigMidRec.Body.Bytes(), &trigMidRes)

	waitForJobStatus(t, env.handler, env.cookie, trigMidRes.JobRun.ID, jobs.StatusFailed)

	midDetailRec := getRequest(t, env.handler, "/api/v1/discovery/runs/"+trigMidRes.ScanRun.ID, "", env.cookie)
	var midDetail discovery.ScanRunDetail
	_ = json.Unmarshal(midDetailRec.Body.Bytes(), &midDetail)
	if midDetail.Run.Status != jobs.StatusFailed {
		t.Fatalf("expected failed scan run on mid-scan ICMP EPERM, got %q", midDetail.Run.Status)
	}
	lowerMidErr := strings.ToLower(midDetail.Run.ErrorMessage)
	if !strings.Contains(lowerMidErr, "icmp") || !strings.Contains(lowerMidErr, "tcp port") {
		t.Fatalf("expected mid-scan error message explaining how to enable ICMP or add TCP ports, got %q", midDetail.Run.ErrorMessage)
	}
}

func TestDiscoveryUnprivilegedDatagramICMPIPv4AndIPv6(t *testing.T) {
	t.Parallel()

	prober := newFakeNetProber()
	prober.rawOK = false
	prober.unprivIPv4OK = true
	prober.unprivIPv6OK = true
	prober.unprivHosts["10.0.93.10"] = discovery.HostProbeResult{
		Alive:  true,
		Method: discovery.DiscoveryModeICMP,
		RTT:    2 * time.Millisecond,
	}
	prober.unprivHosts["fd00:93::10"] = discovery.HostProbeResult{
		Alive:  true,
		Method: discovery.DiscoveryModeICMP,
		RTT:    4 * time.Millisecond,
	}
	prober.macs["10.0.93.10"] = "aa:bb:cc:93:00:10"

	caddyAddr := startLoopbackHTTPListener(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Server", "Caddy")
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><head><title>Caddy</title></head><body>ok</body></html>`))
	}))
	prober.tcpRoutes["10.0.93.10:80"] = caddyAddr
	prober.tcpRoutes["fd00:93::10:80"] = caddyAddr

	var dialedMu sync.Mutex
	dialedIPs := make(map[string]int)
	prober.dialHook = func(_ context.Context, ip netip.Addr, _ int) {
		dialedMu.Lock()
		dialedIPs[ip.String()]++
		dialedMu.Unlock()
	}

	env := newDiscoveryTestEnv(t, prober)

	createRec := postJSON(t, env.handler, "/api/v1/discovery/profiles", map[string]any{
		"name":      "Unprivileged Dual-Stack ICMP",
		"cidrs":     []string{"10.0.93.10/32", "10.0.93.11/32", "fd00:93::10/128", "fd00:93::11/128"},
		"ports":     []int{80},
		"icmp_ping": true,
	}, env.cookie)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create profile status=%d body=%s", createRec.Code, createRec.Body.String())
	}
	var profile discovery.ScanProfile
	_ = json.Unmarshal(createRec.Body.Bytes(), &profile)

	trigRec := postJSON(t, env.handler, "/api/v1/discovery/profiles/"+profile.ID+"/run", nil, env.cookie)
	if trigRec.Code != http.StatusAccepted {
		t.Fatalf("trigger scan status=%d body=%s", trigRec.Code, trigRec.Body.String())
	}
	var trigRes discovery.TriggerScanResult
	_ = json.Unmarshal(trigRec.Body.Bytes(), &trigRes)

	waitForJobStatus(t, env.handler, env.cookie, trigRes.JobRun.ID, jobs.StatusSucceeded)

	prober.mu.RLock()
	order := append([]string(nil), prober.checkOrder...)
	prober.mu.RUnlock()
	if len(order) < 2 || order[0] != "raw" || order[1] != "unprivileged" {
		t.Fatalf("expected capability check order [raw, unprivileged], got %v", order)
	}

	dialedMu.Lock()
	deadV4Dials := dialedIPs["10.0.93.11"]
	deadV6Dials := dialedIPs["fd00:93::11"]
	liveV4Dials := dialedIPs["10.0.93.10"]
	liveV6Dials := dialedIPs["fd00:93::10"]
	dialedMu.Unlock()
	if deadV4Dials != 0 || deadV6Dials != 0 {
		t.Fatalf("expected dead hosts not to be port-scanned, got v4=%d v6=%d", deadV4Dials, deadV6Dials)
	}
	if liveV4Dials == 0 || liveV6Dials == 0 {
		t.Fatalf("expected both live IPv4 and IPv6 hosts to be port-scanned, got v4=%d v6=%d", liveV4Dials, liveV6Dials)
	}

	detailRec := getRequest(t, env.handler, "/api/v1/discovery/runs/"+trigRes.ScanRun.ID, "", env.cookie)
	if detailRec.Code != http.StatusOK {
		t.Fatalf("get scan run detail status=%d body=%s", detailRec.Code, detailRec.Body.String())
	}
	var detail discovery.ScanRunDetail
	_ = json.Unmarshal(detailRec.Body.Bytes(), &detail)

	if detail.Run.DiscoveryMode != discovery.DiscoveryModeICMP {
		t.Fatalf("expected discovery_mode=icmp for unprivileged SOCK_DGRAM ICMP, got %q (reason=%q)", detail.Run.DiscoveryMode, detail.Run.DiscoveryModeReason)
	}
	if detail.Run.HostsTotal != 4 || detail.Run.LiveHosts != 2 || detail.Run.FindingsCount != 2 {
		t.Fatalf("expected 2 live hosts out of 4, got %+v", detail.Run)
	}

	byIP := make(map[string]discovery.ScanFinding, len(detail.Findings))
	for _, f := range detail.Findings {
		byIP[f.IPAddress] = f
	}
	v4, ok := byIP["10.0.93.10"]
	if !ok {
		t.Fatalf("missing IPv4 finding 10.0.93.10")
	}
	if v4.MACAddress != "aa:bb:cc:93:00:10" || v4.DiscoveryMethod != discovery.DiscoveryModeARPICMP {
		t.Fatalf("expected IPv4 finding MAC enriched with discovery_method=arp_icmp, got mac=%q method=%q", v4.MACAddress, v4.DiscoveryMethod)
	}
	assertPortApp(t, v4, 80, "caddy")

	v6, ok := byIP["fd00:93::10"]
	if !ok {
		t.Fatalf("missing IPv6 finding fd00:93::10")
	}
	if v6.DiscoveryMethod != discovery.DiscoveryModeICMP {
		t.Fatalf("expected IPv6 finding discovery_method=icmp, got %q", v6.DiscoveryMethod)
	}
	assertPortApp(t, v6, 80, "caddy")
}

func TestDiscoveryARPFallbackOnICMPTimeoutInRawAndUnprivilegedModes(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name     string
		rawOK    bool
		unprivOK bool
		wantMode string
	}{
		{name: "privileged_raw", rawOK: true, unprivOK: false, wantMode: discovery.DiscoveryModeARPICMP},
		{name: "unprivileged_dgram", rawOK: false, unprivOK: true, wantMode: discovery.DiscoveryModeICMP},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			prober := newFakeNetProber()
			prober.rawOK = tc.rawOK
			prober.unprivIPv4OK = tc.unprivOK

			replyRes := discovery.HostProbeResult{
				Alive:  true,
				Method: discovery.DiscoveryModeICMP,
				RTT:    2 * time.Millisecond,
			}
			if tc.rawOK {
				prober.rawHosts["10.0.94.10"] = replyRes
			} else {
				prober.unprivHosts["10.0.94.10"] = replyRes
			}
			// Both 10.0.94.10 (replied to ICMP) and 10.0.94.11 (ICMP timeout) exist in local ARP cache.
			// 10.0.94.12 is absent from both ICMP and ARP.
			prober.macs["10.0.94.10"] = "aa:bb:cc:94:00:10"
			prober.macs["10.0.94.11"] = "aa:bb:cc:94:00:11"

			env := newDiscoveryTestEnv(t, prober)

			createRec := postJSON(t, env.handler, "/api/v1/discovery/profiles", map[string]any{
				"name":      "ARP Fallback " + tc.name,
				"cidrs":     []string{"10.0.94.10/32", "10.0.94.11/32", "10.0.94.12/32"},
				"ports":     []int{},
				"icmp_ping": true,
			}, env.cookie)
			if createRec.Code != http.StatusCreated {
				t.Fatalf("create profile status=%d body=%s", createRec.Code, createRec.Body.String())
			}
			var profile discovery.ScanProfile
			_ = json.Unmarshal(createRec.Body.Bytes(), &profile)

			trigRec := postJSON(t, env.handler, "/api/v1/discovery/profiles/"+profile.ID+"/run", nil, env.cookie)
			if trigRec.Code != http.StatusAccepted {
				t.Fatalf("trigger scan status=%d body=%s", trigRec.Code, trigRec.Body.String())
			}
			var trigRes discovery.TriggerScanResult
			_ = json.Unmarshal(trigRec.Body.Bytes(), &trigRes)
			waitForJobStatus(t, env.handler, env.cookie, trigRes.JobRun.ID, jobs.StatusSucceeded)

			detailRec := getRequest(t, env.handler, "/api/v1/discovery/runs/"+trigRes.ScanRun.ID, "", env.cookie)
			var detail discovery.ScanRunDetail
			_ = json.Unmarshal(detailRec.Body.Bytes(), &detail)

			if detail.Run.DiscoveryMode != tc.wantMode {
				t.Fatalf("expected discovery_mode=%q, got %q", tc.wantMode, detail.Run.DiscoveryMode)
			}
			if detail.Run.LiveHosts != 2 || len(detail.Findings) != 2 {
				t.Fatalf("expected 2 live hosts (ICMP+ARP and ARP-only), got %+v", detail.Findings)
			}

			byIP := make(map[string]discovery.ScanFinding, len(detail.Findings))
			for _, f := range detail.Findings {
				byIP[f.IPAddress] = f
			}

			fReply, ok := byIP["10.0.94.10"]
			if !ok {
				t.Fatalf("missing finding for ICMP+ARP host 10.0.94.10")
			}
			if fReply.DiscoveryMethod != discovery.DiscoveryModeARPICMP || fReply.MACAddress != "aa:bb:cc:94:00:10" {
				t.Fatalf("expected arp_icmp + MAC for 10.0.94.10, got method=%q mac=%q", fReply.DiscoveryMethod, fReply.MACAddress)
			}

			fARP, ok := byIP["10.0.94.11"]
			if !ok {
				t.Fatalf("missing finding for ARP-fallback host 10.0.94.11")
			}
			if fARP.DiscoveryMethod != discovery.DiscoveryModeARP || fARP.MACAddress != "aa:bb:cc:94:00:11" {
				t.Fatalf("expected arp + MAC for 10.0.94.11 on ICMP timeout, got method=%q mac=%q", fARP.DiscoveryMethod, fARP.MACAddress)
			}
		})
	}
}

func TestDiscoveryPrivilegedRawIPv4WithUnprivilegedICMPv6AndTCPFallback(t *testing.T) {
	t.Parallel()

	caddyAddr := startLoopbackHTTPListener(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Server", "Caddy")
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><head><title>Caddy</title></head><body>ok</body></html>`))
	}))

	// 1. Raw IPv4 ICMP selected + unprivileged ICMPv6 available -> IPv6 probed via ICMPv6 and only live IPv6 host is port-scanned.
	t.Run("raw_ipv4_plus_unpriv_icmpv6", func(t *testing.T) {
		t.Parallel()

		prober := newFakeNetProber()
		prober.rawOK = true
		prober.unprivIPv6OK = true
		prober.rawHosts["10.0.95.10"] = discovery.HostProbeResult{
			Alive:  true,
			Method: discovery.DiscoveryModeARPICMP,
			MAC:    "aa:bb:cc:95:00:10",
			RTT:    1 * time.Millisecond,
		}
		prober.unprivHosts["fd00:95::10"] = discovery.HostProbeResult{
			Alive:  true,
			Method: discovery.DiscoveryModeICMP,
			RTT:    3 * time.Millisecond,
		}
		prober.tcpRoutes["fd00:95::10:80"] = caddyAddr

		var dialedMu sync.Mutex
		dialedIPs := make(map[string]int)
		prober.dialHook = func(_ context.Context, ip netip.Addr, _ int) {
			dialedMu.Lock()
			dialedIPs[ip.String()]++
			dialedMu.Unlock()
		}

		env := newDiscoveryTestEnv(t, prober)

		createRec := postJSON(t, env.handler, "/api/v1/discovery/profiles", map[string]any{
			"name":      "Mixed Raw IPv4 and ICMPv6",
			"cidrs":     []string{"10.0.95.10/32", "fd00:95::10/128", "fd00:95::11/128"},
			"ports":     []int{80},
			"icmp_ping": true,
		}, env.cookie)
		if createRec.Code != http.StatusCreated {
			t.Fatalf("create profile status=%d body=%s", createRec.Code, createRec.Body.String())
		}
		var profile discovery.ScanProfile
		_ = json.Unmarshal(createRec.Body.Bytes(), &profile)

		trigRec := postJSON(t, env.handler, "/api/v1/discovery/profiles/"+profile.ID+"/run", nil, env.cookie)
		var trigRes discovery.TriggerScanResult
		_ = json.Unmarshal(trigRec.Body.Bytes(), &trigRes)
		waitForJobStatus(t, env.handler, env.cookie, trigRes.JobRun.ID, jobs.StatusSucceeded)

		dialedMu.Lock()
		deadV6Dials := dialedIPs["fd00:95::11"]
		liveV6Dials := dialedIPs["fd00:95::10"]
		dialedMu.Unlock()
		if deadV6Dials != 0 {
			t.Fatalf("expected dead IPv6 host not to be port-scanned, got %d dials", deadV6Dials)
		}
		if liveV6Dials == 0 {
			t.Fatalf("expected live ICMPv6 host fd00:95::10 to be port-scanned")
		}

		detailRec := getRequest(t, env.handler, "/api/v1/discovery/runs/"+trigRes.ScanRun.ID, "", env.cookie)
		var detail discovery.ScanRunDetail
		_ = json.Unmarshal(detailRec.Body.Bytes(), &detail)

		if detail.Run.DiscoveryMode != discovery.DiscoveryModeARPICMP {
			t.Fatalf("expected discovery_mode=arp_icmp, got %q", detail.Run.DiscoveryMode)
		}
		if len(detail.Findings) != 2 {
			t.Fatalf("expected 2 findings (IPv4 + IPv6), got %+v", detail.Findings)
		}
		byIP := make(map[string]discovery.ScanFinding, len(detail.Findings))
		for _, f := range detail.Findings {
			byIP[f.IPAddress] = f
		}
		v6, ok := byIP["fd00:95::10"]
		if !ok {
			t.Fatalf("missing IPv6 finding fd00:95::10")
		}
		if v6.DiscoveryMethod != discovery.DiscoveryModeICMP {
			t.Fatalf("expected IPv6 discovery_method=icmp, got %q", v6.DiscoveryMethod)
		}
		assertPortApp(t, v6, 80, "caddy")
	})

	// 2. Raw IPv4 ICMP selected + unprivileged ICMPv6 unavailable -> IPv6 falls back to TCP connect when ports configured.
	t.Run("raw_ipv4_ipv6_tcp_fallback", func(t *testing.T) {
		t.Parallel()

		prober := newFakeNetProber()
		prober.rawOK = true
		prober.unprivIPv6OK = false
		prober.rawHosts["10.0.95.10"] = discovery.HostProbeResult{
			Alive:  true,
			Method: discovery.DiscoveryModeARPICMP,
			MAC:    "aa:bb:cc:95:00:10",
			RTT:    1 * time.Millisecond,
		}
		prober.tcpRoutes["fd00:95::10:80"] = caddyAddr

		env := newDiscoveryTestEnv(t, prober)

		createRec := postJSON(t, env.handler, "/api/v1/discovery/profiles", map[string]any{
			"name":      "Mixed Raw IPv4 and IPv6 TCP Fallback",
			"cidrs":     []string{"10.0.95.10/32", "fd00:95::10/128"},
			"ports":     []int{80},
			"icmp_ping": true,
		}, env.cookie)
		if createRec.Code != http.StatusCreated {
			t.Fatalf("create profile status=%d body=%s", createRec.Code, createRec.Body.String())
		}
		var profile discovery.ScanProfile
		_ = json.Unmarshal(createRec.Body.Bytes(), &profile)

		trigRec := postJSON(t, env.handler, "/api/v1/discovery/profiles/"+profile.ID+"/run", nil, env.cookie)
		var trigRes discovery.TriggerScanResult
		_ = json.Unmarshal(trigRec.Body.Bytes(), &trigRes)
		waitForJobStatus(t, env.handler, env.cookie, trigRes.JobRun.ID, jobs.StatusSucceeded)

		detailRec := getRequest(t, env.handler, "/api/v1/discovery/runs/"+trigRes.ScanRun.ID, "", env.cookie)
		var detail discovery.ScanRunDetail
		_ = json.Unmarshal(detailRec.Body.Bytes(), &detail)

		byIP := make(map[string]discovery.ScanFinding, len(detail.Findings))
		for _, f := range detail.Findings {
			byIP[f.IPAddress] = f
		}
		v6, ok := byIP["fd00:95::10"]
		if !ok {
			t.Fatalf("missing IPv6 TCP fallback finding fd00:95::10")
		}
		if v6.DiscoveryMethod != discovery.DiscoveryModeTCPConnect {
			t.Fatalf("expected IPv6 discovery_method=tcp_connect on ICMPv6 unavailable, got %q", v6.DiscoveryMethod)
		}
		assertPortApp(t, v6, 80, "caddy")
	})
}

func TestDiscoveryDualICMPUnavailableFallbackAndPingOnlyFailure(t *testing.T) {
	t.Parallel()

	webAddr := startLoopbackHTTPListener(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Server", "Caddy")
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><head><title>Caddy</title></head><body>ok</body></html>`))
	}))

	// 1. Both raw and unprivileged ICMP unavailable at capability check with TCP ports configured -> warn + tcp_connect fallback.
	prober := newFakeNetProber()
	prober.rawOK = false
	prober.unprivIPv4OK = false
	prober.unprivIPv6OK = false
	prober.tcpRoutes["10.0.96.10:80"] = webAddr

	env := newDiscoveryTestEnv(t, prober)

	createRec := postJSON(t, env.handler, "/api/v1/discovery/profiles", map[string]any{
		"name":      "Dual Unavailable With Ports",
		"cidrs":     []string{"10.0.96.10/32"},
		"ports":     []int{80},
		"icmp_ping": true,
	}, env.cookie)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create profile status=%d body=%s", createRec.Code, createRec.Body.String())
	}
	var profile discovery.ScanProfile
	_ = json.Unmarshal(createRec.Body.Bytes(), &profile)

	trigRec := postJSON(t, env.handler, "/api/v1/discovery/profiles/"+profile.ID+"/run", nil, env.cookie)
	var trigRes discovery.TriggerScanResult
	_ = json.Unmarshal(trigRec.Body.Bytes(), &trigRes)
	waitForJobStatus(t, env.handler, env.cookie, trigRes.JobRun.ID, jobs.StatusSucceeded)

	prober.mu.RLock()
	order := append([]string(nil), prober.checkOrder...)
	prober.mu.RUnlock()
	if len(order) < 2 || order[0] != "raw" || order[1] != "unprivileged" {
		t.Fatalf("expected capability check order [raw, unprivileged], got %v", order)
	}

	detailRec := getRequest(t, env.handler, "/api/v1/discovery/runs/"+trigRes.ScanRun.ID, "", env.cookie)
	var detail discovery.ScanRunDetail
	_ = json.Unmarshal(detailRec.Body.Bytes(), &detail)
	if detail.Run.DiscoveryMode != discovery.DiscoveryModeTCPConnect {
		t.Fatalf("expected discovery_mode=tcp_connect, got %q", detail.Run.DiscoveryMode)
	}
	lowerReason := strings.ToLower(detail.Run.DiscoveryModeReason)
	if !strings.Contains(lowerReason, "unavailable") || !strings.Contains(lowerReason, "falling back") {
		t.Fatalf("expected permission-fallback discovery_mode_reason, got %q", detail.Run.DiscoveryModeReason)
	}
	if len(detail.Findings) != 1 || detail.Findings[0].IPAddress != "10.0.96.10" {
		t.Fatalf("expected host 10.0.96.10 discovered via tcp_connect fallback, got %+v", detail.Findings)
	}

	jobRec := getRequest(t, env.handler, "/api/v1/jobs/"+trigRes.JobRun.ID, "", env.cookie)
	var jobDetail struct {
		Logs []jobs.JobLogEntry `json:"logs"`
	}
	_ = json.Unmarshal(jobRec.Body.Bytes(), &jobDetail)
	sawWarn := false
	for _, entry := range jobDetail.Logs {
		if entry.Level == jobs.LogLevelWarn {
			sawWarn = true
			break
		}
	}
	if !sawWarn {
		t.Fatalf("expected a warning progress log when both raw and unprivileged ICMP are unavailable, got logs: %+v", jobDetail.Logs)
	}

	// 2. Unprivileged ICMP returns ErrPermissionDenied mid-scan with TCP ports configured -> warn + tcp_connect fallback.
	prober.mu.Lock()
	prober.unprivIPv4OK = true
	prober.unprivProbeErr = discovery.ErrPermissionDenied
	prober.mu.Unlock()

	trigMidRec := postJSON(t, env.handler, "/api/v1/discovery/profiles/"+profile.ID+"/run", nil, env.cookie)
	var trigMidRes discovery.TriggerScanResult
	_ = json.Unmarshal(trigMidRec.Body.Bytes(), &trigMidRes)
	waitForJobStatus(t, env.handler, env.cookie, trigMidRes.JobRun.ID, jobs.StatusSucceeded)

	midDetailRec := getRequest(t, env.handler, "/api/v1/discovery/runs/"+trigMidRes.ScanRun.ID, "", env.cookie)
	var midDetail discovery.ScanRunDetail
	_ = json.Unmarshal(midDetailRec.Body.Bytes(), &midDetail)
	if midDetail.Run.DiscoveryMode != discovery.DiscoveryModeTCPConnect || len(midDetail.Findings) != 1 {
		t.Fatalf("expected mid-scan unprivileged EPERM fallback to tcp_connect with 1 finding, got mode=%q findings=%d", midDetail.Run.DiscoveryMode, len(midDetail.Findings))
	}

	// 3. Unprivileged ICMP returns ErrPermissionDenied mid-scan on ping-only profile (no ports) -> fails with clear permission error.
	pingOnlyRec := postJSON(t, env.handler, "/api/v1/discovery/profiles", map[string]any{
		"name":      "Ping Only Unpriv Mid-Scan EPERM",
		"cidrs":     []string{"10.0.96.10/32"},
		"ports":     []int{},
		"icmp_ping": true,
	}, env.cookie)
	if pingOnlyRec.Code != http.StatusCreated {
		t.Fatalf("create ping-only profile status=%d body=%s", pingOnlyRec.Code, pingOnlyRec.Body.String())
	}
	var pingOnlyProf discovery.ScanProfile
	_ = json.Unmarshal(pingOnlyRec.Body.Bytes(), &pingOnlyProf)

	trigPingRec := postJSON(t, env.handler, "/api/v1/discovery/profiles/"+pingOnlyProf.ID+"/run", nil, env.cookie)
	var trigPingRes discovery.TriggerScanResult
	_ = json.Unmarshal(trigPingRec.Body.Bytes(), &trigPingRes)
	waitForJobStatus(t, env.handler, env.cookie, trigPingRes.JobRun.ID, jobs.StatusFailed)

	pingDetailRec := getRequest(t, env.handler, "/api/v1/discovery/runs/"+trigPingRes.ScanRun.ID, "", env.cookie)
	var pingDetail discovery.ScanRunDetail
	_ = json.Unmarshal(pingDetailRec.Body.Bytes(), &pingDetail)
	lowerErr := strings.ToLower(pingDetail.Run.ErrorMessage)
	if !strings.Contains(lowerErr, "icmp") || !strings.Contains(lowerErr, "tcp port") {
		t.Fatalf("expected clear permission error on ping-only mid-scan EPERM, got %q", pingDetail.Run.ErrorMessage)
	}
}

func TestDiscoveryProviderDescriptorReflectsConfigurableUnprivilegedICMP(t *testing.T) {
	t.Parallel()

	env := newDiscoveryTestEnv(t, nil)

	rec := getRequest(t, env.handler, "/api/v1/discovery/providers", "", env.cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("list providers status=%d body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Providers []discovery.ScanProviderDescriptor `json:"providers"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode providers: %v", err)
	}

	var active *discovery.ScanProviderDescriptor
	for i := range resp.Providers {
		if resp.Providers[i].Type == discovery.ProviderTypePureGoActive {
			active = &resp.Providers[i]
			break
		}
	}
	if active == nil {
		t.Fatalf("missing %s provider in %+v", discovery.ProviderTypePureGoActive, resp.Providers)
	}

	lowerDesc := strings.ToLower(active.Description)
	if !strings.Contains(lowerDesc, "icmp ping") || !strings.Contains(lowerDesc, "unprivileged") || !strings.Contains(lowerDesc, "optional tcp port") {
		t.Fatalf("expected provider description to reflect configurable raw/unprivileged ICMP Ping and optional TCP port scanning, got %q", active.Description)
	}

	for _, capName := range []string{"configurable_icmp_ping", "unprivileged_icmp_ping", "optional_port_scan"} {
		if !containsString(active.Capabilities, capName) {
			t.Fatalf("expected capability %q in %v", capName, active.Capabilities)
		}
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
