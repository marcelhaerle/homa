package api_test

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestDNSZonesAndRecordsCRUDValidationAndDynamicIPLinking(t *testing.T) {
	t.Parallel()

	handler := newTestHandler(t)
	cookie := bootstrapTestAdmin(t, handler)

	// Unauthenticated request rejected with 401.
	if rec := getRequest(t, handler, "/api/v1/dns/zones", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("GET /api/v1/dns/zones without auth: expected 401, got %d", rec.Code)
	}

	// Seed shared tag, node, IPv4 & IPv6 subnets, IP allocations, and a Service.
	tagRec := postJSON(t, handler, "/api/v1/tags", map[string]string{"name": "internal-dns", "color": "#4c8fd6"}, cookie)
	if tagRec.Code != http.StatusCreated {
		t.Fatalf("create tag: expected 201, got %d: %s", tagRec.Code, tagRec.Body.String())
	}
	var tag struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(tagRec.Body.Bytes(), &tag)

	nodeRec := postJSON(t, handler, "/api/v1/nodes", map[string]any{
		"name":      "pve-01",
		"node_type": "bare_metal",
		"status":    "active",
	}, cookie)
	if nodeRec.Code != http.StatusCreated {
		t.Fatalf("create node: expected 201, got %d: %s", nodeRec.Code, nodeRec.Body.String())
	}
	var node struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(nodeRec.Body.Bytes(), &node)

	subV4Rec := postJSON(t, handler, "/api/v1/subnets", map[string]any{
		"name":    "Management v4",
		"vlan_id": 10,
		"cidr":    "10.0.10.0/24",
		"gateway": "10.0.10.1",
	}, cookie)
	if subV4Rec.Code != http.StatusCreated {
		t.Fatalf("create v4 subnet: expected 201, got %d: %s", subV4Rec.Code, subV4Rec.Body.String())
	}
	var subV4 struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(subV4Rec.Body.Bytes(), &subV4)

	subV6Rec := postJSON(t, handler, "/api/v1/subnets", map[string]any{
		"name":    "Management v6",
		"vlan_id": 10,
		"cidr":    "fd00:10::/64",
		"gateway": "fd00:10::1",
	}, cookie)
	if subV6Rec.Code != http.StatusCreated {
		t.Fatalf("create v6 subnet: expected 201, got %d: %s", subV6Rec.Code, subV6Rec.Body.String())
	}
	var subV6 struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(subV6Rec.Body.Bytes(), &subV6)

	createIP := func(subnetID, addr string) string {
		rec := postJSON(t, handler, "/api/v1/ip-allocations", map[string]any{
			"subnet_id":       subnetID,
			"address":         addr,
			"allocation_type": "static",
			"node_id":         node.ID,
		}, cookie)
		if rec.Code != http.StatusCreated {
			t.Fatalf("allocate %s: expected 201, got %d: %s", addr, rec.Code, rec.Body.String())
		}
		var out struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return out.ID
	}

	ipV4Primary := createIP(subV4.ID, "10.0.10.10")
	ipV4Secondary := createIP(subV4.ID, "10.0.10.20")
	ipV6Primary := createIP(subV6.ID, "fd00:10::10")

	svcRec := postJSON(t, handler, "/api/v1/services", map[string]any{
		"name":             "Grafana",
		"node_id":          node.ID,
		"ip_allocation_id": ipV4Secondary,
		"port":             3000,
		"protocol":         "http",
		"app_type":         "grafana",
	}, cookie)
	if svcRec.Code != http.StatusCreated {
		t.Fatalf("create service: expected 201, got %d: %s", svcRec.Code, svcRec.Body.String())
	}
	var grafanaSvc struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(svcRec.Body.Bytes(), &grafanaSvc)

	svcNoIPRec := postJSON(t, handler, "/api/v1/services", map[string]any{
		"name":     "Unbound Worker",
		"node_id":  node.ID,
		"port":     9000,
		"protocol": "tcp",
	}, cookie)
	if svcNoIPRec.Code != http.StatusCreated {
		t.Fatalf("create unbound service: expected 201, got %d: %s", svcNoIPRec.Code, svcNoIPRec.Body.String())
	}
	var unboundSvc struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(svcNoIPRec.Body.Bytes(), &unboundSvc)

	// 1. Create DNS Zone (trailing dot & uppercase normalized).
	zoneRec := postJSON(t, handler, "/api/v1/dns/zones", map[string]any{
		"name":        "Homelab.Local.",
		"default_ttl": 300,
		"target_id":   "technitium-primary",
		"tag_ids":     []string{tag.ID},
		"notes":       "Internal lab authoritative zone.",
	}, cookie)
	if zoneRec.Code != http.StatusCreated {
		t.Fatalf("POST /api/v1/dns/zones: expected 201, got %d: %s", zoneRec.Code, zoneRec.Body.String())
	}
	var zone struct {
		ID                  string  `json:"id"`
		Name                string  `json:"name"`
		DefaultTTL          int     `json:"default_ttl"`
		TargetID            *string `json:"target_id"`
		RecordCount         int     `json:"record_count"`
		ImpactedRecordCount int     `json:"impacted_record_count"`
		Tags                []struct {
			ID string `json:"id"`
		} `json:"tags"`
	}
	if err := json.Unmarshal(zoneRec.Body.Bytes(), &zone); err != nil {
		t.Fatalf("decode zone: %v", err)
	}
	if zone.Name != "homelab.local" || zone.DefaultTTL != 300 || zone.TargetID == nil || *zone.TargetID != "technitium-primary" {
		t.Fatalf("unexpected created zone: %+v", zone)
	}
	if len(zone.Tags) != 1 || zone.Tags[0].ID != tag.ID {
		t.Fatalf("expected 1 tag on zone, got %+v", zone.Tags)
	}

	// Duplicate zone name returns 409 Conflict.
	dupZoneRec := postJSON(t, handler, "/api/v1/dns/zones", map[string]any{
		"name": "homelab.local",
	}, cookie)
	if dupZoneRec.Code != http.StatusConflict {
		t.Fatalf("duplicate zone: expected 409, got %d: %s", dupZoneRec.Code, dupZoneRec.Body.String())
	}

	// Invalid zone name returns 422.
	badZoneRec := postJSON(t, handler, "/api/v1/dns/zones", map[string]any{
		"name": "not a valid zone!",
	}, cookie)
	if badZoneRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid zone name: expected 422, got %d: %s", badZoneRec.Code, badZoneRec.Body.String())
	}

	// 2. Create DNS Records: IP-linked A, Service-linked A, IP-linked AAAA, static CNAME, TXT, SRV.
	ipLinkedARec := postJSON(t, handler, "/api/v1/dns/records", map[string]any{
		"zone_id":          zone.ID,
		"record_type":      "A",
		"name":             "pve-01",
		"ip_allocation_id": ipV4Primary,
		"managed":          true,
		"notes":            "Hypervisor primary A record",
	}, cookie)
	if ipLinkedARec.Code != http.StatusCreated {
		t.Fatalf("create IP-linked A record: expected 201, got %d: %s", ipLinkedARec.Code, ipLinkedARec.Body.String())
	}
	var ipRecord struct {
		ID                string `json:"id"`
		FQDN              string `json:"fqdn"`
		ResolvedValue     string `json:"resolved_value"`
		LastResolvedValue string `json:"last_resolved_value"`
		IPChanged         bool   `json:"ip_changed"`
		EffectiveTTL      int    `json:"effective_ttl"`
		Managed           bool   `json:"managed"`
	}
	_ = json.Unmarshal(ipLinkedARec.Body.Bytes(), &ipRecord)
	if ipRecord.FQDN != "pve-01.homelab.local" || ipRecord.ResolvedValue != "10.0.10.10" || ipRecord.IPChanged || ipRecord.EffectiveTTL != 300 || !ipRecord.Managed {
		t.Fatalf("unexpected IP-linked A record: %+v", ipRecord)
	}

	svcLinkedARec := postJSON(t, handler, "/api/v1/dns/records", map[string]any{
		"zone_id":     zone.ID,
		"record_type": "A",
		"name":        "grafana.homelab.local",
		"service_id":  grafanaSvc.ID,
		"ttl":         60,
		"managed":     true,
	}, cookie)
	if svcLinkedARec.Code != http.StatusCreated {
		t.Fatalf("create Service-linked A record: expected 201, got %d: %s", svcLinkedARec.Code, svcLinkedARec.Body.String())
	}
	var svcRecord struct {
		ID            string `json:"id"`
		Name          string `json:"name"`
		FQDN          string `json:"fqdn"`
		ResolvedValue string `json:"resolved_value"`
		EffectiveTTL  int    `json:"effective_ttl"`
	}
	_ = json.Unmarshal(svcLinkedARec.Body.Bytes(), &svcRecord)
	if svcRecord.Name != "grafana" || svcRecord.FQDN != "grafana.homelab.local" || svcRecord.ResolvedValue != "10.0.10.20" || svcRecord.EffectiveTTL != 60 {
		t.Fatalf("unexpected Service-linked A record: %+v", svcRecord)
	}

	v6Rec := postJSON(t, handler, "/api/v1/dns/records", map[string]any{
		"zone_id":          zone.ID,
		"record_type":      "AAAA",
		"name":             "pve-01",
		"ip_allocation_id": ipV6Primary,
		"managed":          true,
	}, cookie)
	if v6Rec.Code != http.StatusCreated {
		t.Fatalf("create AAAA record: expected 201, got %d: %s", v6Rec.Code, v6Rec.Body.String())
	}

	cnameRec := postJSON(t, handler, "/api/v1/dns/records", map[string]any{
		"zone_id":     zone.ID,
		"record_type": "CNAME",
		"name":        "metrics",
		"value":       "grafana.homelab.local.",
		"managed":     false,
	}, cookie)
	if cnameRec.Code != http.StatusCreated {
		t.Fatalf("create CNAME record: expected 201, got %d: %s", cnameRec.Code, cnameRec.Body.String())
	}

	txtRec := postJSON(t, handler, "/api/v1/dns/records", map[string]any{
		"zone_id":     zone.ID,
		"record_type": "TXT",
		"name":        "@",
		"value":       "v=spf1 -all",
	}, cookie)
	if txtRec.Code != http.StatusCreated {
		t.Fatalf("create TXT record: expected 201, got %d: %s", txtRec.Code, txtRec.Body.String())
	}

	srvRec := postJSON(t, handler, "/api/v1/dns/records", map[string]any{
		"zone_id":     zone.ID,
		"record_type": "SRV",
		"name":        "_http._tcp",
		"value":       "10 5 3000 grafana.homelab.local",
	}, cookie)
	if srvRec.Code != http.StatusCreated {
		t.Fatalf("create SRV record: expected 201, got %d: %s", srvRec.Code, srvRec.Body.String())
	}

	// 3. Reject malformed DNS record values and invalid dynamic links (422).
	invalidRecords := []struct {
		name string
		body map[string]any
	}{
		{
			name: "invalid IPv4 for A record",
			body: map[string]any{"zone_id": zone.ID, "record_type": "A", "name": "bad-a", "value": "999.10.0.1"},
		},
		{
			name: "IPv6 rejected for A record",
			body: map[string]any{"zone_id": zone.ID, "record_type": "A", "name": "v6-in-a", "value": "fd00:10::1"},
		},
		{
			name: "IPv4 rejected for AAAA record",
			body: map[string]any{"zone_id": zone.ID, "record_type": "AAAA", "name": "v4-in-aaaa", "value": "10.0.10.1"},
		},
		{
			name: "invalid IPv6 for AAAA record",
			body: map[string]any{"zone_id": zone.ID, "record_type": "AAAA", "name": "bad-aaaa", "value": "zzzz::1"},
		},
		{
			name: "malformed SRV record",
			body: map[string]any{"zone_id": zone.ID, "record_type": "SRV", "name": "_bad._tcp", "value": "not-an-srv"},
		},
		{
			name: "malformed CNAME record",
			body: map[string]any{"zone_id": zone.ID, "record_type": "CNAME", "name": "bad-cname", "value": "http://bad/path"},
		},
		{
			name: "IPv6 allocation linked to A record",
			body: map[string]any{"zone_id": zone.ID, "record_type": "A", "name": "wrong-family", "ip_allocation_id": ipV6Primary},
		},
		{
			name: "IPv4 allocation linked to AAAA record",
			body: map[string]any{"zone_id": zone.ID, "record_type": "AAAA", "name": "wrong-family-v6", "ip_allocation_id": ipV4Primary},
		},
		{
			name: "both ip_allocation_id and service_id set",
			body: map[string]any{"zone_id": zone.ID, "record_type": "A", "name": "both-links", "ip_allocation_id": ipV4Primary, "service_id": grafanaSvc.ID},
		},
		{
			name: "CNAME cannot link to IP allocation",
			body: map[string]any{"zone_id": zone.ID, "record_type": "CNAME", "name": "cname-ip", "ip_allocation_id": ipV4Primary},
		},
		{
			name: "Service without IP allocation rejected for A record",
			body: map[string]any{"zone_id": zone.ID, "record_type": "A", "name": "no-ip-svc", "service_id": unboundSvc.ID},
		},
	}

	for _, tc := range invalidRecords {
		rec := postJSON(t, handler, "/api/v1/dns/records", tc.body, cookie)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: expected 422, got %d: %s", tc.name, rec.Code, rec.Body.String())
		}
	}

	// 4. Dynamic IP change detection: update ipV4Primary from 10.0.10.10 -> 10.0.10.99.
	patchIPRec := patchJSON(t, handler, "/api/v1/ip-allocations/"+ipV4Primary, map[string]any{
		"address": "10.0.10.99",
	}, cookie)
	if patchIPRec.Code != http.StatusOK {
		t.Fatalf("PATCH ip allocation address: expected 200, got %d: %s", patchIPRec.Code, patchIPRec.Body.String())
	}

	var updatedIP struct {
		Address          string `json:"address"`
		ImpactedDNSCount int    `json:"impacted_dns_count"`
		DNSRecords       []struct {
			ID                string `json:"id"`
			FQDN              string `json:"fqdn"`
			ResolvedValue     string `json:"resolved_value"`
			LastResolvedValue string `json:"last_resolved_value"`
			IPChanged         bool   `json:"ip_changed"`
		} `json:"dns_records"`
	}
	if err := json.Unmarshal(patchIPRec.Body.Bytes(), &updatedIP); err != nil {
		t.Fatalf("decode updated IP: %v", err)
	}
	if updatedIP.Address != "10.0.10.99" || updatedIP.ImpactedDNSCount != 1 {
		t.Fatalf("expected updated IP with 1 impacted DNS record, got %+v", updatedIP)
	}
	if len(updatedIP.DNSRecords) != 1 || updatedIP.DNSRecords[0].ResolvedValue != "10.0.10.99" || updatedIP.DNSRecords[0].LastResolvedValue != "10.0.10.10" || !updatedIP.DNSRecords[0].IPChanged {
		t.Fatalf("expected impacted linked DNS record on IP response, got %+v", updatedIP.DNSRecords)
	}

	// Zone detail & impacted filter reflect the changed IP immediately.
	zoneDetailRec := getRequest(t, handler, "/api/v1/dns/zones/"+zone.ID, "", cookie)
	if zoneDetailRec.Code != http.StatusOK {
		t.Fatalf("GET zone detail: expected 200, got %d: %s", zoneDetailRec.Code, zoneDetailRec.Body.String())
	}
	_ = json.Unmarshal(zoneDetailRec.Body.Bytes(), &zone)
	if zone.RecordCount != 6 || zone.ImpactedRecordCount != 1 {
		t.Fatalf("expected record_count=6, impacted_record_count=1, got %+v", zone)
	}

	impactedRec := getRequest(t, handler, "/api/v1/dns/records?ip_changed=true", "", cookie)
	if impactedRec.Code != http.StatusOK {
		t.Fatalf("GET impacted dns records: expected 200, got %d: %s", impactedRec.Code, impactedRec.Body.String())
	}
	var impactedPage struct {
		Total int `json:"total"`
		Items []struct {
			ID            string `json:"id"`
			ResolvedValue string `json:"resolved_value"`
			IPChanged     bool   `json:"ip_changed"`
		} `json:"items"`
	}
	_ = json.Unmarshal(impactedRec.Body.Bytes(), &impactedPage)
	if impactedPage.Total != 1 || impactedPage.Items[0].ID != ipRecord.ID || impactedPage.Items[0].ResolvedValue != "10.0.10.99" || !impactedPage.Items[0].IPChanged {
		t.Fatalf("unexpected impacted dns records page: %+v", impactedPage)
	}

	// GET /api/v1/dns/records/{id} and PATCH /api/v1/dns/records/{id} (editing metadata preserves ip_changed).
	getRec := getRequest(t, handler, "/api/v1/dns/records/"+ipRecord.ID, "", cookie)
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET dns record detail: expected 200, got %d: %s", getRec.Code, getRec.Body.String())
	}
	_ = json.Unmarshal(getRec.Body.Bytes(), &ipRecord)
	if !ipRecord.IPChanged || ipRecord.ResolvedValue != "10.0.10.99" {
		t.Fatalf("expected GET dns record to show impacted 10.0.10.99, got %+v", ipRecord)
	}

	patchRec := patchJSON(t, handler, "/api/v1/dns/records/"+ipRecord.ID, map[string]any{
		"record_type":      "A",
		"ip_allocation_id": ipV4Primary,
		"ttl":              120,
		"managed":          false,
		"notes":            "Edited while impacted",
	}, cookie)
	if patchRec.Code != http.StatusOK {
		t.Fatalf("PATCH dns record metadata: expected 200, got %d: %s", patchRec.Code, patchRec.Body.String())
	}
	_ = json.Unmarshal(patchRec.Body.Bytes(), &ipRecord)
	if !ipRecord.IPChanged || ipRecord.EffectiveTTL != 120 || ipRecord.Managed {
		t.Fatalf("expected PATCH metadata to preserve ip_changed=true and update ttl/managed, got %+v", ipRecord)
	}

	// Acknowledge IP change syncs last_resolved_value and clears ip_changed.
	ackRec := postJSON(t, handler, "/api/v1/dns/records/"+ipRecord.ID+"/acknowledge", map[string]any{}, cookie)
	if ackRec.Code != http.StatusOK {
		t.Fatalf("POST acknowledge dns record: expected 200, got %d: %s", ackRec.Code, ackRec.Body.String())
	}
	_ = json.Unmarshal(ackRec.Body.Bytes(), &ipRecord)
	if ipRecord.IPChanged || ipRecord.LastResolvedValue != "10.0.10.99" || ipRecord.ResolvedValue != "10.0.10.99" {
		t.Fatalf("expected acknowledged record to clear ip_changed, got %+v", ipRecord)
	}

	// Changing ipV4Secondary impacts the Service-linked DNS record and shows on Service detail.
	if rec := patchJSON(t, handler, "/api/v1/ip-allocations/"+ipV4Secondary, map[string]any{"address": "10.0.10.22"}, cookie); rec.Code != http.StatusOK {
		t.Fatalf("PATCH ipV4Secondary: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	svcDetailRec := getRequest(t, handler, "/api/v1/services/"+grafanaSvc.ID, "", cookie)
	if svcDetailRec.Code != http.StatusOK {
		t.Fatalf("GET service detail: expected 200, got %d: %s", svcDetailRec.Code, svcDetailRec.Body.String())
	}
	var svcDetail struct {
		DNSRecords []struct {
			ID                string `json:"id"`
			FQDN              string `json:"fqdn"`
			ResolvedValue     string `json:"resolved_value"`
			LastResolvedValue string `json:"last_resolved_value"`
			IPChanged         bool   `json:"ip_changed"`
		} `json:"dns_records"`
	}
	_ = json.Unmarshal(svcDetailRec.Body.Bytes(), &svcDetail)
	if len(svcDetail.DNSRecords) != 1 || svcDetail.DNSRecords[0].ResolvedValue != "10.0.10.22" || !svcDetail.DNSRecords[0].IPChanged {
		t.Fatalf("expected service detail to include impacted DNS record, got %+v", svcDetail.DNSRecords)
	}

	// Update and Delete DNS Zone / Record lifecycle.
	if rec := patchJSON(t, handler, "/api/v1/dns/zones/"+zone.ID, map[string]any{
		"default_ttl": 600,
		"notes":       "Updated zone notes",
	}, cookie); rec.Code != http.StatusOK {
		t.Fatalf("PATCH dns zone: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	if rec := deleteRequest(t, handler, "/api/v1/dns/records/"+ipRecord.ID, "", cookie); rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE dns record: expected 204, got %d: %s", rec.Code, rec.Body.String())
	}

	if rec := deleteRequest(t, handler, "/api/v1/dns/zones/"+zone.ID, "", cookie); rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE dns zone: expected 204, got %d: %s", rec.Code, rec.Body.String())
	}

	if rec := getRequest(t, handler, "/api/v1/dns/zones/"+zone.ID, "", cookie); rec.Code != http.StatusNotFound {
		t.Fatalf("GET deleted dns zone: expected 404, got %d", rec.Code)
	}
}
