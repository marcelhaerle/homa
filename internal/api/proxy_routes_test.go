package api_test

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestReverseProxyRoutesCRUDValidationAndGlobalSearch(t *testing.T) {
	t.Parallel()

	handler := newTestHandler(t)
	cookie := bootstrapTestAdmin(t, handler)

	// Unauthenticated rejected with 401.
	if rec := getRequest(t, handler, "/api/v1/proxy-routes", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("GET /api/v1/proxy-routes without auth: expected 401, got %d", rec.Code)
	}

	// Seed shared tag, node, subnet, IP, service, and DNS zone/record.
	tagRec := postJSON(t, handler, "/api/v1/tags", map[string]string{"name": "edge-proxy", "color": "#4c8fd6"}, cookie)
	if tagRec.Code != http.StatusCreated {
		t.Fatalf("create tag: expected 201, got %d: %s", tagRec.Code, tagRec.Body.String())
	}
	var tag struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(tagRec.Body.Bytes(), &tag)

	nodeRec := postJSON(t, handler, "/api/v1/nodes", map[string]any{
		"name":      "app-01",
		"node_type": "vm",
		"status":    "active",
	}, cookie)
	if nodeRec.Code != http.StatusCreated {
		t.Fatalf("create node: expected 201, got %d: %s", nodeRec.Code, nodeRec.Body.String())
	}
	var node struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(nodeRec.Body.Bytes(), &node)

	subRec := postJSON(t, handler, "/api/v1/subnets", map[string]any{
		"name":    "Apps VLAN",
		"vlan_id": 20,
		"cidr":    "10.0.20.0/24",
		"gateway": "10.0.20.1",
	}, cookie)
	if subRec.Code != http.StatusCreated {
		t.Fatalf("create subnet: expected 201, got %d: %s", subRec.Code, subRec.Body.String())
	}
	var subnet struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(subRec.Body.Bytes(), &subnet)

	ipRec := postJSON(t, handler, "/api/v1/ip-allocations", map[string]any{
		"subnet_id":       subnet.ID,
		"address":         "10.0.20.15",
		"allocation_type": "static",
		"node_id":         node.ID,
	}, cookie)
	if ipRec.Code != http.StatusCreated {
		t.Fatalf("create IP: expected 201, got %d: %s", ipRec.Code, ipRec.Body.String())
	}
	var ipAlloc struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(ipRec.Body.Bytes(), &ipAlloc)

	svcRec := postJSON(t, handler, "/api/v1/services", map[string]any{
		"name":             "Jellyfin",
		"node_id":          node.ID,
		"ip_allocation_id": ipAlloc.ID,
		"port":             8096,
		"protocol":         "http",
		"app_type":         "jellyfin",
	}, cookie)
	if svcRec.Code != http.StatusCreated {
		t.Fatalf("create service: expected 201, got %d: %s", svcRec.Code, svcRec.Body.String())
	}
	var jellyfinSvc struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(svcRec.Body.Bytes(), &jellyfinSvc)

	// Also seed a DNS zone + linked record so Global Search tests all new entities together.
	zoneRec := postJSON(t, handler, "/api/v1/dns/zones", map[string]any{
		"name":      "media.lab",
		"target_id": "technitium-main",
		"tag_ids":   []string{tag.ID},
	}, cookie)
	if zoneRec.Code != http.StatusCreated {
		t.Fatalf("create dns zone: expected 201, got %d: %s", zoneRec.Code, zoneRec.Body.String())
	}
	var zone struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(zoneRec.Body.Bytes(), &zone)

	dnsRec := postJSON(t, handler, "/api/v1/dns/records", map[string]any{
		"zone_id":     zone.ID,
		"record_type": "A",
		"name":        "watch",
		"service_id":  jellyfinSvc.ID,
	}, cookie)
	if dnsRec.Code != http.StatusCreated {
		t.Fatalf("create dns record: expected 201, got %d: %s", dnsRec.Code, dnsRec.Body.String())
	}

	// 1. Create Reverse Proxy Route linked to Jellyfin service.
	routeRec := postJSON(t, handler, "/api/v1/proxy-routes", map[string]any{
		"hostname":          "Watch.Media.Lab.",
		"service_id":        jellyfinSvc.ID,
		"target_id":         "caddy-internal",
		"tls_mode":          "internal",
		"custom_directives": "encode zstd gzip\nheader_up X-Real-IP {remote_host}",
		"enabled":           true,
		"tag_ids":           []string{tag.ID},
		"notes":             "Internal streaming ingress.",
	}, cookie)
	if routeRec.Code != http.StatusCreated {
		t.Fatalf("POST /api/v1/proxy-routes: expected 201, got %d: %s", routeRec.Code, routeRec.Body.String())
	}
	var route struct {
		ID               string  `json:"id"`
		Hostname         string  `json:"hostname"`
		ServiceID        *string `json:"service_id"`
		ServiceName      string  `json:"service_name"`
		ResolvedUpstream string  `json:"resolved_upstream"`
		TargetID         *string `json:"target_id"`
		TLSMode          string  `json:"tls_mode"`
		CustomDirectives string  `json:"custom_directives"`
		Enabled          bool    `json:"enabled"`
		Tags             []struct {
			ID string `json:"id"`
		} `json:"tags"`
	}
	if err := json.Unmarshal(routeRec.Body.Bytes(), &route); err != nil {
		t.Fatalf("decode proxy route: %v", err)
	}
	if route.Hostname != "watch.media.lab" || route.ServiceName != "Jellyfin" || route.ResolvedUpstream != "http://10.0.20.15:8096" || route.TLSMode != "internal" || !route.Enabled {
		t.Fatalf("unexpected created proxy route: %+v", route)
	}
	if len(route.Tags) != 1 || route.Tags[0].ID != tag.ID {
		t.Fatalf("expected 1 tag on proxy route, got %+v", route.Tags)
	}

	// 2. Conflicting duplicate hostname on the SAME target returns 409 Conflict (case-insensitive target match).
	dupSameTarget := postJSON(t, handler, "/api/v1/proxy-routes", map[string]any{
		"hostname":     "watch.media.lab",
		"upstream_url": "http://10.0.20.99:8096",
		"target_id":    "Caddy-Internal",
		"tls_mode":     "auto",
	}, cookie)
	if dupSameTarget.Code != http.StatusConflict {
		t.Fatalf("duplicate hostname on same target: expected 409, got %d: %s", dupSameTarget.Code, dupSameTarget.Body.String())
	}

	// Same hostname on a DIFFERENT target is allowed (split-horizon proxy).
	diffTargetRec := postJSON(t, handler, "/api/v1/proxy-routes", map[string]any{
		"hostname":     "watch.media.lab",
		"upstream_url": "https://10.0.20.15:8920",
		"target_id":    "caddy-public",
		"tls_mode":     "auto",
		"enabled":      false,
	}, cookie)
	if diffTargetRec.Code != http.StatusCreated {
		t.Fatalf("same hostname on different target: expected 201, got %d: %s", diffTargetRec.Code, diffTargetRec.Body.String())
	}

	// Unassigned target duplicates also conflict with each other.
	unassigned1 := postJSON(t, handler, "/api/v1/proxy-routes", map[string]any{
		"hostname":     "status.media.lab",
		"upstream_url": "http://10.0.20.50:3001",
		"tls_mode":     "off",
	}, cookie)
	if unassigned1.Code != http.StatusCreated {
		t.Fatalf("create unassigned target route: expected 201, got %d: %s", unassigned1.Code, unassigned1.Body.String())
	}
	unassignedDup := postJSON(t, handler, "/api/v1/proxy-routes", map[string]any{
		"hostname":     "STATUS.MEDIA.LAB",
		"upstream_url": "http://10.0.20.51:3001",
		"tls_mode":     "off",
	}, cookie)
	if unassignedDup.Code != http.StatusConflict {
		t.Fatalf("duplicate unassigned target hostname: expected 409, got %d: %s", unassignedDup.Code, unassignedDup.Body.String())
	}

	// 3. Validation failures (422).
	invalidRoutes := []struct {
		name string
		body map[string]any
	}{
		{
			name: "both service_id and upstream_url set",
			body: map[string]any{"hostname": "both.media.lab", "service_id": jellyfinSvc.ID, "upstream_url": "http://10.0.20.15:8096"},
		},
		{
			name: "neither service_id nor upstream_url set",
			body: map[string]any{"hostname": "neither.media.lab"},
		},
		{
			name: "invalid hostname with scheme",
			body: map[string]any{"hostname": "https://bad.media.lab", "upstream_url": "http://10.0.20.15:8096"},
		},
		{
			name: "invalid upstream URL",
			body: map[string]any{"hostname": "badup.media.lab", "upstream_url": "ftp://10.0.20.15:21"},
		},
		{
			name: "invalid TLS mode",
			body: map[string]any{"hostname": "badtls.media.lab", "upstream_url": "http://10.0.20.15:8096", "tls_mode": "selfsigned"},
		},
	}
	for _, tc := range invalidRoutes {
		rec := postJSON(t, handler, "/api/v1/proxy-routes", tc.body, cookie)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: expected 422, got %d: %s", tc.name, rec.Code, rec.Body.String())
		}
	}

	// 4. Cross-entity visibility on Service detail and IP detail + dynamic upstream resolution on IP change.
	if rec := patchJSON(t, handler, "/api/v1/ip-allocations/"+ipAlloc.ID, map[string]any{"address": "10.0.20.25"}, cookie); rec.Code != http.StatusOK {
		t.Fatalf("PATCH ip allocation: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	svcDetailRec := getRequest(t, handler, "/api/v1/services/"+jellyfinSvc.ID, "", cookie)
	if svcDetailRec.Code != http.StatusOK {
		t.Fatalf("GET service detail: expected 200, got %d: %s", svcDetailRec.Code, svcDetailRec.Body.String())
	}
	var svcDetail struct {
		ProxyRoutes []struct {
			ID               string `json:"id"`
			Hostname         string `json:"hostname"`
			ResolvedUpstream string `json:"resolved_upstream"`
		} `json:"proxy_routes"`
	}
	_ = json.Unmarshal(svcDetailRec.Body.Bytes(), &svcDetail)
	if len(svcDetail.ProxyRoutes) != 1 || svcDetail.ProxyRoutes[0].Hostname != "watch.media.lab" || svcDetail.ProxyRoutes[0].ResolvedUpstream != "http://10.0.20.25:8096" {
		t.Fatalf("expected service detail to include updated proxy route, got %+v", svcDetail.ProxyRoutes)
	}

	ipDetailRec := getRequest(t, handler, "/api/v1/ip-allocations/"+ipAlloc.ID, "", cookie)
	if ipDetailRec.Code != http.StatusOK {
		t.Fatalf("GET ip detail: expected 200, got %d: %s", ipDetailRec.Code, ipDetailRec.Body.String())
	}
	var ipDetail struct {
		ProxyRoutes []struct {
			ID       string `json:"id"`
			Hostname string `json:"hostname"`
		} `json:"proxy_routes"`
	}
	_ = json.Unmarshal(ipDetailRec.Body.Bytes(), &ipDetail)
	if len(ipDetail.ProxyRoutes) != 1 || ipDetail.ProxyRoutes[0].Hostname != "watch.media.lab" {
		t.Fatalf("expected IP detail to include proxy route via service, got %+v", ipDetail.ProxyRoutes)
	}

	// 5. Filtering on proxy routes.
	filteredRec := getRequest(t, handler, "/api/v1/proxy-routes?enabled=false&tls_mode=auto&target_id=caddy-public", "", cookie)
	if filteredRec.Code != http.StatusOK {
		t.Fatalf("GET filtered proxy routes: expected 200, got %d: %s", filteredRec.Code, filteredRec.Body.String())
	}
	var filteredPage struct {
		Total int `json:"total"`
	}
	_ = json.Unmarshal(filteredRec.Body.Bytes(), &filteredPage)
	if filteredPage.Total != 1 {
		t.Fatalf("expected 1 disabled auto proxy route on caddy-public, got %d", filteredPage.Total)
	}

	// 6. Global Search includes DNS zones, DNS records, and Reverse Proxy Routes + tag counts.
	searchRec := getRequest(t, handler, "/api/v1/search?q=watch.media.lab", "", cookie)
	if searchRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/search: expected 200, got %d: %s", searchRec.Code, searchRec.Body.String())
	}
	var searchRes struct {
		Total    int `json:"total"`
		DNSZones []struct {
			Name string `json:"name"`
		} `json:"dns_zones"`
		DNSRecords []struct {
			FQDN          string `json:"fqdn"`
			ResolvedValue string `json:"resolved_value"`
			IPChanged     bool   `json:"ip_changed"`
		} `json:"dns_records"`
		ProxyRoutes []struct {
			Hostname         string `json:"hostname"`
			ResolvedUpstream string `json:"resolved_upstream"`
		} `json:"proxy_routes"`
	}
	if err := json.Unmarshal(searchRec.Body.Bytes(), &searchRes); err != nil {
		t.Fatalf("decode global search: %v", err)
	}
	if len(searchRes.DNSRecords) != 1 || searchRes.DNSRecords[0].FQDN != "watch.media.lab" || !searchRes.DNSRecords[0].IPChanged {
		t.Fatalf("expected impacted DNS record in global search, got %+v", searchRes.DNSRecords)
	}
	if len(searchRes.ProxyRoutes) != 2 || searchRes.ProxyRoutes[0].Hostname != "watch.media.lab" {
		t.Fatalf("expected 2 proxy routes in global search, got %+v", searchRes.ProxyRoutes)
	}

	tagSearchRec := getRequest(t, handler, "/api/v1/search?q=edge-proxy", "", cookie)
	if tagSearchRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/search tag: expected 200, got %d: %s", tagSearchRec.Code, tagSearchRec.Body.String())
	}
	var tagSearchRes struct {
		DNSZones []struct {
			Name string `json:"name"`
		} `json:"dns_zones"`
		Tags []struct {
			Name            string `json:"name"`
			DNSZoneCount    int    `json:"dns_zone_count"`
			ProxyRouteCount int    `json:"proxy_route_count"`
		} `json:"tags"`
	}
	_ = json.Unmarshal(tagSearchRec.Body.Bytes(), &tagSearchRes)
	if len(tagSearchRes.DNSZones) != 1 || tagSearchRes.DNSZones[0].Name != "media.lab" {
		t.Fatalf("expected media.lab zone matched by tag, got %+v", tagSearchRes.DNSZones)
	}
	if len(tagSearchRes.Tags) != 1 || tagSearchRes.Tags[0].DNSZoneCount != 1 || tagSearchRes.Tags[0].ProxyRouteCount != 1 {
		t.Fatalf("expected tag usage counts dns_zone_count=1, proxy_route_count=1, got %+v", tagSearchRes.Tags)
	}

	// 7. Update & Delete Proxy Route.
	if rec := patchJSON(t, handler, "/api/v1/proxy-routes/"+route.ID, map[string]any{
		"enabled":  false,
		"tls_mode": "custom",
	}, cookie); rec.Code != http.StatusOK {
		t.Fatalf("PATCH proxy route: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	if rec := deleteRequest(t, handler, "/api/v1/proxy-routes/"+route.ID, "", cookie); rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE proxy route: expected 204, got %d: %s", rec.Code, rec.Body.String())
	}
	if rec := getRequest(t, handler, "/api/v1/proxy-routes/"+route.ID, "", cookie); rec.Code != http.StatusNotFound {
		t.Fatalf("GET deleted proxy route: expected 404, got %d", rec.Code)
	}
}
