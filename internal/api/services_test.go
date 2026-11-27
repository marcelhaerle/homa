package api_test

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestServicesCRUDValidationRelationshipIntegrityAndFiltering(t *testing.T) {
	t.Parallel()

	handler := newTestHandler(t)
	cookie := bootstrapTestAdmin(t, handler)

	// Unauthenticated request is rejected with 401.
	if rec := getRequest(t, handler, "/api/v1/services", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("GET /api/v1/services without auth: expected 401, got %d", rec.Code)
	}

	// Seed shared tags, two Nodes, a Subnet, and three IP Allocations (nodeA, nodeB, unassigned VIP).
	createTag := func(name, color string) string {
		rec := postJSON(t, handler, "/api/v1/tags", map[string]string{
			"name":  name,
			"color": color,
		}, cookie)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create tag %s: expected 201, got %d: %s", name, rec.Code, rec.Body.String())
		}
		var out struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return out.ID
	}

	tagCore := createTag("core", "#4c8fd6")
	tagMedia := createTag("media", "#3ea875")

	createNode := func(name, nodeType string) string {
		rec := postJSON(t, handler, "/api/v1/nodes", map[string]any{
			"name":      name,
			"node_type": nodeType,
			"status":    "active",
		}, cookie)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create node %s: expected 201, got %d: %s", name, rec.Code, rec.Body.String())
		}
		var out struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return out.ID
	}

	nodePVE := createNode("pve-01", "bare_metal")
	nodeNAS := createNode("truenas-01", "appliance")

	subRec := postJSON(t, handler, "/api/v1/subnets", map[string]any{
		"name":    "Management LAN",
		"vlan_id": 10,
		"cidr":    "10.0.10.0/24",
		"gateway": "10.0.10.1",
	}, cookie)
	if subRec.Code != http.StatusCreated {
		t.Fatalf("create subnet: expected 201, got %d: %s", subRec.Code, subRec.Body.String())
	}
	var subnet struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(subRec.Body.Bytes(), &subnet)

	createIP := func(address string, nodeID *string, allocType string) string {
		body := map[string]any{
			"subnet_id":       subnet.ID,
			"address":         address,
			"allocation_type": allocType,
		}
		if nodeID != nil {
			body["node_id"] = *nodeID
		}
		rec := postJSON(t, handler, "/api/v1/ip-allocations", body, cookie)
		if rec.Code != http.StatusCreated {
			t.Fatalf("allocate %s: expected 201, got %d: %s", address, rec.Code, rec.Body.String())
		}
		var out struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return out.ID
	}

	ipPVE := createIP("10.0.10.10", &nodePVE, "static")
	ipNAS := createIP("10.0.10.20", &nodeNAS, "static")
	ipVIP := createIP("10.0.10.50", nil, "vip")

	// Create Service bound to nodePVE and its matching IP allocation ipPVE.
	createRec := postJSON(t, handler, "/api/v1/services", map[string]any{
		"name":             "Proxmox VE UI",
		"node_id":          nodePVE,
		"ip_allocation_id": ipPVE,
		"port":             8006,
		"protocol":         "https",
		"url":              "https://pve-01.homelab.local:8006",
		"app_type":         "proxmox",
		"status":           "active",
		"tag_ids":          []string{tagCore},
		"notes":            "## Proxmox\n\nCluster web console on **port 8006**.",
	}, cookie)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("POST /api/v1/services: expected 201, got %d: %s", createRec.Code, createRec.Body.String())
	}

	var pveSvc struct {
		ID             string  `json:"id"`
		Name           string  `json:"name"`
		NodeID         string  `json:"node_id"`
		NodeName       string  `json:"node_name"`
		IPAllocationID *string `json:"ip_allocation_id"`
		IPAddress      string  `json:"ip_address"`
		SubnetID       string  `json:"subnet_id"`
		SubnetName     string  `json:"subnet_name"`
		Port           *int    `json:"port"`
		Protocol       string  `json:"protocol"`
		URL            string  `json:"url"`
		AppType        string  `json:"app_type"`
		Status         string  `json:"status"`
		Notes          string  `json:"notes"`
		Tags           []struct {
			ID string `json:"id"`
		} `json:"tags"`
	}
	if err := json.Unmarshal(createRec.Body.Bytes(), &pveSvc); err != nil {
		t.Fatalf("decode service: %v", err)
	}
	if pveSvc.ID == "" || pveSvc.Name != "Proxmox VE UI" || pveSvc.NodeName != "pve-01" {
		t.Fatalf("unexpected service identity: %+v", pveSvc)
	}
	if pveSvc.IPAllocationID == nil || *pveSvc.IPAllocationID != ipPVE || pveSvc.IPAddress != "10.0.10.10" {
		t.Fatalf("unexpected service IP linkage: %+v", pveSvc)
	}
	if pveSvc.Port == nil || *pveSvc.Port != 8006 || pveSvc.Protocol != "https" || pveSvc.AppType != "proxmox" {
		t.Fatalf("unexpected service endpoint fields: %+v", pveSvc)
	}
	if len(pveSvc.Tags) != 1 || pveSvc.Tags[0].ID != tagCore {
		t.Fatalf("expected 1 core tag, got %+v", pveSvc.Tags)
	}

	// GET /api/v1/services/{id} returns 200 OK with full enriched details.
	detailRec := getRequest(t, handler, "/api/v1/services/"+pveSvc.ID, "", cookie)
	if detailRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/services/{id}: expected 200, got %d: %s", detailRec.Code, detailRec.Body.String())
	}
	var detailSvc struct {
		ID         string `json:"id"`
		Name       string `json:"name"`
		IPAddress  string `json:"ip_address"`
		SubnetName string `json:"subnet_name"`
	}
	if err := json.Unmarshal(detailRec.Body.Bytes(), &detailSvc); err != nil {
		t.Fatalf("decode service detail: %v", err)
	}
	if detailSvc.ID != pveSvc.ID || detailSvc.IPAddress != "10.0.10.10" || detailSvc.SubnetName != "Management LAN" {
		t.Fatalf("unexpected service detail: %+v", detailSvc)
	}

	// Create Service on nodePVE linked to an UNBOUND (floating VIP) IP allocation -> allowed.
	vipSvcRec := postJSON(t, handler, "/api/v1/services", map[string]any{
		"name":             "Technitium DNS",
		"node_id":          nodePVE,
		"ip_allocation_id": ipVIP,
		"port":             53,
		"protocol":         "udp",
		"url":              "/admin",
		"app_type":         "technitium",
		"status":           "active",
		"tag_ids":          []string{tagCore},
	}, cookie)
	if vipSvcRec.Code != http.StatusCreated {
		t.Fatalf("service with unbound VIP: expected 201, got %d: %s", vipSvcRec.Code, vipSvcRec.Body.String())
	}

	// Create Service on nodeNAS with no linked IP allocation -> allowed.
	nasSvcRec := postJSON(t, handler, "/api/v1/services", map[string]any{
		"name":     "Jellyfin",
		"node_id":  nodeNAS,
		"port":     8096,
		"protocol": "http",
		"url":      "http://10.0.10.20:8096",
		"app_type": "jellyfin",
		"status":   "degraded",
		"tag_ids":  []string{tagMedia},
	}, cookie)
	if nasSvcRec.Code != http.StatusCreated {
		t.Fatalf("service on nodeNAS: expected 201, got %d: %s", nasSvcRec.Code, nasSvcRec.Body.String())
	}
	var nasSvc struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(nasSvcRec.Body.Bytes(), &nasSvc)

	// Validation & relationship integrity checks (422):
	validationCases := []struct {
		name string
		body map[string]any
	}{
		{
			name: "IP allocation belongs to a different node",
			body: map[string]any{
				"name":             "Mismatched IP Service",
				"node_id":          nodePVE,
				"ip_allocation_id": ipNAS,
				"port":             443,
				"protocol":         "https",
			},
		},
		{
			name: "unknown node_id",
			body: map[string]any{
				"name":     "Orphan Service",
				"node_id":  "nonexistent-node-id",
				"port":     8080,
				"protocol": "http",
			},
		},
		{
			name: "unknown ip_allocation_id",
			body: map[string]any{
				"name":             "Bad IP Service",
				"node_id":          nodePVE,
				"ip_allocation_id": "nonexistent-ip-id",
				"port":             8080,
				"protocol":         "http",
			},
		},
		{
			name: "port zero rejected",
			body: map[string]any{
				"name":     "Zero Port",
				"node_id":  nodePVE,
				"port":     0,
				"protocol": "tcp",
			},
		},
		{
			name: "port above 65535 rejected",
			body: map[string]any{
				"name":     "Overflow Port",
				"node_id":  nodePVE,
				"port":     70000,
				"protocol": "tcp",
			},
		},
		{
			name: "negative port rejected",
			body: map[string]any{
				"name":     "Negative Port",
				"node_id":  nodePVE,
				"port":     -1,
				"protocol": "tcp",
			},
		},
		{
			name: "unsafe javascript URL rejected",
			body: map[string]any{
				"name":     "XSS URL",
				"node_id":  nodePVE,
				"port":     443,
				"protocol": "https",
				"url":      "javascript:alert(1)",
			},
		},
	}

	for _, tc := range validationCases {
		rec := postJSON(t, handler, "/api/v1/services", tc.body, cookie)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: expected 422, got %d: %s", tc.name, rec.Code, rec.Body.String())
		}
	}

	// Updating service to switch node while keeping an IP bound to the old node must fail with 422.
	badMoveRec := patchJSON(t, handler, "/api/v1/services/"+pveSvc.ID, map[string]any{
		"node_id": nodeNAS,
	}, cookie)
	if badMoveRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("PATCH service to node conflicting with bound IP: expected 422, got %d: %s", badMoveRec.Code, badMoveRec.Body.String())
	}

	// Updating an IP allocation to bind it to another node while a service on nodePVE uses it must fail with 422.
	badRebindIPRec := patchJSON(t, handler, "/api/v1/ip-allocations/"+ipPVE, map[string]any{
		"node_id": nodeNAS,
	}, cookie)
	if badRebindIPRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("PATCH IP allocation to node conflicting with linked service: expected 422, got %d: %s", badRebindIPRec.Code, badRebindIPRec.Body.String())
	}

	// Node detail page returns all Services running on nodePVE.
	nodeDetailRec := getRequest(t, handler, "/api/v1/nodes/"+nodePVE, "", cookie)
	if nodeDetailRec.Code != http.StatusOK {
		t.Fatalf("GET node detail: expected 200, got %d: %s", nodeDetailRec.Code, nodeDetailRec.Body.String())
	}
	var nodeDetail struct {
		Services []struct {
			ID        string `json:"id"`
			Name      string `json:"name"`
			IPAddress string `json:"ip_address"`
			Port      *int   `json:"port"`
			Protocol  string `json:"protocol"`
			URL       string `json:"url"`
			AppType   string `json:"app_type"`
			Status    string `json:"status"`
		} `json:"services"`
	}
	if err := json.Unmarshal(nodeDetailRec.Body.Bytes(), &nodeDetail); err != nil {
		t.Fatalf("decode node detail: %v", err)
	}
	if len(nodeDetail.Services) != 2 {
		t.Fatalf("expected 2 services on nodePVE detail, got %+v", nodeDetail.Services)
	}

	// Services directory filtering by node, status, protocol, app_type, tag_id, and search + sorting.
	type serviceList struct {
		Items []struct {
			ID       string `json:"id"`
			Name     string `json:"name"`
			Port     *int   `json:"port"`
			Protocol string `json:"protocol"`
			AppType  string `json:"app_type"`
			Status   string `json:"status"`
		} `json:"items"`
		Total    int      `json:"total"`
		AppTypes []string `json:"app_types"`
	}
	queryServices := func(q string) serviceList {
		rec := getRequest(t, handler, "/api/v1/services"+q, "", cookie)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/v1/services%s: expected 200, got %d: %s", q, rec.Code, rec.Body.String())
		}
		var out serviceList
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode services list: %v", err)
		}
		return out
	}

	all := queryServices("")
	if all.Total != 3 || len(all.AppTypes) != 3 {
		t.Fatalf("expected 3 services and 3 app_types, got total=%d app_types=%v", all.Total, all.AppTypes)
	}
	if res := queryServices("?node_id=" + nodeNAS); res.Total != 1 || res.Items[0].Name != "Jellyfin" {
		t.Fatalf("filter by node_id: got %+v", res)
	}
	if res := queryServices("?status=degraded"); res.Total != 1 || res.Items[0].Name != "Jellyfin" {
		t.Fatalf("filter by status: got %+v", res)
	}
	if res := queryServices("?protocol=udp"); res.Total != 1 || res.Items[0].Name != "Technitium DNS" {
		t.Fatalf("filter by protocol: got %+v", res)
	}
	if res := queryServices("?app_type=proxmox"); res.Total != 1 || res.Items[0].Name != "Proxmox VE UI" {
		t.Fatalf("filter by app_type: got %+v", res)
	}
	if res := queryServices("?tag_id=" + tagMedia); res.Total != 1 || res.Items[0].Name != "Jellyfin" {
		t.Fatalf("filter by tag_id: got %+v", res)
	}
	if res := queryServices("?search=8006"); res.Total != 1 || res.Items[0].Name != "Proxmox VE UI" {
		t.Fatalf("search by port: got %+v", res)
	}
	if res := queryServices("?sort_by=port&sort_dir=asc"); len(res.Items) != 3 || *res.Items[0].Port != 53 || *res.Items[2].Port != 8096 {
		t.Fatalf("sort by port asc: got %+v", res.Items)
	}
	if page1 := queryServices("?sort_by=name&sort_dir=asc&page=1&page_size=2"); page1.Total != 3 || len(page1.Items) != 2 {
		t.Fatalf("pagination page 1: expected 2 of 3 items, got %+v", page1)
	}
	if page2 := queryServices("?sort_by=name&sort_dir=asc&page=2&page_size=2"); page2.Total != 3 || len(page2.Items) != 1 {
		t.Fatalf("pagination page 2: expected 1 of 3 items, got %+v", page2)
	}

	// Update service fields, tags, and unlink IP cleanly.
	patchRec := patchJSON(t, handler, "/api/v1/services/"+pveSvc.ID, map[string]any{
		"name":             "Proxmox VE Cluster",
		"status":           "maintenance",
		"ip_allocation_id": "",
		"notes":            "Updated cluster notes.",
	}, cookie)
	if patchRec.Code != http.StatusOK {
		t.Fatalf("PATCH service: expected 200, got %d: %s", patchRec.Code, patchRec.Body.String())
	}
	var updatedSvc struct {
		Name           string  `json:"name"`
		Status         string  `json:"status"`
		IPAllocationID *string `json:"ip_allocation_id"`
		Notes          string  `json:"notes"`
	}
	_ = json.Unmarshal(patchRec.Body.Bytes(), &updatedSvc)
	if updatedSvc.Name != "Proxmox VE Cluster" || updatedSvc.Status != "maintenance" || updatedSvc.IPAllocationID != nil || updatedSvc.Notes != "Updated cluster notes." {
		t.Fatalf("unexpected updated service: %+v", updatedSvc)
	}

	// Delete service returns 204 and GET returns 404.
	delRec := deleteRequest(t, handler, "/api/v1/services/"+nasSvc.ID, "", cookie)
	if delRec.Code != http.StatusNoContent {
		t.Fatalf("DELETE service: expected 204, got %d: %s", delRec.Code, delRec.Body.String())
	}
	if getRec := getRequest(t, handler, "/api/v1/services/"+nasSvc.ID, "", cookie); getRec.Code != http.StatusNotFound {
		t.Fatalf("GET deleted service: expected 404, got %d", getRec.Code)
	}

	// Read-only API token can read services but receives 403 on writes.
	tokRec := postJSON(t, handler, "/api/v1/auth/tokens", map[string]any{
		"name":   "Services Reader",
		"scopes": []string{"read"},
	}, cookie)
	var tokOut struct {
		Secret string `json:"secret"`
	}
	_ = json.Unmarshal(tokRec.Body.Bytes(), &tokOut)

	if rec := getRequest(t, handler, "/api/v1/services", tokOut.Secret); rec.Code != http.StatusOK {
		t.Fatalf("read token GET /api/v1/services: expected 200, got %d", rec.Code)
	}
	if rec := postJSONWithBearer(t, handler, "/api/v1/services", map[string]any{
		"name":     "Blocked Service",
		"node_id":  nodePVE,
		"port":     443,
		"protocol": "https",
	}, tokOut.Secret); rec.Code != http.StatusForbidden {
		t.Fatalf("read token POST /api/v1/services: expected 403, got %d", rec.Code)
	}
}

