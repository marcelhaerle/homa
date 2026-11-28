package automation

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

const (
	caddyManagedBeginMarker = "# BEGIN HOMA MANAGED ROUTES"
	caddyManagedEndMarker   = "# END HOMA MANAGED ROUTES"
	caddyManagedHeaderPref  = "# Managed by Homa"
)

type caddyManagedRoute struct {
	RouteID          string `json:"route_id,omitempty"`
	Hostname         string `json:"hostname"`
	SiteAddress      string `json:"site_address"`
	Upstream         string `json:"upstream"`
	TLSMode          string `json:"tls_mode"`
	CustomDirectives string `json:"custom_directives,omitempty"`
	ServiceName      string `json:"service_name,omitempty"`
}

func (r caddyManagedRoute) toMap() map[string]any {
	m := map[string]any{
		"hostname":     r.Hostname,
		"site_address": r.SiteAddress,
		"upstream":     r.Upstream,
		"tls_mode":     r.TLSMode,
	}
	if r.RouteID != "" {
		m["route_id"] = r.RouteID
	}
	if r.CustomDirectives != "" {
		m["custom_directives"] = r.CustomDirectives
	}
	if r.ServiceName != "" {
		m["service_name"] = r.ServiceName
	}
	return m
}

func caddyRouteFromMap(m map[string]any) caddyManagedRoute {
	if m == nil {
		return caddyManagedRoute{}
	}
	hostname := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(stringFromMap(m, "hostname")), "."))
	tlsMode := strings.ToLower(strings.TrimSpace(stringFromMap(m, "tls_mode")))
	if tlsMode == "" {
		tlsMode = "auto"
	}
	siteAddr := strings.TrimSpace(stringFromMap(m, "site_address"))
	if siteAddr == "" && hostname != "" {
		siteAddr = caddySiteAddress(hostname, tlsMode)
	}
	return caddyManagedRoute{
		RouteID:          strings.TrimSpace(stringFromMap(m, "route_id")),
		Hostname:         hostname,
		SiteAddress:      siteAddr,
		Upstream:         strings.TrimSpace(stringFromMap(m, "upstream")),
		TLSMode:          tlsMode,
		CustomDirectives: normalizeCustomDirectives(stringFromMap(m, "custom_directives")),
		ServiceName:      strings.TrimSpace(stringFromMap(m, "service_name")),
	}
}

func caddySiteAddress(hostname, tlsMode string) string {
	if tlsMode == "off" {
		return "http://" + hostname
	}
	return hostname
}

func normalizeLineEndings(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return s
}

func normalizeCustomDirectives(raw string) string {
	normalized := normalizeLineEndings(raw)
	rawLines := strings.Split(normalized, "\n")

	// Trim leading and trailing blank lines while keeping internal blank lines and relative indentation.
	start := 0
	for start < len(rawLines) && strings.TrimSpace(rawLines[start]) == "" {
		start++
	}
	end := len(rawLines)
	for end > start && strings.TrimSpace(rawLines[end-1]) == "" {
		end--
	}
	if start >= end {
		return ""
	}
	lines := rawLines[start:end]

	// Determine minimum common indentation across non-empty lines so nested blocks keep relative indentation.
	minIndent := -1
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		indent := leadingIndentLen(line)
		if minIndent == -1 || indent < minIndent {
			minIndent = indent
		}
	}
	if minIndent < 0 {
		minIndent = 0
	}

	cleaned := make([]string, 0, len(lines))
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			cleaned = append(cleaned, "")
			continue
		}
		trimmedRight := strings.TrimRight(line, " \t")
		if minIndent > 0 && len(trimmedRight) >= minIndent {
			trimmedRight = trimmedRight[minIndent:]
		}
		cleaned = append(cleaned, trimmedRight)
	}
	return strings.Join(cleaned, "\n")
}

func leadingIndentLen(line string) int {
	n := 0
	for n < len(line) && (line[n] == ' ' || line[n] == '\t') {
		n++
	}
	return n
}

func sortCaddyRoutes(routes []caddyManagedRoute) {
	sort.Slice(routes, func(i, j int) bool {
		a, b := routes[i], routes[j]
		if a.Hostname != b.Hostname {
			return a.Hostname < b.Hostname
		}
		if a.SiteAddress != b.SiteAddress {
			return a.SiteAddress < b.SiteAddress
		}
		if a.Upstream != b.Upstream {
			return a.Upstream < b.Upstream
		}
		return a.RouteID < b.RouteID
	})
}

