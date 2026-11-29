package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"homa/internal/discovery"
	"homa/internal/inventory"
	"homa/internal/jobs"
)

func triggerScanAndWait(t *testing.T, env discoveryTestEnv, profileID string) discovery.TriggerScanResult {
	t.Helper()
	rec := postJSON(t, env.handler, "/api/v1/discovery/profiles/"+profileID+"/run", nil, env.cookie)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("trigger scan status=%d body=%s", rec.Code, rec.Body.String())
	}
	var trig discovery.TriggerScanResult
	if err := json.Unmarshal(rec.Body.Bytes(), &trig); err != nil {
		t.Fatalf("decode trigger result: %v", err)
	}
	waitForJobStatus(t, env.handler, env.cookie, trig.JobRun.ID, jobs.StatusSucceeded)
	return trig
}

func TestDiscoveryReconciliationTelemetryAndInboxDeduplication(t *testing.T) {
	t.Parallel()

	prober := newFakeNetProber()
	prober.rawOK = false

	proxmoxAddr := startLoopbackHTTPListener(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Server", "pve-api-daemon/3.0")
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><head><title>pve-01 - Proxmox Virtual Environment</title></head><body>/pve2/</body></html>`))
	}))
	grafanaAddr := startLoopbackHTTPListener(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><head><title>Grafana</title></head><body>grafanaBootData</body></html>`))
	}))
	haAddr := startLoopbackHTTPListener(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><head><title>Home Assistant</title></head><body>home-assistant</body></html>`))
	}))
	jellyfinAddr := startLoopbackHTTPListener(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Application", "Jellyfin")
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><head><title>Jellyfin</title></head><body>Jellyfin</body></html>`))
	}))

	// 10.0.80.1 is a known host running known Proxmox (8006) + UNKNOWN Grafana (3000); port 9000 is closed!
	prober.tcpRoutes["10.0.80.1:8006"] = proxmoxAddr
	prober.tcpRoutes["10.0.80.1:3000"] = grafanaAddr
	prober.macs["10.0.80.1"] = "52:54:00:aa:00:01"
	prober.rdns["10.0.80.1"] = []string{"pve-01.homelab.local"}

	// 10.0.80.2 is a known offline host (no open ports).

	// 10.0.80.3 & 10.0.80.4 are unrecognized devices on the LAN.
	prober.tcpRoutes["10.0.80.3:8123"] = haAddr
	prober.macs["10.0.80.3"] = "52:54:00:cc:00:03"
	prober.mdns["10.0.80.3"] = "ha-box.local"

	prober.tcpRoutes["10.0.80.4:8096"] = jellyfinAddr
	prober.macs["10.0.80.4"] = "52:54:00:dd:00:04"

	env := newDiscoveryTestEnv(t, prober)

	// Seed inventory: in-scope subnet 10.0.80.0/29 and out-of-scope subnet 10.0.99.0/29.
	subInScopeRec := postJSON(t, env.handler, "/api/v1/subnets", map[string]any{
		"name": "Lab Services VLAN",
		"cidr": "10.0.80.0/29",
	}, env.cookie)
	var subInScope inventory.Subnet
	_ = json.Unmarshal(subInScopeRec.Body.Bytes(), &subInScope)

	subRemoteRec := postJSON(t, env.handler, "/api/v1/subnets", map[string]any{
		"name": "Remote DMZ",
		"cidr": "10.0.99.0/29",
	}, env.cookie)
	var subRemote inventory.Subnet
	_ = json.Unmarshal(subRemoteRec.Body.Bytes(), &subRemote)

	// Node A (known online) with operator-authored notes and 2 services (one live 8006, one closed 9000).
	nodeARec := postJSON(t, env.handler, "/api/v1/nodes", map[string]any{
		"name":      "pve-01",
		"node_type": "bare_metal",
		"status":    "active",
		"notes":     "Operator-authored hardware note",
	}, env.cookie)
	var nodeA inventory.NodeDetail
	_ = json.Unmarshal(nodeARec.Body.Bytes(), &nodeA)

	ipARec := postJSON(t, env.handler, "/api/v1/ip-allocations", map[string]any{
		"subnet_id":       subInScope.ID,
		"address":         "10.0.80.1",
		"mac_address":     "52:54:00:aa:00:01",
		"allocation_type": "static",
		"status":          "active",
		"node_id":         nodeA.ID,
	}, env.cookie)
	var ipA inventory.IPAllocation
	_ = json.Unmarshal(ipARec.Body.Bytes(), &ipA)

	svcLiveRec := postJSON(t, env.handler, "/api/v1/services", map[string]any{
		"name":             "Proxmox VE",
		"node_id":          nodeA.ID,
		"ip_allocation_id": ipA.ID,
		"port":             8006,
		"protocol":         "https",
		"app_type":         "proxmox",
		"status":           "active",
		"notes":            "Operator-maintained cluster UI",
	}, env.cookie)
	var svcLive inventory.HostedService
	_ = json.Unmarshal(svcLiveRec.Body.Bytes(), &svcLive)

	svcClosedRec := postJSON(t, env.handler, "/api/v1/services", map[string]any{
		"name":             "Stopped Portainer",
		"node_id":          nodeA.ID,
		"ip_allocation_id": ipA.ID,
		"port":             9000,
		"protocol":         "http",
		"status":           "active",
	}, env.cookie)
	var svcClosed inventory.HostedService
	_ = json.Unmarshal(svcClosedRec.Body.Bytes(), &svcClosed)

	// Node B (known offline in-scope) with operator-authored status=maintenance (must NOT be overwritten).
	nodeBRec := postJSON(t, env.handler, "/api/v1/nodes", map[string]any{
		"name":      "offline-box",
		"node_type": "vm",
		"status":    "maintenance",
	}, env.cookie)
	var nodeB inventory.NodeDetail
	_ = json.Unmarshal(nodeBRec.Body.Bytes(), &nodeB)

	ipBRec := postJSON(t, env.handler, "/api/v1/ip-allocations", map[string]any{
		"subnet_id":       subInScope.ID,
		"address":         "10.0.80.2",
		"allocation_type": "static",
		"status":          "active",
		"node_id":         nodeB.ID,
	}, env.cookie)
	var ipB inventory.IPAllocation
	_ = json.Unmarshal(ipBRec.Body.Bytes(), &ipB)

	// Node C (out-of-scope subnet 10.0.99.0/29) must remain completely untouched.
	nodeCRec := postJSON(t, env.handler, "/api/v1/nodes", map[string]any{
		"name":      "remote-dmz-host",
		"node_type": "vm",
		"status":    "active",
	}, env.cookie)
	var nodeC inventory.NodeDetail
	_ = json.Unmarshal(nodeCRec.Body.Bytes(), &nodeC)

	ipCRec := postJSON(t, env.handler, "/api/v1/ip-allocations", map[string]any{
		"subnet_id":       subRemote.ID,
		"address":         "10.0.99.1",
		"allocation_type": "static",
		"status":          "active",
		"node_id":         nodeC.ID,
	}, env.cookie)
	var ipC inventory.IPAllocation
	_ = json.Unmarshal(ipCRec.Body.Bytes(), &ipC)

	// Create Scan Profile targeting only subInScope (10.0.80.0/29) and run Scan #1.
	profRec := postJSON(t, env.handler, "/api/v1/discovery/profiles", map[string]any{
		"name":       "Lab Telemetry Sweep",
		"subnet_ids": []string{subInScope.ID},
		"ports":      []int{3000, 8006, 8096, 8123, 9000},
	}, env.cookie)
	var profile discovery.ScanProfile
	_ = json.Unmarshal(profRec.Body.Bytes(), &profile)

	triggerScanAndWait(t, env, profile.ID)

	// 1. Verify known-asset telemetry updated accurately without mutating operator-authored fields.
	gotNodeA := decodeNodeDetail(t, getRequest(t, env.handler, "/api/v1/nodes/"+nodeA.ID, "", env.cookie))
	if gotNodeA.Online == nil || !*gotNodeA.Online || gotNodeA.LastSeenAt == nil {
		t.Fatalf("expected Node A online=true with last_seen_at, got online=%v last_seen=%v", gotNodeA.Online, gotNodeA.LastSeenAt)
	}
	if gotNodeA.Notes != "Operator-authored hardware note" || gotNodeA.Status != inventory.NodeStatusActive {
		t.Fatalf("expected Node A operator-authored fields untouched, got %+v", gotNodeA.Node)
	}

	gotIPA := decodeIPAlloc(t, getRequest(t, env.handler, "/api/v1/ip-allocations/"+ipA.ID, "", env.cookie))
	if gotIPA.Online == nil || !*gotIPA.Online || gotIPA.LastSeenAt == nil {
		t.Fatalf("expected IP A online=true with last_seen_at, got %+v", gotIPA)
	}

	gotSvcLive := decodeService(t, getRequest(t, env.handler, "/api/v1/services/"+svcLive.ID, "", env.cookie))
	if gotSvcLive.Online == nil || !*gotSvcLive.Online || gotSvcLive.LastSeenAt == nil {
		t.Fatalf("expected live Service online=true with last_seen_at, got %+v", gotSvcLive)
	}
	if gotSvcLive.Notes != "Operator-maintained cluster UI" {
		t.Fatalf("expected Service operator notes untouched, got %q", gotSvcLive.Notes)
	}

	gotSvcClosed := decodeService(t, getRequest(t, env.handler, "/api/v1/services/"+svcClosed.ID, "", env.cookie))
	if gotSvcClosed.Online == nil || *gotSvcClosed.Online {
		t.Fatalf("expected closed Service online=false, got %v", gotSvcClosed.Online)
	}

	gotNodeB := decodeNodeDetail(t, getRequest(t, env.handler, "/api/v1/nodes/"+nodeB.ID, "", env.cookie))
	if gotNodeB.Online == nil || *gotNodeB.Online {
		t.Fatalf("expected in-scope offline Node B online=false, got %v", gotNodeB.Online)
	}
	if gotNodeB.Status != inventory.NodeStatusMaintenance {
		t.Fatalf("expected Node B operator status=maintenance preserved, got %q", gotNodeB.Status)
	}
	gotIPB := decodeIPAlloc(t, getRequest(t, env.handler, "/api/v1/ip-allocations/"+ipB.ID, "", env.cookie))
	if gotIPB.Online == nil || *gotIPB.Online {
		t.Fatalf("expected in-scope offline IP B online=false, got %v", gotIPB.Online)
	}

	gotNodeC := decodeNodeDetail(t, getRequest(t, env.handler, "/api/v1/nodes/"+nodeC.ID, "", env.cookie))
	if gotNodeC.Online != nil || gotNodeC.LastSeenAt != nil {
		t.Fatalf("expected out-of-scope Node C untouched, got online=%v last_seen=%v", gotNodeC.Online, gotNodeC.LastSeenAt)
	}
	gotIPC := decodeIPAlloc(t, getRequest(t, env.handler, "/api/v1/ip-allocations/"+ipC.ID, "", env.cookie))
	if gotIPC.Online != nil {
		t.Fatalf("expected out-of-scope IP C untouched, got online=%v", gotIPC.Online)
	}

	// 2. Verify main inventory was NOT auto-mutated (still 3 nodes, 2 services).
	nodesListRec := getRequest(t, env.handler, "/api/v1/nodes", "", env.cookie)
	var nodesPage inventory.NodeListResult
	_ = json.Unmarshal(nodesListRec.Body.Bytes(), &nodesPage)
	if nodesPage.Total != 3 {
		t.Fatalf("expected 3 nodes (no auto-insert), got %d", nodesPage.Total)
	}

	// 3. Verify Discovery Inbox staged 3 pending items: Grafana service on 10.0.80.1:3000 + hosts 10.0.80.3 & 10.0.80.4.
	inboxRec := getRequest(t, env.handler, "/api/v1/discovery/inbox?status=pending", "", env.cookie)
	if inboxRec.Code != http.StatusOK {
		t.Fatalf("list inbox status=%d body=%s", inboxRec.Code, inboxRec.Body.String())
	}
	var inbox discovery.InboxListResult
	_ = json.Unmarshal(inboxRec.Body.Bytes(), &inbox)
	if inbox.Total != 3 || inbox.Counts.Pending != 3 {
		t.Fatalf("expected 3 pending inbox items, got total=%d counts=%+v", inbox.Total, inbox.Counts)
	}

	summaryRec := getRequest(t, env.handler, "/api/v1/discovery/inbox/summary", "", env.cookie)
	var summary discovery.InboxCounts
	_ = json.Unmarshal(summaryRec.Body.Bytes(), &summary)
	if summary.Pending != 3 {
		t.Fatalf("expected inbox summary pending=3, got %+v", summary)
	}

	// 4. Repeat scan #2 -> verify deduplication (still 3 pending items, seen_count incremented to 2).
	triggerScanAndWait(t, env, profile.ID)
	inbox2Rec := getRequest(t, env.handler, "/api/v1/discovery/inbox?status=pending", "", env.cookie)
	var inbox2 discovery.InboxListResult
	_ = json.Unmarshal(inbox2Rec.Body.Bytes(), &inbox2)
	if inbox2.Total != 3 || inbox2.Counts.Pending != 3 {
		t.Fatalf("expected 3 deduplicated inbox items after repeat scan, got %d", inbox2.Total)
	}
	for _, it := range inbox2.Items {
		if it.SeenCount != 2 {
			t.Fatalf("expected seen_count=2 on %s (%s), got %d", it.IPAddress, it.ItemType, it.SeenCount)
		}
	}
}

