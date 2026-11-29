package discovery

import (
	"bufio"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	maxHTTPBodyBytes    = 128 * 1024
	maxFaviconBytes     = 64 * 1024
	maxBannerBytes      = 256
	maxBannerReadWait   = 250 * time.Millisecond
	maxRedirectsAllowed = 3
)

var (
	htmlTitleRE = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	linkTagRE   = regexp.MustCompile(`(?is)<link\b[^>]*>`)
	attrRelRE   = regexp.MustCompile(`(?is)\brel\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))`)
	attrHrefRE  = regexp.MustCompile(`(?is)\bhref\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))`)
)

// wellKnownPortServices maps common TCP ports to baseline service labels.
var wellKnownPortServices = map[int]string{
	21:   "ftp",
	22:   "ssh",
	25:   "smtp",
	53:   "dns",
	80:   "http",
	443:  "https",
	445:  "smb",
	2019: "caddy-admin",
	3000: "http",
	3306: "mysql",
	5380: "technitium-dns",
	5432: "postgresql",
	6379: "redis",
	6443: "kubernetes-api",
	8000: "http",
	8006: "proxmox-ve",
	8080: "http",
	8096: "jellyfin",
	8123: "home-assistant",
	8443: "https",
	9000: "portainer",
	9090: "prometheus",
	9100: "node-exporter",
	9443: "https",
}

// isLikelyTLSPort returns true for ports that commonly speak TLS directly.
func isLikelyTLSPort(port int) bool {
	switch port {
	case 443, 4443, 5001, 6443, 8006, 8443, 9443, 10443:
		return true
	default:
		return false
	}
}

// isLikelyHTTPPort returns true for ports that commonly serve HTTP or HTTPS.
func isLikelyHTTPPort(port int) bool {
	switch port {
	case 80, 443, 2019, 3000, 3001, 5000, 5001, 5380, 7878, 8000, 8006, 8080, 8081, 8086, 8096, 8123, 8181, 8443, 8888, 8989, 9000, 9090, 9443:
		return true
	default:
		return false
	}
}

// isBannerOnlyPort returns true for well-known non-HTTP TCP services where sending HTTP is noisy.
func isBannerOnlyPort(port int) bool {
	switch port {
	case 21, 22, 25, 53, 110, 143, 445, 3306, 5432, 6379:
		return true
	default:
		return false
	}
}

func probePortDetails(ctx context.Context, prober NetProber, ip netip.Addr, port int, hostname string, timeout time.Duration) DiscoveredPort {
	dp := DiscoveredPort{
		Port:        port,
		Protocol:    "tcp",
		ServiceName: wellKnownPortServices[port],
	}

	// For non-HTTP infrastructure ports (e.g. SSH), grab a short TCP banner and fingerprint.
	if isBannerOnlyPort(port) {
		banner := grabTCPBanner(ctx, prober, ip, port, minDuration(timeout, maxBannerReadWait))
		if banner != "" {
			dp.Banner = banner
		}
		dp.AppFingerprint = fingerprintService(port, dp.TLS, dp.HTTP, "", dp.Banner)
		return dp
	}

	tryTLSFirst := isLikelyTLSPort(port)
	var bodySample string

	probeTLSAndHTTPS := func() bool {
		tlsInfo, tlsOK := inspectTLS(ctx, prober, ip, port, hostname, timeout)
		if !tlsOK {
			return false
		}
		dp.TLS = tlsInfo
		dp.Scheme = "https"
		dp.URL = formatServiceURL("https", ip, port)
		if dp.ServiceName == "" {
			dp.ServiceName = "https"
		}
		if httpsInfo, httpsBody, httpsErr := inspectHTTP(ctx, prober, ip, port, "https", hostname, timeout); httpsErr == nil {
			dp.HTTP = httpsInfo
			bodySample = httpsBody
		}
		return true
	}

	if tryTLSFirst {
		if !probeTLSAndHTTPS() {
			// Fall back to plain HTTP if TLS handshake failed.
			httpInfo, body, err := inspectHTTP(ctx, prober, ip, port, "http", hostname, timeout)
			if err == nil {
				dp.Scheme = "http"
				dp.URL = formatServiceURL("http", ip, port)
				if dp.ServiceName == "" {
					dp.ServiceName = "http"
				}
				dp.HTTP = httpInfo
				bodySample = body
			}
		}
	} else {
		httpInfo, body, err := inspectHTTP(ctx, prober, ip, port, "http", hostname, timeout)
		if err == nil {
			// Check if plain HTTP was sent to an HTTPS-only listener (common on 8006, 8443, custom HTTPS ports).
			if httpInfo.StatusCode == http.StatusBadRequest && strings.Contains(strings.ToLower(body), "https") {
				probeTLSAndHTTPS()
			} else {
				dp.Scheme = "http"
				dp.URL = formatServiceURL("http", ip, port)
				if dp.ServiceName == "" {
					dp.ServiceName = "http"
				}
				dp.HTTP = httpInfo
				bodySample = body
			}
		} else if !probeTLSAndHTTPS() && !isLikelyHTTPPort(port) {
			if banner := grabTCPBanner(ctx, prober, ip, port, minDuration(timeout, maxBannerReadWait)); banner != "" {
				dp.Banner = banner
			}
		}
	}

	dp.AppFingerprint = fingerprintService(port, dp.TLS, dp.HTTP, bodySample, dp.Banner)
	if dp.AppFingerprint != nil && dp.ServiceName == "" {
		dp.ServiceName = dp.AppFingerprint.AppType
	}
	return dp
}