// renderCaddyfile deterministically renders Homa-managed Reverse Proxy Routes into a clean Caddyfile snippet.
// When customImportPath is non-empty (e.g. for Admin API delivery), an `import` directive is placed at the top
// so operator-owned global options, snippets, and site blocks remain preserved.
func renderCaddyfile(targetName string, routes []caddyManagedRoute, customImportPath string) string {
	var sb strings.Builder

	if imp := strings.TrimSpace(customImportPath); imp != "" {
		sb.WriteString("import ")
		sb.WriteString(imp)
		sb.WriteString("\n\n")
	}

	label := strings.TrimSpace(targetName)
	if label == "" {
		label = "caddy"
	}
	sb.WriteString("# Managed by Homa (target: ")
	sb.WriteString(label)
	sb.WriteString(")\n")
	sb.WriteString("# Do not edit manually; changes will be overwritten by Homa Plan & Apply.\n")
	sb.WriteString(caddyManagedBeginMarker)
	sb.WriteString("\n")

	if len(routes) == 0 {
		sb.WriteString("# No enabled reverse proxy routes assigned to this target.\n")
		sb.WriteString(caddyManagedEndMarker)
		sb.WriteString("\n")
		return sb.String()
	}

	for _, r := range routes {
		sb.WriteString("\n")
		sb.WriteString(r.SiteAddress)
		sb.WriteString(" {\n")
		if r.TLSMode == "internal" {
			sb.WriteString("\ttls internal\n")
		}
		if r.CustomDirectives != "" {
			for _, line := range strings.Split(r.CustomDirectives, "\n") {
				if strings.TrimSpace(line) == "" {
					sb.WriteString("\n")
					continue
				}
				sb.WriteString("\t")
				sb.WriteString(line)
				sb.WriteString("\n")
			}
		}
		sb.WriteString("\treverse_proxy ")
		sb.WriteString(r.Upstream)
		sb.WriteString("\n}\n")
	}

	sb.WriteString("\n")
	sb.WriteString(caddyManagedEndMarker)
	sb.WriteString("\n")
	return sb.String()
}

// extractCaddyManagedSection splits an existing file into (prefix, managedBlock, suffix, hasUserDirectives).
// When the file contains custom operator directives outside Homa's markers (or is a pre-existing user-owned
// file without Homa's markers yet), only Homa's managed block is diffed and replaced so user-owned directives
// are never proposed for deletion and never clobbered.
func extractCaddyManagedSection(content string) (prefix, managed, suffix string, hasUserDirectives bool) {
	normalized := normalizeLineEndings(content)
	if normalized == "" {
		return "", "", "", false
	}

	beginIdx := strings.Index(normalized, caddyManagedBeginMarker)
	endIdx := strings.Index(normalized, caddyManagedEndMarker)
	if beginIdx < 0 || endIdx < 0 || endIdx < beginIdx {
		trimmed := strings.TrimSpace(normalized)
		if trimmed != "" && !strings.HasPrefix(trimmed, caddyManagedHeaderPref) {
			// Pre-existing user-owned Caddyfile without Homa's managed markers yet: preserve verbatim as prefix.
			return normalized, "", "", true
		}
		return "", normalized, "", false
	}

	// Expand block start backwards to include contiguous Homa header comment lines directly preceding BEGIN.
	blockStart := beginIdx
	linesBefore := strings.Split(normalized[:beginIdx], "\n")
	// linesBefore ends with "" because beginIdx starts on a new line (or is at 0).
	if len(linesBefore) > 1 {
		trimFrom := len(linesBefore) - 1
		for trimFrom > 0 {
			prev := strings.TrimSpace(linesBefore[trimFrom-1])
			if strings.HasPrefix(prev, caddyManagedHeaderPref) ||
				strings.HasPrefix(prev, "# Do not edit manually;") {
				trimFrom--
				continue
			}
			break
		}
		if trimFrom < len(linesBefore)-1 {
			prefix = strings.Join(linesBefore[:trimFrom], "\n")
			if prefix != "" {
				prefix += "\n"
			}
			blockStart = len(prefix)
		} else {
			prefix = normalized[:beginIdx]
		}
	} else {
		prefix = normalized[:beginIdx]
	}

	blockEnd := endIdx + len(caddyManagedEndMarker)
	if blockEnd < len(normalized) && normalized[blockEnd] == '\n' {
		blockEnd++
	}

	managed = normalized[blockStart:blockEnd]
	suffix = normalized[blockEnd:]

	// If there is no meaningful user-owned content outside the markers, treat the whole file as managed.
	if strings.TrimSpace(prefix) == "" && strings.TrimSpace(suffix) == "" {
		return "", normalized, "", false
	}
	return prefix, managed, suffix, true
}

