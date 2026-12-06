package api_test

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestSubnetsCRUDCIDRValidationOverlapAndUtilization(t *testing.T) {
	t.Parallel()

	handler := newTestHandler(t)
	cookie := bootstrapTestAdmin(t, handler)

	// Unauthenticated request is rejected with 401.
	if rec := getRequest(t, handler, "/api/v1/subnets", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("GET /api/v1/subnets without auth: expected 401, got %d", rec.Code)
	}

	// Create a shared tag for subnets.
	tagRec := postJSON(t, handler, "/api/v1/tags", map[string]string{
		"name":  "core-net",
		"color": "#4c8fd6",
	}, cookie)
	if tagRec.Code != http.StatusCreated {
		t.Fatalf("create tag: expected 201, got %d: %s", tagRec.Code, tagRec.Body.String())
	}
	var tag struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(tagRec.Body.Bytes(), &tag)

	// Create IPv4 subnet with VLAN, gateway, DHCP range, tags, and Markdown notes.
	v4Rec := postJSON(t, handler, "/api/v1/subnets", map[string]any{
		"name":        "Management LAN",
		"vlan_id":     10,
		"cidr":        "10.0.10.0/24",
		"gateway":     "10.0.10.1",
		"dhcp_start":  "10.0.10.100",
		"dhcp_end":    "10.0.10.199",
		"description": "Core management VLAN",
		"tag_ids":     []string{tag.ID},
		"notes":       "## VLAN 10\n\nSwitch trunked to **pve-01**.",
	}, cookie)
	if v4Rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/v1/subnets (IPv4): expected 201, got %d: %s", v4Rec.Code, v4Rec.Body.String())
	}

	var v4Subnet struct {
		ID          string `json:"id"`
		Name        string `json:"name"`
		VLANID      *int   `json:"vlan_id"`
		CIDR        string `json:"cidr"`
		IPVersion   int    `json:"ip_version"`
		Gateway     string `json:"gateway"`
		DHCPStart   string `json:"dhcp_start"`
		DHCPEnd     string `json:"dhcp_end"`
		Description string `json:"description"`
		Notes       string `json:"notes"`
		Tags        []struct {
			ID string `json:"id"`
		} `json:"tags"`
		Utilization struct {
			AllocatedCount     int     `json:"allocated_count"`
			TotalUsable        string  `json:"total_usable"`
			AvailableCount     string  `json:"available_count"`
			UtilizationPercent float64 `json:"utilization_percent"`
			DHCPPoolSize       string  `json:"dhcp_pool_size"`
			DHCPAllocatedCount int     `json:"dhcp_allocated_count"`
		} `json:"utilization"`
	}
	if err := json.Unmarshal(v4Rec.Body.Bytes(), &v4Subnet); err != nil {
		t.Fatalf("decode IPv4 subnet: %v", err)
	}
	if v4Subnet.ID == "" || v4Subnet.CIDR != "10.0.10.0/24" || v4Subnet.IPVersion != 4 {
		t.Fatalf("unexpected IPv4 subnet: %+v", v4Subnet)
	}
	if v4Subnet.VLANID == nil || *v4Subnet.VLANID != 10 {
		t.Fatalf("expected vlan_id=10, got %v", v4Subnet.VLANID)
	}
	if len(v4Subnet.Tags) != 1 || v4Subnet.Tags[0].ID != tag.ID {
		t.Fatalf("expected 1 tag, got %+v", v4Subnet.Tags)
	}
	if v4Subnet.Utilization.TotalUsable != "254" || v4Subnet.Utilization.AvailableCount != "253" ||
		v4Subnet.Utilization.AllocatedCount != 0 || v4Subnet.Utilization.DHCPPoolSize != "100" {
		t.Fatalf("unexpected IPv4 utilization: %+v", v4Subnet.Utilization)
	}

	// IPv6 gateway outside CIDR (fd00:0:0:11::1 is not in fd00:0:0:10::/64) -> rejected with 422.
	v6Rec := postJSON(t, handler, "/api/v1/subnets", map[string]any{
		"name":       "Lab IPv6 ULA",
		"vlan_id":    10,
		"cidr":       "fd00:0000:0000:0010::/64",
		"gateway":    "fd00:0:0:11::1",
		"dhcp_start": "fd00:0:0:10::100",
		"dhcp_end":   "fd00:0:0:10::1ff",
	}, cookie)
	if v6Rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("IPv6 gateway outside CIDR: expected 422, got %d: %s", v6Rec.Code, v6Rec.Body.String())
	}

	v6ValidRec := postJSON(t, handler, "/api/v1/subnets", map[string]any{
		"name":       "Lab IPv6 ULA",
		"vlan_id":    10,
		"cidr":       "fd00:0000:0000:0010::/64",
		"gateway":    "fd00:0:0:10::1",
		"dhcp_start": "fd00:0:0:10::100",
		"dhcp_end":   "fd00:0:0:10::1ff",
	}, cookie)
	if v6ValidRec.Code != http.StatusCreated {
		t.Fatalf("POST /api/v1/subnets (IPv6): expected 201, got %d: %s", v6ValidRec.Code, v6ValidRec.Body.String())
	}
	var v6Subnet struct {
		ID          string `json:"id"`
		CIDR        string `json:"cidr"`
		IPVersion   int    `json:"ip_version"`
		Utilization struct {
			TotalUsable  string `json:"total_usable"`
			DHCPPoolSize string `json:"dhcp_pool_size"`
		} `json:"utilization"`
	}
	_ = json.Unmarshal(v6ValidRec.Body.Bytes(), &v6Subnet)
	if v6Subnet.CIDR != "fd00:0:0:10::/64" || v6Subnet.IPVersion != 6 {
		t.Fatalf("unexpected IPv6 subnet: %+v", v6Subnet)
	}
	if v6Subnet.Utilization.TotalUsable != "18446744073709551615" || v6Subnet.Utilization.DHCPPoolSize != "256" {
		t.Fatalf("unexpected IPv6 utilization: %+v", v6Subnet.Utilization)
	}

	// Validation failures:
	validationCases := []struct {
		name string
		body map[string]any
	}{
		{
			name: "invalid CIDR syntax",
			body: map[string]any{"name": "Bad CIDR", "cidr": "10.0.999.0/24"},
		},
		{
			name: "CIDR with host bits set",
			body: map[string]any{"name": "Host Bits", "cidr": "10.0.20.5/24"},
		},
		{
			name: "gateway outside subnet",
			body: map[string]any{"name": "Bad GW", "cidr": "10.0.20.0/24", "gateway": "10.0.21.1"},
		},
		{
			name: "gateway is broadcast address",
			body: map[string]any{"name": "Broadcast GW", "cidr": "10.0.20.0/24", "gateway": "10.0.20.255"},
		},
		{
			name: "DHCP start without end",
			body: map[string]any{"name": "Partial DHCP", "cidr": "10.0.20.0/24", "dhcp_start": "10.0.20.50"},
		},
		{
			name: "DHCP start greater than end",
			body: map[string]any{"name": "Reversed DHCP", "cidr": "10.0.20.0/24", "dhcp_start": "10.0.20.200", "dhcp_end": "10.0.20.100"},
		},
		{
			name: "DHCP end outside subnet",
			body: map[string]any{"name": "Outside DHCP", "cidr": "10.0.20.0/24", "dhcp_start": "10.0.20.100", "dhcp_end": "10.0.21.10"},
		},
		{
			name: "VLAN ID out of range",
			body: map[string]any{"name": "Bad VLAN", "vlan_id": 5000, "cidr": "10.0.20.0/24"},
		},
	}

	for _, tc := range validationCases {
		rec := postJSON(t, handler, "/api/v1/subnets", tc.body, cookie)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: expected 422, got %d: %s", tc.name, rec.Code, rec.Body.String())
		}
	}

	// Overlapping subnet within the SAME VLAN scope (VLAN 10) is rejected with 409 Conflict.
	overlapRec := postJSON(t, handler, "/api/v1/subnets", map[string]any{
		"name":    "Overlapping VLAN 10 Subnet",
		"vlan_id": 10,
		"cidr":    "10.0.10.128/25",
	}, cookie)
	if overlapRec.Code != http.StatusConflict {
		t.Fatalf("overlapping subnet in same VLAN: expected 409, got %d: %s", overlapRec.Code, overlapRec.Body.String())
	}

	// Overlapping IPv6 subnet within the SAME VLAN scope (VLAN 10) is rejected with 409 Conflict.
	overlapV6Rec := postJSON(t, handler, "/api/v1/subnets", map[string]any{
		"name":    "Overlapping IPv6 VLAN 10",
		"vlan_id": 10,
		"cidr":    "fd00:0:0:10::/80",
	}, cookie)
	if overlapV6Rec.Code != http.StatusConflict {
		t.Fatalf("overlapping IPv6 subnet in same VLAN: expected 409, got %d: %s", overlapV6Rec.Code, overlapV6Rec.Body.String())
	}

	// Overlapping untagged subnets (vlan_id omitted) are rejected with 409 Conflict.
	untaggedRec := postJSON(t, handler, "/api/v1/subnets", map[string]any{
		"name": "Default Untagged LAN",
		"cidr": "192.168.1.0/24",
	}, cookie)
	if untaggedRec.Code != http.StatusCreated {
		t.Fatalf("create untagged subnet: expected 201, got %d: %s", untaggedRec.Code, untaggedRec.Body.String())
	}
	untaggedOverlapRec := postJSON(t, handler, "/api/v1/subnets", map[string]any{
		"name": "Overlapping Untagged LAN",
		"cidr": "192.168.1.0/25",
	}, cookie)
	if untaggedOverlapRec.Code != http.StatusConflict {
		t.Fatalf("overlapping untagged subnet: expected 409, got %d: %s", untaggedOverlapRec.Code, untaggedOverlapRec.Body.String())
	}

	// Same CIDR in a DIFFERENT VLAN scope (VLAN 20) is allowed.
	diffVLANRec := postJSON(t, handler, "/api/v1/subnets", map[string]any{
		"name":    "Isolated Lab VLAN 20",
		"vlan_id": 20,
		"cidr":    "10.0.10.0/24",
	}, cookie)
	if diffVLANRec.Code != http.StatusCreated {
		t.Fatalf("same CIDR in different VLAN: expected 201, got %d: %s", diffVLANRec.Code, diffVLANRec.Body.String())
	}
	var diffVLANSubnet struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(diffVLANRec.Body.Bytes(), &diffVLANSubnet)

	// Moving VLAN 20 subnet into VLAN 10 via PATCH causes overlap -> rejected with 409 Conflict.
	patchOverlapRec := patchJSON(t, handler, "/api/v1/subnets/"+diffVLANSubnet.ID, map[string]any{
		"vlan_id": 10,
	}, cookie)
	if patchOverlapRec.Code != http.StatusConflict {
		t.Fatalf("PATCH overlap into same VLAN: expected 409, got %d: %s", patchOverlapRec.Code, patchOverlapRec.Body.String())
	}

	// Update subnet notes, description, and gateway cleanly.
	patchRec := patchJSON(t, handler, "/api/v1/subnets/"+v4Subnet.ID, map[string]any{
		"description": "Updated management description",
		"notes":       "Updated VLAN 10 runbook.",
		"gateway":     "10.0.10.254",
	}, cookie)
	if patchRec.Code != http.StatusOK {
		t.Fatalf("PATCH /api/v1/subnets/{id}: expected 200, got %d: %s", patchRec.Code, patchRec.Body.String())
	}
	var updatedV4 struct {
		Description string `json:"description"`
		Notes       string `json:"notes"`
		Gateway     string `json:"gateway"`
	}
	_ = json.Unmarshal(patchRec.Body.Bytes(), &updatedV4)
	if updatedV4.Gateway != "10.0.10.254" || updatedV4.Notes != "Updated VLAN 10 runbook." {
		t.Fatalf("unexpected updated subnet: %+v", updatedV4)
	}

	// Filter subnets by IP version and tag.
	v6ListRec := getRequest(t, handler, "/api/v1/subnets?ip_version=6", "", cookie)
	if v6ListRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/subnets?ip_version=6: expected 200, got %d", v6ListRec.Code)
	}
	var v6List struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
		Total int `json:"total"`
	}
	_ = json.Unmarshal(v6ListRec.Body.Bytes(), &v6List)
	if v6List.Total != 1 || v6List.Items[0].ID != v6Subnet.ID {
		t.Fatalf("expected only IPv6 subnet, got %+v", v6List)
	}

	// Delete subnet returns 204 and removes it.
	delRec := deleteRequest(t, handler, "/api/v1/subnets/"+v6Subnet.ID, "", cookie)
	if delRec.Code != http.StatusNoContent {
		t.Fatalf("DELETE /api/v1/subnets/{id}: expected 204, got %d: %s", delRec.Code, delRec.Body.String())
	}
	if getRec := getRequest(t, handler, "/api/v1/subnets/"+v6Subnet.ID, "", cookie); getRec.Code != http.StatusNotFound {
		t.Fatalf("GET deleted subnet: expected 404, got %d", getRec.Code)
	}
}