func inspectTLS(ctx context.Context, prober NetProber, ip netip.Addr, port int, hostname string, timeout time.Duration) (*TLSInfo, bool) {
	rawConn, err := prober.DialTCP(ctx, ip, port, timeout)
	if err != nil {
		return nil, false
	}
	defer func() {
		_ = rawConn.Close()
	}()

	cfg := &tls.Config{
		InsecureSkipVerify: true, //nolint:gosec // Scanner must inspect self-signed homelab TLS certificates.
	}
	if hostname != "" {
		cfg.ServerName = hostname
	}
	tlsConn := tls.Client(rawConn, cfg)
	handshakeCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := tlsConn.HandshakeContext(handshakeCtx); err != nil {
		return nil, false
	}

	state := tlsConn.ConnectionState()
	info := &TLSInfo{}
	if len(state.PeerCertificates) > 0 {
		cert := state.PeerCertificates[0]
		info.SubjectCN = strings.TrimSpace(cert.Subject.CommonName)
		issuer := strings.TrimSpace(cert.Issuer.CommonName)
		if issuer == "" && len(cert.Issuer.Organization) > 0 {
			issuer = strings.TrimSpace(cert.Issuer.Organization[0])
		}
		info.Issuer = issuer
		notAfter := cert.NotAfter.UTC()
		info.NotAfter = &notAfter
		info.SelfSigned = cert.Subject.String() == cert.Issuer.String()

		sans := make([]string, 0, len(cert.DNSNames)+len(cert.IPAddresses))
		seen := make(map[string]struct{})
		for _, dnsName := range cert.DNSNames {
			cleaned := strings.TrimSpace(dnsName)
			if cleaned == "" {
				continue
			}
			key := strings.ToLower(cleaned)
			if _, ok := seen[key]; !ok {
				seen[key] = struct{}{}
				sans = append(sans, cleaned)
			}
		}
		for _, sanIP := range cert.IPAddresses {
			s := sanIP.String()
			if _, ok := seen[s]; !ok {
				seen[s] = struct{}{}
				sans = append(sans, s)
			}
		}
		sort.Strings(sans)
		info.SANs = sans
	}
	return info, true
}