// spliceCaddyManagedSection replaces only Homa's managed section while preserving any user-owned prefix/suffix.
func spliceCaddyManagedSection(existingContent, newManagedSnippet string) string {
	if strings.TrimSpace(existingContent) == "" {
		return newManagedSnippet
	}
	prefix, managed, suffix, hasUserDirectives := extractCaddyManagedSection(existingContent)
	if !hasUserDirectives {
		return newManagedSnippet
	}
	if managed == "" {
		base := strings.TrimRight(prefix, "\n")
		return base + "\n\n" + newManagedSnippet
	}
	return prefix + newManagedSnippet + suffix
}

// parseCaddySnippetRoutes parses Homa-rendered Caddyfile site blocks back into structured route entries
// so Plan can display accurate per-route diffs even when a managed file was edited externally.
func parseCaddySnippetRoutes(doc string) []caddyManagedRoute {
	normalized := normalizeLineEndings(doc)
	lines := strings.Split(normalized, "\n")

	routes := make([]caddyManagedRoute, 0)
	i := 0
	for i < len(lines) {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "import ") {
			i++
			continue
		}
		if !strings.HasSuffix(trimmed, "{") {
			i++
			continue
		}
		siteAddr := strings.TrimSpace(strings.TrimSuffix(trimmed, "{"))
		if siteAddr == "" {
			i++
			continue
		}

		// Collect lines inside this top-level block respecting nested braces.
		depth := 1
		i++
		blockLines := make([]string, 0)
		for i < len(lines) && depth > 0 {
			line := lines[i]
			t := strings.TrimSpace(line)
			if !strings.HasPrefix(t, "#") {
				depth += strings.Count(t, "{") - strings.Count(t, "}")
			}
			if depth == 0 {
				i++
				break
			}
			blockLines = append(blockLines, line)
			i++
		}

		route := parseCaddySiteBlock(siteAddr, blockLines)
		if route.Hostname != "" {
			routes = append(routes, route)
		}
	}

	sortCaddyRoutes(routes)
	return routes
}

func parseCaddySiteBlock(siteAddr string, blockLines []string) caddyManagedRoute {
	tlsMode := "auto"
	hostname := siteAddr
	if strings.HasPrefix(strings.ToLower(siteAddr), "http://") {
		tlsMode = "off"
		hostname = strings.TrimPrefix(siteAddr, "http://")
	}
	hostname = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(hostname), "."))

	var upstream string
	customLines := make([]string, 0)
	nestedDepth := 0

	for _, rawLine := range blockLines {
		trimmed := strings.TrimSpace(rawLine)
		if nestedDepth == 0 {
			if trimmed == "tls internal" {
				tlsMode = "internal"
				continue
			}
			if strings.HasPrefix(trimmed, "reverse_proxy ") && !strings.HasSuffix(trimmed, "{") {
				upstream = strings.TrimSpace(strings.TrimPrefix(trimmed, "reverse_proxy "))
				continue
			}
			if strings.HasPrefix(trimmed, "tls ") && tlsMode == "auto" {
				tlsMode = "custom"
			}
		}
		if !strings.HasPrefix(trimmed, "#") {
			nestedDepth += strings.Count(trimmed, "{") - strings.Count(trimmed, "}")
			if nestedDepth < 0 {
				nestedDepth = 0
			}
		}
		customLines = append(customLines, rawLine)
	}

	return caddyManagedRoute{
		Hostname:         hostname,
		SiteAddress:      siteAddr,
		Upstream:         upstream,
		TLSMode:          tlsMode,
		CustomDirectives: normalizeCustomDirectives(strings.Join(customLines, "\n")),
	}
}

func caddyRouteEqual(a, b caddyManagedRoute) bool {
	return a.Hostname == b.Hostname &&
		a.SiteAddress == b.SiteAddress &&
		a.Upstream == b.Upstream &&
		a.TLSMode == b.TLSMode &&
		a.CustomDirectives == b.CustomDirectives
}