func TestGlobalSearchCrossEntityRelevance(t *testing.T) {
	t.Parallel()

	handler := newTestHandler(t)
	cookie := bootstrapTestAdmin(t, handler)

	if rec := getRequest(t, handler, "/api/v1/search?q=pve", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("GET /api/v1/search without auth: expected 401, got %d", rec.Code)
	}

	// Seed tags, nodes, subnets, IP allocations (IP + MAC), and services (name, port, URL, app_type).
	createTag := func(name string) string {
		rec := postJSON(t, handler, "/api/v1/tags", map[string]string{"name": name}, cookie)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create tag %s: %d %s", name, rec.Code, rec.Body.String())
		}
		var out struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return out.ID
	}
	tagObservability := createTag("observability")
	tagCore := createTag("core-lab")

	createNode := func(name, nodeType, notes string, tagIDs []string) string {
		rec := postJSON(t, handler, "/api/v1/nodes", map[string]any{
			"name":      name,
			"node_type": nodeType,
			"status":    "active",
			"notes":     notes,
			"tag_ids":   tagIDs,
		}, cookie)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create node %s: %d %s", name, rec.Code, rec.Body.String())
		}
		var out struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return out.ID
	}
	nodePrimary := createNode("pve-01", "bare_metal", "Primary hypervisor hosting grafana stack", []string{tagCore})
	nodeSecondary := createNode("backup-pve-02", "bare_metal", "Secondary backup host", nil)
	nodeExact := createNode("pve", "appliance", "Exact pve cluster gateway", nil)

	subRec := postJSON(t, handler, "/api/v1/subnets", map[string]any{
		"name":        "Core Lab VLAN",
		"vlan_id":     42,
		"cidr":        "10.42.0.0/24",
		"gateway":     "10.42.0.1",
		"description": "Primary homelab management subnet",
		"tag_ids":     []string{tagCore},
	}, cookie)
	if subRec.Code != http.StatusCreated {
		t.Fatalf("create subnet: %d %s", subRec.Code, subRec.Body.String())
	}
	var subnet struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(subRec.Body.Bytes(), &subnet)

	ipRec := postJSON(t, handler, "/api/v1/ip-allocations", map[string]any{
		"subnet_id":       subnet.ID,
		"address":         "10.42.0.15",
		"mac_address":     "aa:bb:cc:11:22:33",
		"allocation_type": "static",
		"node_id":         nodePrimary,
	}, cookie)
	if ipRec.Code != http.StatusCreated {
		t.Fatalf("create ip: %d %s", ipRec.Code, ipRec.Body.String())
	}
	var alloc struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(ipRec.Body.Bytes(), &alloc)

	createSvc := func(body map[string]any) {
		rec := postJSON(t, handler, "/api/v1/services", body, cookie)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create service: %d %s", rec.Code, rec.Body.String())
		}
	}
	createSvc(map[string]any{
		"name":             "Grafana",
		"node_id":          nodePrimary,
		"ip_allocation_id": alloc.ID,
		"port":             3000,
		"protocol":         "https",
		"url":              "https://metrics.homelab.local/dashboards",
		"app_type":         "grafana",
		"status":           "active",
		"tag_ids":          []string{tagObservability},
	})
	createSvc(map[string]any{
		"name":     "Grafana Alloy",
		"node_id":  nodeSecondary,
		"port":     12345,
		"protocol": "http",
		"url":      "http://10.42.0.99:12345",
		"app_type": "alloy",
		"status":   "active",
	})

	type searchResp struct {
		Query string `json:"query"`
		Total int    `json:"total"`
		Nodes []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"nodes"`
		Subnets []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
			CIDR string `json:"cidr"`
		} `json:"subnets"`
		IPAllocations []struct {
			ID         string `json:"id"`
			SubnetID   string `json:"subnet_id"`
			Address    string `json:"address"`
			MACAddress string `json:"mac_address"`
		} `json:"ip_allocations"`
		Services []struct {
			ID       string `json:"id"`
			Name     string `json:"name"`
			NodeID   string `json:"node_id"`
			NodeName string `json:"node_name"`
			Port     *int   `json:"port"`
			URL      string `json:"url"`
		} `json:"services"`
		Tags []struct {
			ID           string `json:"id"`
			Name         string `json:"name"`
			NodeCount    int    `json:"node_count"`
			SubnetCount  int    `json:"subnet_count"`
			ServiceCount int    `json:"service_count"`
		} `json:"tags"`
	}

	runSearch := func(q string) searchResp {
		rec := getRequest(t, handler, "/api/v1/search"+q, "", cookie)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/v1/search%s: expected 200, got %d: %s", q, rec.Code, rec.Body.String())
		}
		var out searchResp
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode search response: %v", err)
		}
		return out
	}

	// Empty query returns empty grouped results with total 0.
	empty := runSearch("?q=")
	if empty.Total != 0 || len(empty.Nodes) != 0 || len(empty.Services) != 0 {
		t.Fatalf("expected empty search result, got %+v", empty)
	}

	// Node relevance ranking: exact ("pve") -> prefix ("pve-01") -> substring ("backup-pve-02").
	pveRes := runSearch("?q=pve")
	if len(pveRes.Nodes) != 3 ||
		pveRes.Nodes[0].ID != nodeExact ||
		pveRes.Nodes[1].ID != nodePrimary ||
		pveRes.Nodes[2].ID != nodeSecondary {
		t.Fatalf("expected ranked nodes [pve, pve-01, backup-pve-02], got %+v", pveRes.Nodes)
	}

	// Cross-entity query "grafana": ranks exact service "Grafana" ahead of "Grafana Alloy", and finds nodePrimary via notes.
	grafRes := runSearch("?q=grafana")
	if len(grafRes.Services) != 2 || grafRes.Services[0].Name != "Grafana" || grafRes.Services[1].Name != "Grafana Alloy" {
		t.Fatalf("expected ranked services [Grafana, Grafana Alloy], got %+v", grafRes.Services)
	}
	if len(grafRes.Nodes) != 1 || grafRes.Nodes[0].ID != nodePrimary {
		t.Fatalf("expected nodePrimary via notes match, got %+v", grafRes.Nodes)
	}

	// Search by service port ("3000") and service URL ("metrics.homelab.local").
	if res := runSearch("?q=3000"); len(res.Services) != 1 || res.Services[0].Name != "Grafana" {
		t.Fatalf("search by port 3000: got %+v", res.Services)
	}
	if res := runSearch("?q=metrics.homelab.local"); len(res.Services) != 1 || res.Services[0].Name != "Grafana" {
		t.Fatalf("search by URL: got %+v", res.Services)
	}

	// Search by IP address ("10.42.0.15") and normalized MAC ("AA-BB-CC-11") returns IP Allocation (and Subnet for CIDR prefix).
	if res := runSearch("?q=10.42.0.15"); len(res.IPAllocations) != 1 || res.IPAllocations[0].Address != "10.42.0.15" || res.IPAllocations[0].SubnetID != subnet.ID {
		t.Fatalf("search by IP: got %+v", res.IPAllocations)
	}
	if res := runSearch("?q=AA-BB-CC-11"); len(res.IPAllocations) != 1 || res.IPAllocations[0].MACAddress != "aa:bb:cc:11:22:33" {
		t.Fatalf("search by MAC with dashes: got %+v", res.IPAllocations)
	}

	// Search by Subnet CIDR ("10.42.0.0/24") and Tag name ("observability").
	if res := runSearch("?q=10.42.0.0/24"); len(res.Subnets) != 1 || res.Subnets[0].ID != subnet.ID {
		t.Fatalf("search by subnet CIDR: got %+v", res.Subnets)
	}
	if res := runSearch("?q=observability"); len(res.Tags) != 1 || res.Tags[0].ID != tagObservability || res.Tags[0].ServiceCount != 1 || res.Tags[0].NodeCount != 0 {
		t.Fatalf("search by tag name: got %+v", res.Tags)
	}

	// Per-group limit caps returned hits per category.
	limited := runSearch("?q=pve&limit=2")
	if len(limited.Nodes) != 2 || limited.Nodes[0].ID != nodeExact || limited.Nodes[1].ID != nodePrimary {
		t.Fatalf("expected limit=2 top nodes [pve, pve-01], got %+v", limited.Nodes)
	}
}