func TestIPAllocationsNextAvailableIPNodeDetailAndGridFiltering(t *testing.T) {
	t.Parallel()

	handler := newTestHandler(t)
	cookie := bootstrapTestAdmin(t, handler)

	// Create a Node to link IP allocations to.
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

	// Create a tight /30 IPv4 subnet (usable: .1 and .2) with gateway .1.
	p2pRec := postJSON(t, handler, "/api/v1/subnets", map[string]any{
		"name":    "WAN Transit",
		"cidr":    "192.168.99.0/30",
		"gateway": "192.168.99.1",
	}, cookie)
	if p2pRec.Code != http.StatusCreated {
		t.Fatalf("create /30 subnet: expected 201, got %d: %s", p2pRec.Code, p2pRec.Body.String())
	}
	var p2pSubnet struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(p2pRec.Body.Bytes(), &p2pSubnet)

	// Next available IP on /30 skips network (.0) and gateway (.1), returning .2.
	nextP2PRec := getRequest(t, handler, "/api/v1/subnets/"+p2pSubnet.ID+"/next-ip", "", cookie)
	if nextP2PRec.Code != http.StatusOK {
		t.Fatalf("GET next-ip on /30: expected 200, got %d: %s", nextP2PRec.Code, nextP2PRec.Body.String())
	}
	var nextIP struct {
		Address     string `json:"address"`
		InDHCPRange bool   `json:"in_dhcp_range"`
	}
	_ = json.Unmarshal(nextP2PRec.Body.Bytes(), &nextIP)
	if nextIP.Address != "192.168.99.2" {
		t.Fatalf("expected next IP 192.168.99.2, got %q", nextIP.Address)
	}

	// Allocate 192.168.99.2 (now all non-gateway usable IPs in /30 are taken).
	allocP2PRec := postJSON(t, handler, "/api/v1/ip-allocations", map[string]any{
		"subnet_id":       p2pSubnet.ID,
		"address":         "192.168.99.2",
		"mac_address":     "AA-BB-CC-DD-EE-01",
		"allocation_type": "static",
		"status":          "active",
		"node_id":         node.ID,
		"notes":           "Uplink interface",
	}, cookie)
	if allocP2PRec.Code != http.StatusCreated {
		t.Fatalf("allocate 192.168.99.2: expected 201, got %d: %s", allocP2PRec.Code, allocP2PRec.Body.String())
	}
	var allocP2P struct {
		ID         string `json:"id"`
		MACAddress string `json:"mac_address"`
	}
	_ = json.Unmarshal(allocP2PRec.Body.Bytes(), &allocP2P)
	if allocP2P.MACAddress != "aa:bb:cc:dd:ee:01" {
		t.Fatalf("expected normalized MAC aa:bb:cc:dd:ee:01, got %q", allocP2P.MACAddress)
	}

	// Next available IP on exhausted /30 returns 409 Conflict (skips broadcast .3) and available_count is 0.
	exhaustedRec := getRequest(t, handler, "/api/v1/subnets/"+p2pSubnet.ID+"/next-ip", "", cookie)
	if exhaustedRec.Code != http.StatusConflict {
		t.Fatalf("exhausted /30 next-ip: expected 409, got %d: %s", exhaustedRec.Code, exhaustedRec.Body.String())
	}
	p2pDetailRec := getRequest(t, handler, "/api/v1/subnets/"+p2pSubnet.ID, "", cookie)
	var p2pDetail struct {
		Utilization struct {
			AllocatedCount int    `json:"allocated_count"`
			TotalUsable    string `json:"total_usable"`
			AvailableCount string `json:"available_count"`
		} `json:"utilization"`
	}
	_ = json.Unmarshal(p2pDetailRec.Body.Bytes(), &p2pDetail)
	if p2pDetail.Utilization.AllocatedCount != 1 || p2pDetail.Utilization.TotalUsable != "2" || p2pDetail.Utilization.AvailableCount != "0" {
		t.Fatalf("expected /30 exhausted utilization (allocated=1, usable=2, available=0), got %+v", p2pDetail.Utilization)
	}

	// Duplicate IP in same subnet returns 409 Conflict.
	dupIPRec := postJSON(t, handler, "/api/v1/ip-allocations", map[string]any{
		"subnet_id":       p2pSubnet.ID,
		"address":         "192.168.99.2",
		"allocation_type": "static",
	}, cookie)
	if dupIPRec.Code != http.StatusConflict {
		t.Fatalf("duplicate IP allocation: expected 409, got %d: %s", dupIPRec.Code, dupIPRec.Body.String())
	}

	// Address outside subnet CIDR or network/broadcast returns 422.
	for _, badAddr := range []string{"10.0.0.5", "192.168.99.0", "192.168.99.3", "not-an-ip"} {
		badRec := postJSON(t, handler, "/api/v1/ip-allocations", map[string]any{
			"subnet_id":       p2pSubnet.ID,
			"address":         badAddr,
			"allocation_type": "static",
		}, cookie)
		if badRec.Code != http.StatusUnprocessableEntity {
			t.Errorf("invalid address %q: expected 422, got %d: %s", badAddr, badRec.Code, badRec.Body.String())
		}
	}

	// Create IPv6 subnet and verify next-ip skips :: and gateway ::1, then skips allocated ::2.
	v6Rec := postJSON(t, handler, "/api/v1/subnets", map[string]any{
		"name":       "Servers IPv6",
		"cidr":       "fd00:20::/64",
		"gateway":    "fd00:20::1",
		"dhcp_start": "fd00:20::2",
		"dhcp_end":   "fd00:20::10",
	}, cookie)
	if v6Rec.Code != http.StatusCreated {
		t.Fatalf("create IPv6 subnet: expected 201, got %d: %s", v6Rec.Code, v6Rec.Body.String())
	}
	var v6Subnet struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(v6Rec.Body.Bytes(), &v6Subnet)

	nextV6Rec1 := getRequest(t, handler, "/api/v1/subnets/"+v6Subnet.ID+"/next-ip", "", cookie)
	_ = json.Unmarshal(nextV6Rec1.Body.Bytes(), &nextIP)
	if nextIP.Address != "fd00:20::2" || !nextIP.InDHCPRange {
		t.Fatalf("expected next IPv6 fd00:20::2 (in_dhcp_range=true), got %+v", nextIP)
	}

	allocV6Rec := postJSON(t, handler, "/api/v1/ip-allocations", map[string]any{
		"subnet_id":       v6Subnet.ID,
		"address":         "fd00:20::2",
		"mac_address":     "de:ad:be:ef:00:02",
		"allocation_type": "vip",
		"status":          "reserved",
		"node_id":         node.ID,
	}, cookie)
	if allocV6Rec.Code != http.StatusCreated {
		t.Fatalf("allocate IPv6: expected 201, got %d: %s", allocV6Rec.Code, allocV6Rec.Body.String())
	}

	nextV6Rec2 := getRequest(t, handler, "/api/v1/subnets/"+v6Subnet.ID+"/next-ip", "", cookie)
	_ = json.Unmarshal(nextV6Rec2.Body.Bytes(), &nextIP)
	if nextIP.Address != "fd00:20::3" {
		t.Fatalf("expected next IPv6 fd00:20::3 after allocating ::2, got %q", nextIP.Address)
	}

	// Subnet detail reflects updated utilization counts (including DHCP pool allocation count).
	v6DetailRec := getRequest(t, handler, "/api/v1/subnets/"+v6Subnet.ID, "", cookie)
	var v6Detail struct {
		Utilization struct {
			AllocatedCount     int `json:"allocated_count"`
			DHCPAllocatedCount int `json:"dhcp_allocated_count"`
		} `json:"utilization"`
	}
	_ = json.Unmarshal(v6DetailRec.Body.Bytes(), &v6Detail)
	if v6Detail.Utilization.AllocatedCount != 1 || v6Detail.Utilization.DHCPAllocatedCount != 1 {
		t.Fatalf("expected allocated=1, dhcp_allocated=1, got %+v", v6Detail.Utilization)
	}

	// Node detail includes both IP allocations linked to pve-01.
	nodeDetailRec := getRequest(t, handler, "/api/v1/nodes/"+node.ID, "", cookie)
	if nodeDetailRec.Code != http.StatusOK {
		t.Fatalf("GET node detail: expected 200, got %d", nodeDetailRec.Code)
	}
	var nodeDetail struct {
		IPAllocations []struct {
			Address    string `json:"address"`
			SubnetName string `json:"subnet_name"`
			MACAddress string `json:"mac_address"`
		} `json:"ip_allocations"`
	}
	_ = json.Unmarshal(nodeDetailRec.Body.Bytes(), &nodeDetail)
	if len(nodeDetail.IPAllocations) != 2 {
		t.Fatalf("expected 2 IP allocations on node detail, got %+v", nodeDetail.IPAllocations)
	}

	// IPAM grid filtering by subnet, status, allocation_type, and search by IP or MAC.
	type ipList struct {
		Items []struct {
			ID             string `json:"id"`
			Address        string `json:"address"`
			MACAddress     string `json:"mac_address"`
			AllocationType string `json:"allocation_type"`
			Status         string `json:"status"`
			InDHCPRange    bool   `json:"in_dhcp_range"`
		} `json:"items"`
		Total int `json:"total"`
	}
	queryIPs := func(q string) ipList {
		rec := getRequest(t, handler, "/api/v1/ip-allocations"+q, "", cookie)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/v1/ip-allocations%s: expected 200, got %d: %s", q, rec.Code, rec.Body.String())
		}
		var out ipList
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return out
	}

	if res := queryIPs("?subnet_id=" + v6Subnet.ID); res.Total != 1 || res.Items[0].Address != "fd00:20::2" || !res.Items[0].InDHCPRange {
		t.Fatalf("filter by subnet_id: got %+v", res)
	}
	if res := queryIPs("?allocation_type=vip"); res.Total != 1 || res.Items[0].Address != "fd00:20::2" {
		t.Fatalf("filter by allocation_type=vip: got %+v", res)
	}
	if res := queryIPs("?status=reserved"); res.Total != 1 || res.Items[0].Address != "fd00:20::2" {
		t.Fatalf("filter by status=reserved: got %+v", res)
	}
	if res := queryIPs("?search=de:ad:be"); res.Total != 1 || res.Items[0].MACAddress != "de:ad:be:ef:00:02" {
		t.Fatalf("search by MAC (colon): got %+v", res)
	}
	if res := queryIPs("?search=AA-BB-CC"); res.Total != 1 || res.Items[0].MACAddress != "aa:bb:cc:dd:ee:01" {
		t.Fatalf("search by MAC (dash): got %+v", res)
	}
	if res := queryIPs("?search=192.168.99"); res.Total != 1 || res.Items[0].Address != "192.168.99.2" {
		t.Fatalf("search by IP: got %+v", res)
	}

	// Update and delete IP allocation cleanly.
	updateIPRec := patchJSON(t, handler, "/api/v1/ip-allocations/"+allocP2P.ID, map[string]any{
		"status":          "deprecated",
		"allocation_type": "reserved",
		"node_id":         "",
	}, cookie)
	if updateIPRec.Code != http.StatusOK {
		t.Fatalf("PATCH ip allocation: expected 200, got %d: %s", updateIPRec.Code, updateIPRec.Body.String())
	}
	var updatedIP struct {
		Status         string  `json:"status"`
		AllocationType string  `json:"allocation_type"`
		NodeID         *string `json:"node_id"`
	}
	_ = json.Unmarshal(updateIPRec.Body.Bytes(), &updatedIP)
	if updatedIP.Status != "deprecated" || updatedIP.AllocationType != "reserved" || updatedIP.NodeID != nil {
		t.Fatalf("unexpected updated IP: %+v", updatedIP)
	}

	delIPRec := deleteRequest(t, handler, "/api/v1/ip-allocations/"+allocP2P.ID, "", cookie)
	if delIPRec.Code != http.StatusNoContent {
		t.Fatalf("DELETE ip allocation: expected 204, got %d: %s", delIPRec.Code, delIPRec.Body.String())
	}

	// Verify numeric IP ordering (10.0.50.2 before 10.0.50.10) and CIDR shrink protection.
	lanRec := postJSON(t, handler, "/api/v1/subnets", map[string]any{
		"name": "Numeric Sort LAN",
		"cidr": "10.0.50.0/24",
	}, cookie)
	var lanSubnet struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(lanRec.Body.Bytes(), &lanSubnet)

	for _, addr := range []string{"10.0.50.10", "10.0.50.2", "10.0.50.200"} {
		rec := postJSON(t, handler, "/api/v1/ip-allocations", map[string]any{
			"subnet_id":       lanSubnet.ID,
			"address":         addr,
			"allocation_type": "static",
		}, cookie)
		if rec.Code != http.StatusCreated {
			t.Fatalf("allocate %s: expected 201, got %d: %s", addr, rec.Code, rec.Body.String())
		}
	}

	sortedLAN := queryIPs("?subnet_id=" + lanSubnet.ID + "&sort_by=address&sort_dir=asc")
	if len(sortedLAN.Items) != 3 ||
		sortedLAN.Items[0].Address != "10.0.50.2" ||
		sortedLAN.Items[1].Address != "10.0.50.10" ||
		sortedLAN.Items[2].Address != "10.0.50.200" {
		t.Fatalf("expected numeric IP order [.2, .10, .200], got %+v", sortedLAN.Items)
	}

	// Shrinking 10.0.50.0/24 to 10.0.50.0/25 must fail with 422 because 10.0.50.200 would fall outside.
	shrinkRec := patchJSON(t, handler, "/api/v1/subnets/"+lanSubnet.ID, map[string]any{
		"cidr": "10.0.50.0/25",
	}, cookie)
	if shrinkRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("shrinking CIDR past existing allocation: expected 422, got %d: %s", shrinkRec.Code, shrinkRec.Body.String())
	}

	// RFC 3021 /31, RFC 6164 /127, /32, and /128 host/point-to-point prefixes.
	prefixCases := []struct {
		name      string
		cidr      string
		usable    string
		firstFree string
	}{
		{name: "P2P IPv4", cidr: "10.255.0.0/31", usable: "2", firstFree: "10.255.0.0"},
		{name: "Host IPv4", cidr: "10.255.1.1/32", usable: "1", firstFree: "10.255.1.1"},
		{name: "P2P IPv6", cidr: "fd00:ff::/127", usable: "2", firstFree: "fd00:ff::"},
		{name: "Host IPv6", cidr: "fd00:fe::1/128", usable: "1", firstFree: "fd00:fe::1"},
	}
	for _, tc := range prefixCases {
		rec := postJSON(t, handler, "/api/v1/subnets", map[string]any{
			"name": tc.name,
			"cidr": tc.cidr,
		}, cookie)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create %s (%s): expected 201, got %d: %s", tc.name, tc.cidr, rec.Code, rec.Body.String())
		}
		var sub struct {
			ID          string `json:"id"`
			Utilization struct {
				TotalUsable string `json:"total_usable"`
			} `json:"utilization"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &sub)
		if sub.Utilization.TotalUsable != tc.usable {
			t.Fatalf("%s (%s): expected total_usable=%s, got %q", tc.name, tc.cidr, tc.usable, sub.Utilization.TotalUsable)
		}
		nextRec := getRequest(t, handler, "/api/v1/subnets/"+sub.ID+"/next-ip", "", cookie)
		_ = json.Unmarshal(nextRec.Body.Bytes(), &nextIP)
		if nextIP.Address != tc.firstFree {
			t.Fatalf("%s (%s): expected first free IP %s, got %q", tc.name, tc.cidr, tc.firstFree, nextIP.Address)
		}
	}

	// Read-only API token can read subnets/allocations but receives 403 on writes.
	tokRec := postJSON(t, handler, "/api/v1/auth/tokens", map[string]any{
		"name":   "IPAM Reader",
		"scopes": []string{"read"},
	}, cookie)
	var tokOut struct {
		Secret string `json:"secret"`
	}
	_ = json.Unmarshal(tokRec.Body.Bytes(), &tokOut)

	if rec := getRequest(t, handler, "/api/v1/subnets", tokOut.Secret); rec.Code != http.StatusOK {
		t.Fatalf("read token GET /api/v1/subnets: expected 200, got %d", rec.Code)
	}
	if rec := postJSONWithBearer(t, handler, "/api/v1/subnets", map[string]any{
		"name": "Blocked Subnet",
		"cidr": "172.16.0.0/24",
	}, tokOut.Secret); rec.Code != http.StatusForbidden {
		t.Fatalf("read token POST /api/v1/subnets: expected 403, got %d", rec.Code)
	}
}

func TestSubnetCountDHCPPoolUtilizationAndDashboardSummary(t *testing.T) {
	t.Parallel()

	handler := newTestHandler(t)
	cookie := bootstrapTestAdmin(t, handler)

	type subnetResp struct {
		ID            string `json:"id"`
		Name          string `json:"name"`
		DHCPStart     string `json:"dhcp_start"`
		DHCPEnd       string `json:"dhcp_end"`
		CountDHCPPool bool   `json:"count_dhcp_pool"`
		Utilization   struct {
			AllocatedCount     int     `json:"allocated_count"`
			OccupiedCount      string  `json:"occupied_count"`
			TotalUsable        string  `json:"total_usable"`
			AvailableCount     string  `json:"available_count"`
			UtilizationPercent float64 `json:"utilization_percent"`
			DHCPPoolSize       string  `json:"dhcp_pool_size"`
			DHCPAllocatedCount int     `json:"dhcp_allocated_count"`
		} `json:"utilization"`
	}

	// 1. Default count_dhcp_pool is false; occupied_count equals allocated_count.
	defaultRec := postJSON(t, handler, "/api/v1/subnets", map[string]any{
		"name":       "Static VLAN",
		"cidr":       "10.10.1.0/24",
		"gateway":    "10.10.1.1",
		"dhcp_start": "10.10.1.100",
		"dhcp_end":   "10.10.1.199",
	}, cookie)
	if defaultRec.Code != http.StatusCreated {
		t.Fatalf("create default subnet: expected 201, got %d: %s", defaultRec.Code, defaultRec.Body.String())
	}
	var defaultSub subnetResp
	_ = json.Unmarshal(defaultRec.Body.Bytes(), &defaultSub)
	if defaultSub.CountDHCPPool {
		t.Fatalf("expected count_dhcp_pool=false by default")
	}
	if defaultSub.Utilization.OccupiedCount != "0" || defaultSub.Utilization.AvailableCount != "253" {
		t.Fatalf("unexpected default utilization: %+v", defaultSub.Utilization)
	}

	// Allocate 1 IP on Static VLAN so it has 0.4% utilization.
	if rec := postJSON(t, handler, "/api/v1/ip-allocations", map[string]any{
		"subnet_id": defaultSub.ID,
		"address":   "10.10.1.10",
	}, cookie); rec.Code != http.StatusCreated {
		t.Fatalf("allocate static IP: expected 201, got %d: %s", rec.Code, rec.Body.String())
	}

	// 2. Creating with count_dhcp_pool=true and no DHCP pool normalizes to false without error.
	noPoolRec := postJSON(t, handler, "/api/v1/subnets", map[string]any{
		"name":            "No Pool VLAN",
		"cidr":            "10.10.2.0/24",
		"count_dhcp_pool": true,
	}, cookie)
	if noPoolRec.Code != http.StatusCreated {
		t.Fatalf("create no-pool subnet: expected 201, got %d: %s", noPoolRec.Code, noPoolRec.Body.String())
	}
	var noPoolSub subnetResp
	_ = json.Unmarshal(noPoolRec.Body.Bytes(), &noPoolSub)
	if noPoolSub.CountDHCPPool {
		t.Fatalf("expected count_dhcp_pool normalized to false when no DHCP pool is configured")
	}

	// 3. Creating with count_dhcp_pool=true and a DHCP pool counts the pool as occupied.
	dhcpRec := postJSON(t, handler, "/api/v1/subnets", map[string]any{
		"name":            "Dynamic Guest VLAN",
		"cidr":            "10.10.3.0/24",
		"gateway":         "10.10.3.1",
		"dhcp_start":      "10.10.3.100",
		"dhcp_end":        "10.10.3.199",
		"count_dhcp_pool": true,
	}, cookie)
	if dhcpRec.Code != http.StatusCreated {
		t.Fatalf("create counted-pool subnet: expected 201, got %d: %s", dhcpRec.Code, dhcpRec.Body.String())
	}
	var dhcpSub subnetResp
	_ = json.Unmarshal(dhcpRec.Body.Bytes(), &dhcpSub)
	if !dhcpSub.CountDHCPPool {
		t.Fatalf("expected count_dhcp_pool=true on created subnet")
	}
	if dhcpSub.Utilization.AllocatedCount != 0 || dhcpSub.Utilization.OccupiedCount != "100" ||
		dhcpSub.Utilization.AvailableCount != "153" || dhcpSub.Utilization.UtilizationPercent != 39.4 {
		t.Fatalf("unexpected counted-pool utilization: %+v", dhcpSub.Utilization)
	}

	// 4. Manual allocation inside the DHCP pool succeeds with in_dhcp_range=true and does not double-count.
	inPoolAllocRec := postJSON(t, handler, "/api/v1/ip-allocations", map[string]any{
		"subnet_id":       dhcpSub.ID,
		"address":         "10.10.3.150",
		"allocation_type": "dhcp",
	}, cookie)
	if inPoolAllocRec.Code != http.StatusCreated {
		t.Fatalf("allocate inside DHCP pool: expected 201, got %d: %s", inPoolAllocRec.Code, inPoolAllocRec.Body.String())
	}
	var inPoolAlloc struct {
		InDHCPRange bool `json:"in_dhcp_range"`
	}
	_ = json.Unmarshal(inPoolAllocRec.Body.Bytes(), &inPoolAlloc)
	if !inPoolAlloc.InDHCPRange {
		t.Fatalf("expected in_dhcp_range=true for allocation inside DHCP pool")
	}

	// Verify GET detail reflects deduplicated union while allocated_count == 1.
	detailRec := getRequest(t, handler, "/api/v1/subnets/"+dhcpSub.ID, "", cookie)
	if detailRec.Code != http.StatusOK {
		t.Fatalf("GET subnet detail: expected 200, got %d", detailRec.Code)
	}
	_ = json.Unmarshal(detailRec.Body.Bytes(), &dhcpSub)
	if dhcpSub.Utilization.AllocatedCount != 1 || dhcpSub.Utilization.DHCPAllocatedCount != 1 ||
		dhcpSub.Utilization.OccupiedCount != "100" || dhcpSub.Utilization.AvailableCount != "153" {
		t.Fatalf("expected deduplicated utilization after in-pool allocation, got %+v", dhcpSub.Utilization)
	}

	// 5. Partial PATCH omitting count_dhcp_pool preserves true.
	patchDescRec := patchJSON(t, handler, "/api/v1/subnets/"+dhcpSub.ID, map[string]any{
		"description": "Updated description only",
	}, cookie)
	if patchDescRec.Code != http.StatusOK {
		t.Fatalf("PATCH description: expected 200, got %d: %s", patchDescRec.Code, patchDescRec.Body.String())
	}
	_ = json.Unmarshal(patchDescRec.Body.Bytes(), &dhcpSub)
	if !dhcpSub.CountDHCPPool || dhcpSub.Utilization.OccupiedCount != "100" {
		t.Fatalf("expected partial PATCH to preserve count_dhcp_pool=true, got %+v", dhcpSub)
	}

	// Verify LIST subnets returns count_dhcp_pool and occupied_count.
	listRec := getRequest(t, handler, "/api/v1/subnets?search=Dynamic+Guest", "", cookie)
	if listRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/subnets: expected 200, got %d", listRec.Code)
	}
	var listResp struct {
		Items []subnetResp `json:"items"`
	}
	_ = json.Unmarshal(listRec.Body.Bytes(), &listResp)
	if len(listResp.Items) != 1 || !listResp.Items[0].CountDHCPPool || listResp.Items[0].Utilization.OccupiedCount != "100" {
		t.Fatalf("unexpected list response: %+v", listResp.Items)
	}

	// 6. Overview dashboard summary reflects occupied_count and sorts by updated utilization_percent.
	dashRec := getRequest(t, handler, "/api/v1/dashboard/summary", "", cookie)
	if dashRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/dashboard/summary: expected 200, got %d: %s", dashRec.Code, dashRec.Body.String())
	}
	var dash struct {
		Subnets []struct {
			ID          string `json:"id"`
			Name        string `json:"name"`
			Utilization struct {
				AllocatedCount     int     `json:"allocated_count"`
				OccupiedCount      string  `json:"occupied_count"`
				UtilizationPercent float64 `json:"utilization_percent"`
			} `json:"utilization"`
		} `json:"subnets"`
	}
	_ = json.Unmarshal(dashRec.Body.Bytes(), &dash)
	if len(dash.Subnets) < 3 {
		t.Fatalf("expected 3 subnets in dashboard summary, got %d", len(dash.Subnets))
	}
	if dash.Subnets[0].ID != dhcpSub.ID || dash.Subnets[0].Utilization.OccupiedCount != "100" || dash.Subnets[0].Utilization.UtilizationPercent != 39.4 {
		t.Fatalf("expected Dynamic Guest VLAN first in dashboard summary, got %+v", dash.Subnets)
	}

	// 7. Clearing DHCP pool resets count_dhcp_pool to false; re-adding pool does not re-enable it.
	clearPoolRec := patchJSON(t, handler, "/api/v1/subnets/"+dhcpSub.ID, map[string]any{
		"dhcp_start": "",
		"dhcp_end":   "",
	}, cookie)
	if clearPoolRec.Code != http.StatusOK {
		t.Fatalf("PATCH clear pool: expected 200, got %d: %s", clearPoolRec.Code, clearPoolRec.Body.String())
	}
	_ = json.Unmarshal(clearPoolRec.Body.Bytes(), &dhcpSub)
	if dhcpSub.CountDHCPPool || dhcpSub.Utilization.OccupiedCount != "1" {
		t.Fatalf("expected clearing DHCP pool to reset count_dhcp_pool=false, got %+v", dhcpSub)
	}

	readdPoolRec := patchJSON(t, handler, "/api/v1/subnets/"+dhcpSub.ID, map[string]any{
		"dhcp_start": "10.10.3.100",
		"dhcp_end":   "10.10.3.199",
	}, cookie)
	if readdPoolRec.Code != http.StatusOK {
		t.Fatalf("PATCH re-add pool: expected 200, got %d: %s", readdPoolRec.Code, readdPoolRec.Body.String())
	}
	_ = json.Unmarshal(readdPoolRec.Body.Bytes(), &dhcpSub)
	if dhcpSub.CountDHCPPool {
		t.Fatalf("expected count_dhcp_pool to stay false when re-adding DHCP pool")
	}

	// 8. Explicit PATCH toggles count_dhcp_pool false -> true -> false.
	enableRec := patchJSON(t, handler, "/api/v1/subnets/"+dhcpSub.ID, map[string]any{
		"count_dhcp_pool": true,
	}, cookie)
	if enableRec.Code != http.StatusOK {
		t.Fatalf("PATCH enable count_dhcp_pool: expected 200, got %d: %s", enableRec.Code, enableRec.Body.String())
	}
	_ = json.Unmarshal(enableRec.Body.Bytes(), &dhcpSub)
	if !dhcpSub.CountDHCPPool || dhcpSub.Utilization.OccupiedCount != "100" {
		t.Fatalf("expected explicit PATCH true to enable count_dhcp_pool, got %+v", dhcpSub)
	}

	disableRec := patchJSON(t, handler, "/api/v1/subnets/"+dhcpSub.ID, map[string]any{
		"count_dhcp_pool": false,
	}, cookie)
	if disableRec.Code != http.StatusOK {
		t.Fatalf("PATCH disable count_dhcp_pool: expected 200, got %d: %s", disableRec.Code, disableRec.Body.String())
	}
	_ = json.Unmarshal(disableRec.Body.Bytes(), &dhcpSub)
	if dhcpSub.CountDHCPPool || dhcpSub.Utilization.OccupiedCount != "1" {
		t.Fatalf("expected explicit PATCH false to disable count_dhcp_pool, got %+v", dhcpSub)
	}
}

func TestSubnetNextAvailableIPSkipsOccupiedDHCPPool(t *testing.T) {
	t.Parallel()

	handler := newTestHandler(t)
	cookie := bootstrapTestAdmin(t, handler)

	type nextIPResp struct {
		SubnetID    string `json:"subnet_id"`
		Address     string `json:"address"`
		InDHCPRange bool   `json:"in_dhcp_range"`
	}
	type allocResp struct {
		ID          string `json:"id"`
		Address     string `json:"address"`
		InDHCPRange bool   `json:"in_dhcp_range"`
	}
	type subnetResp struct {
		ID          string `json:"id"`
		Utilization struct {
			AllocatedCount int    `json:"allocated_count"`
			OccupiedCount  string `json:"occupied_count"`
			AvailableCount string `json:"available_count"`
		} `json:"utilization"`
	}

	// /29 usable range: 10.20.1.1 .. 10.20.1.6; gateway .1, DHCP pool [.3, .5], count_dhcp_pool=true.
	subRec := postJSON(t, handler, "/api/v1/subnets", map[string]any{
		"name":            "Occupied Pool Subnet",
		"cidr":            "10.20.1.0/29",
		"gateway":         "10.20.1.1",
		"dhcp_start":      "10.20.1.3",
		"dhcp_end":        "10.20.1.5",
		"count_dhcp_pool": true,
	}, cookie)
	if subRec.Code != http.StatusCreated {
		t.Fatalf("create subnet: expected 201, got %d: %s", subRec.Code, subRec.Body.String())
	}
	var sub subnetResp
	_ = json.Unmarshal(subRec.Body.Bytes(), &sub)

	// 1. First free address before pool is .2.
	rec1 := getRequest(t, handler, "/api/v1/subnets/"+sub.ID+"/next-ip", "", cookie)
	if rec1.Code != http.StatusOK {
		t.Fatalf("GET next-ip (1): expected 200, got %d: %s", rec1.Code, rec1.Body.String())
	}
	var next1 nextIPResp
	_ = json.Unmarshal(rec1.Body.Bytes(), &next1)
	if next1.Address != "10.20.1.2" || next1.InDHCPRange {
		t.Fatalf("expected 10.20.1.2 (in_dhcp_range=false), got %+v", next1)
	}

	// Allocate .2 so the next address encounters the DHCP pool [.3, .5].
	if rec := postJSON(t, handler, "/api/v1/ip-allocations", map[string]any{
		"subnet_id": sub.ID,
		"address":   "10.20.1.2",
	}, cookie); rec.Code != http.StatusCreated {
		t.Fatalf("allocate 10.20.1.2: expected 201, got %d: %s", rec.Code, rec.Body.String())
	}

	// 2. Next-ip skips [.3, .5] and suggests .6.
	rec2 := getRequest(t, handler, "/api/v1/subnets/"+sub.ID+"/next-ip", "", cookie)
	if rec2.Code != http.StatusOK {
		t.Fatalf("GET next-ip (2): expected 200, got %d: %s", rec2.Code, rec2.Body.String())
	}
	var next2 nextIPResp
	_ = json.Unmarshal(rec2.Body.Bytes(), &next2)
	if next2.Address != "10.20.1.6" || next2.InDHCPRange {
		t.Fatalf("expected 10.20.1.6 after skipping DHCP pool, got %+v", next2)
	}

	// Allocate .6 so all non-pool usable addresses are exhausted.
	if rec := postJSON(t, handler, "/api/v1/ip-allocations", map[string]any{
		"subnet_id": sub.ID,
		"address":   "10.20.1.6",
	}, cookie); rec.Code != http.StatusCreated {
		t.Fatalf("allocate 10.20.1.6: expected 201, got %d: %s", rec.Code, rec.Body.String())
	}

	// 3. Exhausted outside the pool returns 409 Conflict instead of falling back into the pool.
	exhaustedRec := getRequest(t, handler, "/api/v1/subnets/"+sub.ID+"/next-ip", "", cookie)
	if exhaustedRec.Code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict when non-pool addresses are exhausted, got %d: %s", exhaustedRec.Code, exhaustedRec.Body.String())
	}

	// 4. Manual create and update inside the occupied DHCP pool still succeed with in_dhcp_range=true and without inflating occupied_count.
	createPoolAllocRec := postJSON(t, handler, "/api/v1/ip-allocations", map[string]any{
		"subnet_id":       sub.ID,
		"address":         "10.20.1.4",
		"allocation_type": "dhcp",
	}, cookie)
	if createPoolAllocRec.Code != http.StatusCreated {
		t.Fatalf("manual create inside occupied DHCP pool: expected 201, got %d: %s", createPoolAllocRec.Code, createPoolAllocRec.Body.String())
	}
	var poolAlloc allocResp
	_ = json.Unmarshal(createPoolAllocRec.Body.Bytes(), &poolAlloc)
	if !poolAlloc.InDHCPRange {
		t.Fatalf("expected in_dhcp_range=true on created pool allocation, got %+v", poolAlloc)
	}

	updatePoolAllocRec := patchJSON(t, handler, "/api/v1/ip-allocations/"+poolAlloc.ID, map[string]any{
		"address": "10.20.1.5",
		"notes":   "dhcp-reserved",
	}, cookie)
	if updatePoolAllocRec.Code != http.StatusOK {
		t.Fatalf("manual update inside occupied DHCP pool: expected 200, got %d: %s", updatePoolAllocRec.Code, updatePoolAllocRec.Body.String())
	}
	var updatedPoolAlloc allocResp
	_ = json.Unmarshal(updatePoolAllocRec.Body.Bytes(), &updatedPoolAlloc)
	if updatedPoolAlloc.Address != "10.20.1.5" || !updatedPoolAlloc.InDHCPRange {
		t.Fatalf("expected updated address 10.20.1.5 with in_dhcp_range=true, got %+v", updatedPoolAlloc)
	}

	detailRec := getRequest(t, handler, "/api/v1/subnets/"+sub.ID, "", cookie)
	if detailRec.Code != http.StatusOK {
		t.Fatalf("GET subnet detail: expected 200, got %d: %s", detailRec.Code, detailRec.Body.String())
	}
	_ = json.Unmarshal(detailRec.Body.Bytes(), &sub)
	// 2 allocations outside pool (.2, .6) + 3 pool addresses (.3..5) = 5 occupied; gateway .1 takes the 6th usable IP -> 0 available.
	if sub.Utilization.AllocatedCount != 3 || sub.Utilization.OccupiedCount != "5" || sub.Utilization.AvailableCount != "0" {
		t.Fatalf("expected allocated=3, occupied=5, available=0 after in-pool manual create/update, got %+v", sub.Utilization)
	}

	// 5. Disabling count_dhcp_pool restores existing next-ip behavior (suggests .3 inside pool with in_dhcp_range=true).
	if rec := patchJSON(t, handler, "/api/v1/subnets/"+sub.ID, map[string]any{
		"count_dhcp_pool": false,
	}, cookie); rec.Code != http.StatusOK {
		t.Fatalf("PATCH count_dhcp_pool=false: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	disabledNextRec := getRequest(t, handler, "/api/v1/subnets/"+sub.ID+"/next-ip", "", cookie)
	if disabledNextRec.Code != http.StatusOK {
		t.Fatalf("GET next-ip when disabled: expected 200, got %d: %s", disabledNextRec.Code, disabledNextRec.Body.String())
	}
	var disabledNext nextIPResp
	_ = json.Unmarshal(disabledNextRec.Body.Bytes(), &disabledNext)
	if disabledNext.Address != "10.20.1.3" || !disabledNext.InDHCPRange {
		t.Fatalf("expected 10.20.1.3 (in_dhcp_range=true) when count_dhcp_pool=false, got %+v", disabledNext)
	}

	// 6. IPv6 subnet with a large DHCP pool jumps past the pool efficiently and returns 409 when pool covers all remaining addresses.
	v6Rec := postJSON(t, handler, "/api/v1/subnets", map[string]any{
		"name":            "IPv6 Large Occupied Pool",
		"cidr":            "fd00:30::/64",
		"gateway":         "fd00:30::1",
		"dhcp_start":      "fd00:30::2",
		"dhcp_end":        "fd00:30::8000:0:0:0",
		"count_dhcp_pool": true,
	}, cookie)
	if v6Rec.Code != http.StatusCreated {
		t.Fatalf("create IPv6 subnet: expected 201, got %d: %s", v6Rec.Code, v6Rec.Body.String())
	}
	var v6Sub subnetResp
	_ = json.Unmarshal(v6Rec.Body.Bytes(), &v6Sub)

	v6NextRec := getRequest(t, handler, "/api/v1/subnets/"+v6Sub.ID+"/next-ip", "", cookie)
	if v6NextRec.Code != http.StatusOK {
		t.Fatalf("GET IPv6 next-ip: expected 200, got %d: %s", v6NextRec.Code, v6NextRec.Body.String())
	}
	var v6Next nextIPResp
	_ = json.Unmarshal(v6NextRec.Body.Bytes(), &v6Next)
	if v6Next.Address != "fd00:30::8000:0:0:1" || v6Next.InDHCPRange {
		t.Fatalf("expected fd00:30::8000:0:0:1 (in_dhcp_range=false), got %+v", v6Next)
	}

	if rec := patchJSON(t, handler, "/api/v1/subnets/"+v6Sub.ID, map[string]any{
		"dhcp_end": "fd00:30::ffff:ffff:ffff:ffff",
	}, cookie); rec.Code != http.StatusOK {
		t.Fatalf("PATCH IPv6 dhcp_end to subnet end: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	v6ExhaustedRec := getRequest(t, handler, "/api/v1/subnets/"+v6Sub.ID+"/next-ip", "", cookie)
	if v6ExhaustedRec.Code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict for exhausted IPv6 subnet, got %d: %s", v6ExhaustedRec.Code, v6ExhaustedRec.Body.String())
	}
}