// summarizeCaddyJSONConfig converts a live Caddy Admin API JSON config into a readable pseudo-Caddyfile
// representation when external drift is detected so operators get a meaningful diff view.
func summarizeCaddyJSONConfig(configDoc any) string {
	var sb strings.Builder
	sb.WriteString("# Live Caddy Admin API configuration (drifted externally)\n")

	root, ok := configDoc.(map[string]any)
	if !ok {
		b, _ := json.MarshalIndent(configDoc, "", "  ")
		sb.Write(b)
		sb.WriteString("\n")
		return sb.String()
	}

	routes := extractRoutesFromCaddyJSON(root)
	if len(routes) > 0 {
		for _, r := range routes {
			sb.WriteString("\n")
			sb.WriteString(r.SiteAddress)
			sb.WriteString(" {\n")
			if r.Upstream != "" {
				sb.WriteString("\treverse_proxy ")
				sb.WriteString(r.Upstream)
				sb.WriteString("\n")
			}
			sb.WriteString("}\n")
		}
		return sb.String()
	}

	b, _ := json.MarshalIndent(root, "", "  ")
	sb.Write(b)
	sb.WriteString("\n")
	return sb.String()
}

func extractRoutesFromCaddyJSON(root map[string]any) []caddyManagedRoute {
	apps, _ := root["apps"].(map[string]any)
	httpApp, _ := apps["http"].(map[string]any)
	servers, _ := httpApp["servers"].(map[string]any)
	if len(servers) == 0 {
		return nil
	}

	serverNames := make([]string, 0, len(servers))
	for name := range servers {
		serverNames = append(serverNames, name)
	}
	sort.Strings(serverNames)

	routes := make([]caddyManagedRoute, 0)
	for _, sName := range serverNames {
		srv, _ := servers[sName].(map[string]any)
		rawRoutes, _ := srv["routes"].([]any)
		for _, item := range rawRoutes {
			rObj, _ := item.(map[string]any)
			hosts := extractCaddyJSONHosts(rObj)
			dial := extractCaddyJSONUpstream(rObj)
			for _, h := range hosts {
				routes = append(routes, caddyManagedRoute{
					Hostname:    strings.ToLower(strings.TrimSpace(h)),
					SiteAddress: strings.ToLower(strings.TrimSpace(h)),
					Upstream:    dial,
					TLSMode:     "auto",
				})
			}
		}
	}
	sortCaddyRoutes(routes)
	return routes
}

func extractCaddyJSONHosts(routeObj map[string]any) []string {
	matches, _ := routeObj["match"].([]any)
	out := make([]string, 0)
	for _, m := range matches {
		mObj, _ := m.(map[string]any)
		hosts, _ := mObj["host"].([]any)
		for _, h := range hosts {
			if s, ok := h.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, s)
			}
		}
	}
	return out
}

func extractCaddyJSONUpstream(routeObj map[string]any) string {
	handles, _ := routeObj["handle"].([]any)
	for _, h := range handles {
		hObj, _ := h.(map[string]any)
		handlerName, _ := hObj["handler"].(string)
		switch handlerName {
		case "reverse_proxy":
			upstreams, _ := hObj["upstreams"].([]any)
			for _, u := range upstreams {
				if uObj, ok := u.(map[string]any); ok {
					if dial, ok := uObj["dial"].(string); ok && dial != "" {
						return dial
					}
				}
			}
		case "subroute":
			subRoutes, _ := hObj["routes"].([]any)
			for _, sr := range subRoutes {
				if srObj, ok := sr.(map[string]any); ok {
					if dial := extractCaddyJSONUpstream(srObj); dial != "" {
						return dial
					}
				}
			}
		}
	}
	return ""
}

func caddyRouteSummaryDiff(before, after caddyManagedRoute, drifted bool) string {
	parts := make([]string, 0, 3)
	if before.Upstream != after.Upstream {
		parts = append(parts, fmt.Sprintf("%s → %s", before.Upstream, after.Upstream))
	}
	if before.TLSMode != after.TLSMode {
		parts = append(parts, fmt.Sprintf("TLS %s → %s", before.TLSMode, after.TLSMode))
	}
	if before.CustomDirectives != after.CustomDirectives {
		parts = append(parts, "custom directives updated")
	}
	detail := strings.Join(parts, ", ")
	if detail == "" {
		detail = "configuration updated"
	}
	if drifted {
		return fmt.Sprintf("Drift: update route %s (%s)", after.Hostname, detail)
	}
	return fmt.Sprintf("Update route %s (%s)", after.Hostname, detail)
}