func inspectHTTP(ctx context.Context, prober NetProber, ip netip.Addr, port int, scheme, hostname string, timeout time.Duration) (*HTTPInfo, string, error) {
	transport := &http.Transport{
		DialContext: func(dialCtx context.Context, _, _ string) (net.Conn, error) {
			return prober.DialTCP(dialCtx, ip, port, timeout)
		},
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: true, //nolint:gosec // Scanner must inspect self-signed homelab HTTPS endpoints.
			ServerName:         hostname,
		},
		DisableKeepAlives:     true,
		ResponseHeaderTimeout: timeout,
		TLSHandshakeTimeout:   timeout,
	}
	defer transport.CloseIdleConnections()

	var initialLocation string
	client := &http.Client{
		Transport: transport,
		Timeout:   timeout * 2,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) == 1 && req.Response != nil {
				initialLocation = strings.TrimSpace(req.Response.Header.Get("Location"))
			}
			if len(via) >= maxRedirectsAllowed {
				return http.ErrUseLastResponse
			}
			// Keep redirects scoped to the same target host/port to avoid wandering off-box.
			if req.URL.Host != via[0].URL.Host {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}

	targetURL := formatServiceURL(scheme, ip, port) + "/"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", "Homa-Scanner/1.0")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/json;q=0.9,*/*;q=0.8")

	resp, err := client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, maxHTTPBodyBytes))
	bodyText := string(bodyBytes)

	loc := initialLocation
	if loc == "" {
		loc = strings.TrimSpace(resp.Header.Get("Location"))
	}

	headers := captureFingerprintHeaders(resp.Header)
	info := &HTTPInfo{
		StatusCode:  resp.StatusCode,
		Server:      strings.TrimSpace(resp.Header.Get("Server")),
		Title:       extractHTMLTitle(bodyText),
		ContentType: strings.TrimSpace(resp.Header.Get("Content-Type")),
		Location:    loc,
		Headers:     headers,
	}

	// Fetch favicon for application fingerprinting (captures hash and optional SVG/path hints).
	faviconPath := extractFaviconPath(bodyText)
	if faviconHash, faviconHint := fetchFavicon(ctx, client, scheme, ip, port, faviconPath); faviconHash != "" {
		info.FaviconHash = faviconHash
		if faviconHint != "" {
			if info.Headers == nil {
				info.Headers = map[string]string{}
			}
			info.Headers["X-Favicon-Hint"] = faviconHint
		}
	}

	return info, bodyText, nil
}