func TestDiscoveryInboxPromoteMergeIgnoreAndRepeatScanSuppression(t *testing.T) {
	t.Parallel()

	prober := newFakeNetProber()
	prober.rawOK = false

	haAddr := startLoopbackHTTPListener(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><head><title>Home Assistant</title></head><body>home-assistant</body></html>`))
	}))
	grafanaAddr := startLoopbackHTTPListener(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><head><title>Grafana</title></head><body>grafanaBootData</body></html>`))
	}))
	jellyfinAddr := startLoopbackHTTPListener(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Application", "Jellyfin")
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><head><title>Jellyfin</title></head><body>Jellyfin</body></html>`))
	}))
	portainerAddr := startLoopbackHTTPListener(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html ng-app="portainer"><head><title>Portainer</title></head><body>Portainer</body></html>`))
	}))

	// 10.0.85.1 = known host with a new unknown service on port 3000 (Grafana) and 9000 (Portainer).
	prober.tcpRoutes["10.0.85.1:3000"] = grafanaAddr
	prober.tcpRoutes["10.0.85.1:9000"] = portainerAddr
	prober.macs["10.0.85.1"] = "52:54:00:11:22:01"

	// 10.0.85.2 = completely unknown host (will be PROMOTED into Node + IP + Service).
	prober.tcpRoutes["10.0.85.2:8123"] = haAddr
	prober.macs["10.0.85.2"] = "52:54:00:11:22:02"
	prober.mdns["10.0.85.2"] = "homeassistant.local"

	// 10.0.85.3 = unknown host with same MAC as 10.0.85.1 (will be MERGED as extra IP onto existing Node).
	prober.tcpRoutes["10.0.85.3:8096"] = jellyfinAddr
	prober.macs["10.0.85.3"] = "52:54:00:11:22:01"

	// 10.0.85.4 = noisy transient device (will be IGNORED and suppressed on repeat scan).
	prober.tcpRoutes["10.0.85.4:8096"] = jellyfinAddr
	prober.macs["10.0.85.4"] = "52:54:00:11:22:04"

	env := newDiscoveryTestEnv(t, prober)

	subRec := postJSON(t, env.handler, "/api/v1/subnets", map[string]any{
		"name": "Main Lab",
		"cidr": "10.0.85.0/29",
	}, env.cookie)
	var sub inventory.Subnet
	_ = json.Unmarshal(subRec.Body.Bytes(), &sub)

	nodeRec := postJSON(t, env.handler, "/api/v1/nodes", map[string]any{
		"name":      "app-server-01",
		"node_type": "vm",
		"status":    "active",
	}, env.cookie)
	var existingNode inventory.NodeDetail
	_ = json.Unmarshal(nodeRec.Body.Bytes(), &existingNode)

	ipRec := postJSON(t, env.handler, "/api/v1/ip-allocations", map[string]any{
		"subnet_id":       sub.ID,
		"address":         "10.0.85.1",
		"mac_address":     "52:54:00:11:22:01",
		"allocation_type": "static",
		"status":          "active",
		"node_id":         existingNode.ID,
	}, env.cookie)
	var existingIP inventory.IPAllocation
	_ = json.Unmarshal(ipRec.Body.Bytes(), &existingIP)

	// An existing service with missing URL/app_type so we can test Merge into existing Service.
	existingSvcRec := postJSON(t, env.handler, "/api/v1/services", map[string]any{
		"name":     "Container UI",
		"node_id":  existingNode.ID,
		"protocol": "http",
		"status":   "active",
	}, env.cookie)
	var existingSvc inventory.HostedService
	_ = json.Unmarshal(existingSvcRec.Body.Bytes(), &existingSvc)

	profRec := postJSON(t, env.handler, "/api/v1/discovery/profiles", map[string]any{
		"name":       "Triage Test Scan",
		"subnet_ids": []string{sub.ID},
		"ports":      []int{3000, 8096, 8123, 9000},
	}, env.cookie)
	var profile discovery.ScanProfile
	_ = json.Unmarshal(profRec.Body.Bytes(), &profile)

	triggerScanAndWait(t, env, profile.ID)

	inboxRec := getRequest(t, env.handler, "/api/v1/discovery/inbox?status=pending", "", env.cookie)
	var inbox discovery.InboxListResult
	_ = json.Unmarshal(inboxRec.Body.Bytes(), &inbox)
	if inbox.Total != 5 {
		t.Fatalf("expected 5 pending inbox items (2 services on .1 + 3 hosts .2/.3/.4), got %d: %+v", inbox.Total, inbox.Items)
	}

	var itemHA, itemSecondNIC, itemNoisy, itemGrafana, itemPortainer *discovery.InboxItem
	for i := range inbox.Items {
		it := &inbox.Items[i]
		switch {
		case it.IPAddress == "10.0.85.2" && it.ItemType == discovery.InboxItemTypeHost:
			itemHA = it
		case it.IPAddress == "10.0.85.3" && it.ItemType == discovery.InboxItemTypeHost:
			itemSecondNIC = it
		case it.IPAddress == "10.0.85.4" && it.ItemType == discovery.InboxItemTypeHost:
			itemNoisy = it
		case it.IPAddress == "10.0.85.1" && it.ItemType == discovery.InboxItemTypeService && it.Port != nil && *it.Port == 3000:
			itemGrafana = it
		case it.IPAddress == "10.0.85.1" && it.ItemType == discovery.InboxItemTypeService && it.Port != nil && *it.Port == 9000:
			itemPortainer = it
		}
	}
	if itemHA == nil || itemSecondNIC == nil || itemNoisy == nil || itemGrafana == nil || itemPortainer == nil {
		t.Fatalf("missing expected inbox items: ha=%v nic=%v noisy=%v grafana=%v portainer=%v", itemHA, itemSecondNIC, itemNoisy, itemGrafana, itemPortainer)
	}
	if itemSecondNIC.MatchedNodeID == nil || *itemSecondNIC.MatchedNodeID != existingNode.ID {
		t.Fatalf("expected MAC-matched host 10.0.85.3 to suggest existingNode %s, got %v", existingNode.ID, itemSecondNIC.MatchedNodeID)
	}

	// 1. PROMOTE 10.0.85.2 into a new Node + IP Allocation + Service (Home Assistant).
	promRec := postJSON(t, env.handler, "/api/v1/discovery/inbox/"+itemHA.ID+"/promote", map[string]any{
		"create_node":          true,
		"node_name":            "homeassistant",
		"node_type":            "appliance",
		"create_ip_allocation": true,
		"subnet_id":            sub.ID,
		"create_service":       true,
		"service_name":         "Home Assistant",
	}, env.cookie)
	if promRec.Code != http.StatusOK {
		t.Fatalf("promote failed: %d %s", promRec.Code, promRec.Body.String())
	}
	var promRes discovery.PromoteInboxResult
	_ = json.Unmarshal(promRec.Body.Bytes(), &promRes)
	if promRes.Item.Status != discovery.InboxStatusPromoted || promRes.NodeID == nil || promRes.IPAllocationID == nil || promRes.ServiceID == nil {
		t.Fatalf("unexpected promote result: %+v", promRes)
	}

	// Verify promoted node/IP/service exist in inventory with online telemetry set.
	promNode := decodeNodeDetail(t, getRequest(t, env.handler, "/api/v1/nodes/"+*promRes.NodeID, "", env.cookie))
	if promNode.Online == nil || !*promNode.Online || len(promNode.IPAllocations) != 1 || len(promNode.Services) != 1 {
		t.Fatalf("expected promoted node with IP and service online, got %+v", promNode)
	}

	// 2. MERGE 10.0.85.3 (second NIC + Jellyfin) into existingNode (attach IP + create Service).
	mergeNodeRec := postJSON(t, env.handler, "/api/v1/discovery/inbox/"+itemSecondNIC.ID+"/merge", map[string]any{
		"target_type":    "node",
		"target_node_id": existingNode.ID,
		"attach_ip":      true,
		"subnet_id":      sub.ID,
		"create_service": true,
		"service_name":   "Jellyfin Media",
	}, env.cookie)
	if mergeNodeRec.Code != http.StatusOK {
		t.Fatalf("merge into node failed: %d %s", mergeNodeRec.Code, mergeNodeRec.Body.String())
	}
	var mergeNodeRes discovery.MergeInboxResult
	_ = json.Unmarshal(mergeNodeRec.Body.Bytes(), &mergeNodeRes)
	if mergeNodeRes.Item.Status != discovery.InboxStatusMerged || mergeNodeRes.IPAllocationID == nil || mergeNodeRes.ServiceID == nil {
		t.Fatalf("unexpected merge-into-node result: %+v", mergeNodeRes)
	}

	// 3. PROMOTE Grafana service on existingNode (without creating a duplicate node/IP).
	promSvcRec := postJSON(t, env.handler, "/api/v1/discovery/inbox/"+itemGrafana.ID+"/promote", map[string]any{
		"create_service":            true,
		"existing_node_id":          existingNode.ID,
		"existing_ip_allocation_id": existingIP.ID,
		"service_name":              "Grafana",
	}, env.cookie)
	if promSvcRec.Code != http.StatusOK {
		t.Fatalf("promote service failed: %d %s", promSvcRec.Code, promSvcRec.Body.String())
	}

	// 4. MERGE Portainer finding into existingSvc (filling port, URL, and app_type).
	mergeSvcRec := postJSON(t, env.handler, "/api/v1/discovery/inbox/"+itemPortainer.ID+"/merge", map[string]any{
		"target_type":       "service",
		"target_service_id": existingSvc.ID,
		"update_port":       true,
		"update_url":        true,
		"update_app_type":   true,
	}, env.cookie)
	if mergeSvcRec.Code != http.StatusOK {
		t.Fatalf("merge into service failed: %d %s", mergeSvcRec.Code, mergeSvcRec.Body.String())
	}
	gotMergedSvc := decodeService(t, getRequest(t, env.handler, "/api/v1/services/"+existingSvc.ID, "", env.cookie))
	if gotMergedSvc.Port == nil || *gotMergedSvc.Port != 9000 || gotMergedSvc.AppType != "portainer" || gotMergedSvc.Online == nil || !*gotMergedSvc.Online {
		t.Fatalf("expected merged service updated with port 9000, app_type=portainer, online=true, got %+v", gotMergedSvc)
	}

	// 5. IGNORE noisy host 10.0.85.4.
	ignRec := postJSON(t, env.handler, "/api/v1/discovery/inbox/"+itemNoisy.ID+"/ignore", map[string]any{
		"resolution_note": "Guest laptop",
	}, env.cookie)
	if ignRec.Code != http.StatusOK {
		t.Fatalf("ignore failed: %d %s", ignRec.Code, ignRec.Body.String())
	}

	// 6. Repeat scan: all promoted/merged assets now match inventory AND ignored 10.0.85.4 stays suppressed!
	triggerScanAndWait(t, env, profile.ID)

	afterSummaryRec := getRequest(t, env.handler, "/api/v1/discovery/inbox/summary", "", env.cookie)
	var afterSummary discovery.InboxCounts
	_ = json.Unmarshal(afterSummaryRec.Body.Bytes(), &afterSummary)
	if afterSummary.Pending != 0 || afterSummary.Ignored != 1 || afterSummary.Promoted != 2 || afterSummary.Merged != 2 {
		t.Fatalf("expected pending=0 ignored=1 promoted=2 merged=2 after repeat scan, got %+v", afterSummary)
	}

	// Verify ignored item saw the repeat scan quietly (seen_count incremented to 2, still ignored).
	ignListRec := getRequest(t, env.handler, "/api/v1/discovery/inbox?status=ignored", "", env.cookie)
	var ignList discovery.InboxListResult
	_ = json.Unmarshal(ignListRec.Body.Bytes(), &ignList)
	if len(ignList.Items) != 1 || ignList.Items[0].SeenCount != 2 || ignList.Items[0].Status != discovery.InboxStatusIgnored {
		t.Fatalf("expected suppressed ignored item with seen_count=2, got %+v", ignList.Items)
	}

	// 7. UN-IGNORE 10.0.85.4 -> restores back to pending.
	unignRec := postJSON(t, env.handler, "/api/v1/discovery/inbox/"+itemNoisy.ID+"/unignore", nil, env.cookie)
	if unignRec.Code != http.StatusOK {
		t.Fatalf("unignore failed: %d %s", unignRec.Code, unignRec.Body.String())
	}
	var restored discovery.InboxItem
	_ = json.Unmarshal(unignRec.Body.Bytes(), &restored)
	if restored.Status != discovery.InboxStatusPending {
		t.Fatalf("expected restored status=pending, got %q", restored.Status)
	}
}

func decodeNodeDetail(t *testing.T, rec *httptest.ResponseRecorder) inventory.NodeDetail {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("GET node status=%d body=%s", rec.Code, rec.Body.String())
	}
	var n inventory.NodeDetail
	if err := json.Unmarshal(rec.Body.Bytes(), &n); err != nil {
		t.Fatalf("decode node detail: %v", err)
	}
	return n
}

func decodeIPAlloc(t *testing.T, rec *httptest.ResponseRecorder) inventory.IPAllocation {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("GET ip allocation status=%d body=%s", rec.Code, rec.Body.String())
	}
	var a inventory.IPAllocation
	if err := json.Unmarshal(rec.Body.Bytes(), &a); err != nil {
		t.Fatalf("decode ip allocation: %v", err)
	}
	return a
}

func decodeService(t *testing.T, rec *httptest.ResponseRecorder) inventory.HostedService {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("GET service status=%d body=%s", rec.Code, rec.Body.String())
	}
	var s inventory.HostedService
	if err := json.Unmarshal(rec.Body.Bytes(), &s); err != nil {
		t.Fatalf("decode service: %v", err)
	}
	return s
}