func captureFingerprintHeaders(h http.Header) map[string]string {
	interesting := []string{
		"Server",
		"X-Powered-By",
		"X-Application",
		"X-Application-Name",
		"X-Grafana-Org-Id",
		"X-Frame-Options",
		"WWW-Authenticate",
		"Location",
	}
	out := make(map[string]string)
	for _, key := range interesting {
		if val := strings.TrimSpace(h.Get(key)); val != "" {
			out[key] = val
		}
	}
	// Record cookie names only (never cookie values) for safe app fingerprinting.
	if cookies := h.Values("Set-Cookie"); len(cookies) > 0 {
		names := make([]string, 0, len(cookies))
		for _, raw := range cookies {
			name, _, _ := strings.Cut(raw, "=")
			name = strings.TrimSpace(name)
			if name != "" {
				names = append(names, name)
			}
		}
		if len(names) > 0 {
			sort.Strings(names)
			out["Set-Cookie-Names"] = strings.Join(names, ", ")
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func fetchFavicon(ctx context.Context, client *http.Client, scheme string, ip netip.Addr, port int, iconPath string) (string, string) {
	candidates := make([]string, 0, 2)
	if iconPath != "" {
		candidates = append(candidates, iconPath)
	}
	if iconPath != "/favicon.ico" {
		candidates = append(candidates, "/favicon.ico")
	}

	baseURL, err := url.Parse(formatServiceURL(scheme, ip, port) + "/")
	if err != nil {
		return "", ""
	}

	for _, candidate := range candidates {
		ref, parseErr := url.Parse(candidate)
		if parseErr != nil {
			continue
		}
		resolved := baseURL.ResolveReference(ref)
		if resolved.Host != baseURL.Host {
			continue
		}
		req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, resolved.String(), nil)
		if reqErr != nil {
			continue
		}
		req.Header.Set("User-Agent", "Homa-Scanner/1.0")
		resp, doErr := client.Do(req)
		if doErr != nil {
			continue
		}
		data, readErr := io.ReadAll(io.LimitReader(resp.Body, maxFaviconBytes))
		_ = resp.Body.Close()
		if readErr != nil || resp.StatusCode != http.StatusOK || len(data) == 0 {
			continue
		}
		ct := strings.ToLower(resp.Header.Get("Content-Type"))
		if strings.Contains(ct, "text/html") {
			continue
		}
		sum := sha256.Sum256(data)
		hashStr := "sha256:" + hex.EncodeToString(sum[:8])
		hint := strings.ToLower(candidate)
		if strings.Contains(ct, "svg") || strings.Contains(strings.ToLower(string(data[:min(len(data), 512)])), "<svg") {
			hint += " " + strings.ToLower(string(data[:min(len(data), 2048)]))
		}
		return hashStr, hint
	}
	return "", ""
}

func extractHTMLTitle(body string) string {
	m := htmlTitleRE.FindStringSubmatch(body)
	if len(m) < 2 {
		return ""
	}
	unescaped := html.UnescapeString(m[1])
	fields := strings.Fields(unescaped)
	title := strings.Join(fields, " ")
	if len(title) > 200 {
		title = title[:200]
	}
	return title
}

func extractFaviconPath(body string) string {
	matches := linkTagRE.FindAllString(body, 20)
	for _, tag := range matches {
		relMatch := attrRelRE.FindStringSubmatch(tag)
		if len(relMatch) == 0 {
			continue
		}
		rel := strings.ToLower(firstNonEmpty(relMatch[1], relMatch[2], relMatch[3]))
		if !strings.Contains(rel, "icon") {
			continue
		}
		hrefMatch := attrHrefRE.FindStringSubmatch(tag)
		if len(hrefMatch) == 0 {
			continue
		}
		href := strings.TrimSpace(firstNonEmpty(hrefMatch[1], hrefMatch[2], hrefMatch[3]))
		if href != "" && !strings.HasPrefix(strings.ToLower(href), "data:") {
			return href
		}
	}
	return "/favicon.ico"
}

func grabTCPBanner(ctx context.Context, prober NetProber, ip netip.Addr, port int, timeout time.Duration) string {
	conn, err := prober.DialTCP(ctx, ip, port, timeout)
	if err != nil {
		return ""
	}
	defer func() {
		_ = conn.Close()
	}()
	_ = conn.SetReadDeadline(time.Now().Add(timeout))
	reader := bufio.NewReader(io.LimitReader(conn, maxBannerBytes))
	line, err := reader.ReadString('\n')
	if err != nil && line == "" {
		return ""
	}
	return strings.TrimSpace(line)
}

func formatServiceURL(scheme string, ip netip.Addr, port int) string {
	host := ip.String()
	if ip.Is6() {
		host = "[" + host + "]"
	}
	if (scheme == "http" && port == 80) || (scheme == "https" && port == 443) {
		return fmt.Sprintf("%s://%s", scheme, host)
	}
	return fmt.Sprintf("%s://%s:%d", scheme, host, port)
}

// fingerprintService identifies common homelab applications using HTTP titles, headers, HTML body
// signals, favicon paths/SVG hints, TLS certificate SANs/CNs, ports, and TCP banners.
func fingerprintService(port int, tlsInfo *TLSInfo, httpInfo *HTTPInfo, body string, banner string) *AppFingerprint {
	var title, server, location, contentType, faviconHint, cookieNames, xApp, xPowered, bodyLower string
	if httpInfo != nil {
		title = strings.ToLower(httpInfo.Title)
		server = strings.ToLower(httpInfo.Server)
		location = strings.ToLower(httpInfo.Location)
		contentType = strings.ToLower(httpInfo.ContentType)
		if httpInfo.Headers != nil {
			cookieNames = strings.ToLower(httpInfo.Headers["Set-Cookie-Names"])
			xApp = strings.ToLower(firstNonEmpty(httpInfo.Headers["X-Application"], httpInfo.Headers["X-Application-Name"]))
			xPowered = strings.ToLower(httpInfo.Headers["X-Powered-By"])
			faviconHint = strings.ToLower(httpInfo.Headers["X-Favicon-Hint"])
		}
	}
	if len(body) > 16384 {
		bodyLower = strings.ToLower(body[:16384])
	} else {
		bodyLower = strings.ToLower(body)
	}
	bannerLower := strings.ToLower(banner)

	tlsText := ""
	if tlsInfo != nil {
		parts := append([]string{tlsInfo.SubjectCN, tlsInfo.Issuer}, tlsInfo.SANs...)
		tlsText = strings.ToLower(strings.Join(parts, " "))
	}

	// 1. Proxmox VE
	if ev := collectEvidence(
		cond(strings.Contains(title, "proxmox virtual environment"), "http_title:Proxmox Virtual Environment"),
		cond(strings.Contains(server, "pve-api-daemon"), "http_server:pve-api-daemon"),
		cond(strings.Contains(bodyLower, "/pve2/") || strings.Contains(bodyLower, "proxmox.css"), "http_body:pve2"),
		cond(strings.Contains(faviconHint, "proxmox") || strings.Contains(faviconHint, "pve"), "favicon:proxmox"),
		cond(port == 8006 && (strings.Contains(tlsText, "pve") || strings.Contains(tlsText, "proxmox")), "tls_san:proxmox"),
	); len(ev) > 0 {
		return makeFingerprint("proxmox", "Proxmox VE", ev)
	}

	// 2. Home Assistant
	if ev := collectEvidence(
		cond(title == "home assistant" || strings.Contains(title, "home assistant"), "http_title:Home Assistant"),
		cond(strings.Contains(bodyLower, "home-assistant") || strings.Contains(bodyLower, "hass-auth"), "http_body:home-assistant"),
		cond(strings.Contains(faviconHint, "home-assistant") || strings.Contains(faviconHint, "/static/icons/favicon"), "favicon:home-assistant"),
		cond(port == 8123 && strings.Contains(server, "aiohttp"), "port_8123_aiohttp"),
	); len(ev) > 0 {
		return makeFingerprint("home_assistant", "Home Assistant", ev)
	}

	// 3. Grafana
	if ev := collectEvidence(
		cond(title == "grafana" || strings.Contains(title, "grafana"), "http_title:Grafana"),
		cond(strings.Contains(bodyLower, "grafanabootdata") || strings.Contains(bodyLower, "grafana-app"), "http_body:grafanaBootData"),
		cond(strings.Contains(cookieNames, "grafana_session"), "cookie:grafana_session"),
		cond(strings.Contains(faviconHint, "grafana") || strings.Contains(faviconHint, "fav32.png"), "favicon:grafana"),
		cond(httpInfo != nil && httpInfo.Headers != nil && httpInfo.Headers["X-Grafana-Org-Id"] != "", "header:X-Grafana-Org-Id"),
	); len(ev) > 0 {
		return makeFingerprint("grafana", "Grafana", ev)
	}

	// 4. Jellyfin
	if ev := collectEvidence(
		cond(strings.Contains(title, "jellyfin"), "http_title:Jellyfin"),
		cond(strings.Contains(xApp, "jellyfin"), "header:X-Application:Jellyfin"),
		cond(strings.Contains(faviconHint, "jellyfin"), "favicon:jellyfin"),
		cond(strings.Contains(bodyLower, "jellyfin") && (strings.Contains(location, "/web/") || port == 8096 || strings.Contains(server, "kestrel")), "http_body:jellyfin"),
		cond(port == 8096 && strings.Contains(location, "/web/index.html"), "port_8096_redirect:/web/index.html"),
	); len(ev) > 0 {
		return makeFingerprint("jellyfin", "Jellyfin", ev)
	}

	// 5. Technitium DNS Server
	if ev := collectEvidence(
		cond(strings.Contains(title, "technitium dns"), "http_title:Technitium DNS"),
		cond(strings.Contains(bodyLower, "technitium dns") || strings.Contains(bodyLower, "technitium.com"), "http_body:technitium"),
		cond(strings.Contains(faviconHint, "technitium"), "favicon:technitium"),
		cond(port == 5380 && strings.Contains(bodyLower, "/api/user/login"), "port_5380_technitium_api"),
	); len(ev) > 0 {
		return makeFingerprint("technitium", "Technitium DNS", ev)
	}

	// 6. Portainer
	if ev := collectEvidence(
		cond(strings.Contains(title, "portainer"), "http_title:Portainer"),
		cond(strings.Contains(faviconHint, "portainer"), "favicon:portainer"),
		cond(strings.Contains(bodyLower, `ng-app="portainer"`) || strings.Contains(bodyLower, "portainer-app"), "http_body:portainer"),
	); len(ev) > 0 {
		return makeFingerprint("portainer", "Portainer", ev)
	}

	// 7. Pi-hole
	if ev := collectEvidence(
		cond(strings.Contains(title, "pi-hole"), "http_title:Pi-hole"),
		cond(strings.Contains(bodyLower, "pi-hole") && strings.Contains(location, "/admin"), "http_body:pi-hole"),
	); len(ev) > 0 {
		return makeFingerprint("pihole", "Pi-hole", ev)
	}

	// 8. AdGuard Home
	if ev := collectEvidence(
		cond(strings.Contains(title, "adguard home"), "http_title:AdGuard Home"),
		cond(strings.Contains(bodyLower, "adguard home"), "http_body:adguard-home"),
	); len(ev) > 0 {
		return makeFingerprint("adguard_home", "AdGuard Home", ev)
	}

	// 9. Traefik
	if ev := collectEvidence(
		cond(strings.Contains(title, "traefik"), "http_title:Traefik"),
		cond(strings.Contains(bodyLower, "traefik-dashboard"), "http_body:traefik"),
	); len(ev) > 0 {
		return makeFingerprint("traefik", "Traefik", ev)
	}

	// 10. Nginx Proxy Manager
	if ev := collectEvidence(
		cond(strings.Contains(title, "nginx proxy manager"), "http_title:Nginx Proxy Manager"),
	); len(ev) > 0 {
		return makeFingerprint("nginx_proxy_manager", "Nginx Proxy Manager", ev)
	}

	// 11. Gitea
	if ev := collectEvidence(
		cond(strings.Contains(title, "gitea"), "http_title:Gitea"),
		cond(strings.Contains(cookieNames, "i_like_gitea"), "cookie:i_like_gitea"),
	); len(ev) > 0 {
		return makeFingerprint("gitea", "Gitea", ev)
	}

	// 12. Uptime Kuma
	if ev := collectEvidence(
		cond(strings.Contains(title, "uptime kuma"), "http_title:Uptime Kuma"),
	); len(ev) > 0 {
		return makeFingerprint("uptime_kuma", "Uptime Kuma", ev)
	}

	// 13. TrueNAS
	if ev := collectEvidence(
		cond(strings.Contains(title, "truenas"), "http_title:TrueNAS"),
	); len(ev) > 0 {
		return makeFingerprint("truenas", "TrueNAS", ev)
	}

	// 14. UniFi Network Controller
	if ev := collectEvidence(
		cond(strings.Contains(title, "unifi"), "http_title:UniFi"),
		cond(strings.Contains(tlsText, "unifi"), "tls_san:unifi"),
	); len(ev) > 0 {
		return makeFingerprint("unifi", "UniFi", ev)
	}

	// 15. Caddy (matched after proxied backends so reverse-proxied apps win, while direct Caddy
	// endpoints and Caddy Admin API on 2019 still fingerprint cleanly as Caddy).
	if ev := collectEvidence(
		cond(strings.Contains(server, "caddy"), "http_server:Caddy"),
		cond(port == 2019 && (strings.Contains(contentType, "application/json") || strings.Contains(bodyLower, "caddy")), "port_2019_caddy_admin"),
		cond(strings.Contains(title, "caddy"), "http_title:Caddy"),
	); len(ev) > 0 {
		return makeFingerprint("caddy", "Caddy", ev)
	}

	// 16. OpenSSH / SSH banner
	if strings.HasPrefix(bannerLower, "ssh-") {
		version := strings.TrimSpace(banner)
		return &AppFingerprint{
			AppType:    "openssh",
			AppName:    "SSH",
			Confidence: "high",
			Evidence:   []string{"tcp_banner:" + version},
			Version:    version,
		}
	}

	// 17. Fallback generic server header if informative (e.g. nginx, apache).
	if strings.Contains(server, "nginx") || strings.Contains(xPowered, "nginx") {
		return &AppFingerprint{
			AppType:    "nginx",
			AppName:    "Nginx",
			Confidence: "low",
			Evidence:   []string{"http_server:" + httpInfo.Server},
		}
	}

	return nil
}

func makeFingerprint(appType, appName string, evidence []string) *AppFingerprint {
	conf := "medium"
	if len(evidence) >= 2 {
		conf = "high"
	} else if len(evidence) == 1 && (strings.HasPrefix(evidence[0], "http_title:") || strings.HasPrefix(evidence[0], "http_server:")) {
		conf = "high"
	}
	return &AppFingerprint{
		AppType:    appType,
		AppName:    appName,
		Confidence: conf,
		Evidence:   evidence,
	}
}

func cond(ok bool, label string) string {
	if ok {
		return label
	}
	return ""
}

func collectEvidence(items ...string) []string {
	var out []string
	for _, it := range items {
		if it != "" {
			out = append(out, it)
		}
	}
	return out
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func minDuration(a, b time.Duration) time.Duration {
	if a <= 0 {
		return b
	}
	if a < b {
		return a
	}
	return b
}

func portSummary(ports []DiscoveredPort) string {
	if len(ports) == 0 {
		return ""
	}
	parts := make([]string, 0, len(ports))
	for _, p := range ports {
		switch {
		case p.AppFingerprint != nil:
			parts = append(parts, fmt.Sprintf("%s (%d)", p.AppFingerprint.AppName, p.Port))
		case p.ServiceName != "":
			parts = append(parts, fmt.Sprintf("%s (%d)", p.ServiceName, p.Port))
		default:
			parts = append(parts, strconv.Itoa(p.Port))
		}
	}
	return strings.Join(parts, ", ")
}
