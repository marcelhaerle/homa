package discovery

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"homa/internal/db"
	"homa/internal/inventory"
)

const (
	// InboxItemTypeHost indicates an unrecognized device or IP interface staged in the Discovery Inbox.
	InboxItemTypeHost = "host"
	// InboxItemTypeService indicates an unrecognized open port/application on an already-known host.
	InboxItemTypeService = "service"

	// InboxStatusPending indicates the finding awaits operator triage.
	InboxStatusPending = "pending"
	// InboxStatusPromoted indicates the operator promoted the finding into new inventory asset(s).
	InboxStatusPromoted = "promoted"
	// InboxStatusMerged indicates the operator merged the finding into an existing Node or Service.
	InboxStatusMerged = "merged"
	// InboxStatusIgnored indicates the operator suppressed the finding so repeat scans stay quiet.
	InboxStatusIgnored = "ignored"
)

// InboxCounts summarizes Discovery Inbox item counts by triage status.
type InboxCounts struct {
	Pending  int `json:"pending" doc:"Number of unrecognized findings awaiting operator triage"`
	Ignored  int `json:"ignored" doc:"Number of suppressed findings"`
	Promoted int `json:"promoted" doc:"Number of findings promoted into new inventory assets"`
	Merged   int `json:"merged" doc:"Number of findings merged into existing inventory assets"`
	Total    int `json:"total" doc:"Total findings across all statuses"`
}

// InboxItem represents a deduplicated Discovery Inbox finding awaiting or having completed triage.
type InboxItem struct {
	ID                     string           `json:"id" doc:"Unique Discovery Inbox item identifier"`
	DedupeKey              string           `json:"dedupe_key" doc:"Stable deduplication key across repeat scans"`
	ItemType               string           `json:"item_type" doc:"Finding category (host or service)"`
	Status                 string           `json:"status" doc:"Triage status (pending, promoted, merged, ignored)"`
	ProviderType           string           `json:"provider_type" doc:"Discovery provider that observed this finding"`
	ProfileID              *string          `json:"profile_id,omitempty" doc:"Originating scan profile ID"`
	LastScanRunID          *string          `json:"last_scan_run_id,omitempty" doc:"Most recent scan run that observed this finding"`
	SubnetID               *string          `json:"subnet_id,omitempty" doc:"Matched inventory subnet ID by CIDR containment, if any"`
	SubnetName             string           `json:"subnet_name,omitempty" doc:"Matched inventory subnet name, if any"`
	SubnetCIDR             string           `json:"subnet_cidr,omitempty" doc:"Matched inventory subnet CIDR, if any"`
	IPAddress              string           `json:"ip_address" doc:"Discovered IP address"`
	MACAddress             string           `json:"mac_address,omitempty" doc:"Discovered lowercase MAC address, if observed"`
	Hostname               string           `json:"hostname,omitempty" doc:"Primary discovered hostname"`
	Hostnames              []string         `json:"hostnames" doc:"All discovered hostnames (rDNS, mDNS, TLS SANs)"`
	Port                   *int             `json:"port,omitempty" doc:"Discovered TCP port (primary port for hosts, listening port for services)"`
	Protocol               string           `json:"protocol,omitempty" doc:"Detected transport/application protocol (tcp, http, https)"`
	URL                    string           `json:"url,omitempty" doc:"Detected HTTP/HTTPS URL, if any"`
	AppType                string           `json:"app_type,omitempty" doc:"Fingerprinted application slug (e.g. proxmox, grafana)"`
	AppName                string           `json:"app_name,omitempty" doc:"Human-readable fingerprinted application name"`
	TLSSANs                []string         `json:"tls_sans" doc:"Observed TLS certificate SANs"`
	OpenPorts              []DiscoveredPort `json:"open_ports" doc:"Open TCP ports and fingerprints observed on this finding"`
	FingerprintSummary     string           `json:"fingerprint_summary,omitempty" doc:"Concise summary of open ports and fingerprinted apps"`
	MatchedNodeID          *string          `json:"matched_node_id,omitempty" doc:"Existing Node ID matched by IP or MAC, if any"`
	MatchedNodeName        string           `json:"matched_node_name,omitempty" doc:"Display name of matched existing Node, if any"`
	MatchedIPAllocationID  *string          `json:"matched_ip_allocation_id,omitempty" doc:"Existing IP Allocation ID matched by IP, if any"`
	ResolvedNodeID         *string          `json:"resolved_node_id,omitempty" doc:"Inventory Node ID created or merged into"`
	ResolvedNodeName       string           `json:"resolved_node_name,omitempty" doc:"Display name of resolved Node, if still present"`
	ResolvedIPAllocationID *string          `json:"resolved_ip_allocation_id,omitempty" doc:"Inventory IP Allocation ID created or merged into"`
	ResolvedServiceID      *string          `json:"resolved_service_id,omitempty" doc:"Inventory Service ID created or merged into"`
	ResolvedServiceName    string           `json:"resolved_service_name,omitempty" doc:"Display name of resolved Service, if still present"`
	ResolutionNote         string           `json:"resolution_note,omitempty" doc:"Optional operator note explaining ignore/merge/promote action"`
	SeenCount              int              `json:"seen_count" doc:"Number of scans that have observed this finding"`
	FirstSeenAt            time.Time        `json:"first_seen_at" doc:"UTC timestamp when first discovered"`
	LastSeenAt             time.Time        `json:"last_seen_at" doc:"UTC timestamp when most recently discovered"`
	ResolvedAt             *time.Time       `json:"resolved_at,omitempty" doc:"UTC timestamp when promoted, merged, or ignored"`
	CreatedAt              time.Time        `json:"created_at" doc:"UTC creation timestamp"`
	UpdatedAt              time.Time        `json:"updated_at" doc:"UTC last-updated timestamp"`
}

// InboxListResult holds a paginated, filtered page of Discovery Inbox items plus status counts.
type InboxListResult struct {
	Items      []InboxItem `json:"items" doc:"Discovery Inbox items on the requested page"`
	Total      int         `json:"total" doc:"Total items matching active filters"`
	Page       int         `json:"page" doc:"Current 1-indexed page number"`
	PageSize   int         `json:"page_size" doc:"Items per page"`
	TotalPages int         `json:"total_pages" doc:"Total pages available"`
	Counts     InboxCounts `json:"counts" doc:"Global inbox counts across pending, ignored, promoted, and merged statuses"`
}

// ListInboxInput configures Discovery Inbox filtering and pagination.
type ListInboxInput struct {
	Status   string
	ItemType string
	Search   string
	Page     int
	PageSize int
}

// PromoteInboxInput configures promoting a Discovery Inbox finding into new inventory assets.
type PromoteInboxInput struct {
	CreateNode             bool
	NodeName               string
	NodeType               string
	NodeStatus             string
	ParentNodeID           *string
	NodeNotes              string
	ExistingNodeID         *string
	CreateIPAllocation     bool
	SubnetID               string
	Address                string
	MACAddress             string
	AllocationType         string
	ExistingIPAllocationID *string
	CreateService          bool
	ServiceName            string
	Port                   *int
	Protocol               string
	URL                    string
	AppType                string
	ServiceNotes           string
}

// PromoteInboxResult returns the updated inbox item and identifiers of newly created inventory assets.
type PromoteInboxResult struct {
	Item           InboxItem `json:"item" doc:"Updated Discovery Inbox item marked promoted"`
	NodeID         *string   `json:"node_id,omitempty" doc:"Created or linked inventory Node ID"`
	IPAllocationID *string   `json:"ip_allocation_id,omitempty" doc:"Created or linked inventory IP Allocation ID"`
	ServiceID      *string   `json:"service_id,omitempty" doc:"Created inventory Service ID"`
}

// MergeInboxInput configures merging a Discovery Inbox finding into an existing Node or Service.
type MergeInboxInput struct {
	TargetType      string // "node" or "service"
	TargetNodeID    string
	AttachIP        bool
	SubnetID        string
	Address         string
	MACAddress      string
	AllocationType  string
	CreateService   bool
	ServiceName     string
	Port            *int
	Protocol        string
	URL             string
	AppType         string
	TargetServiceID string
	UpdatePort      bool
	UpdateURL       bool
	UpdateAppType   bool
	ResolutionNote  string
}

// MergeInboxResult returns the updated inbox item and target inventory references.
type MergeInboxResult struct {
	Item           InboxItem `json:"item" doc:"Updated Discovery Inbox item marked merged"`
	NodeID         *string   `json:"node_id,omitempty" doc:"Merged inventory Node ID"`
	IPAllocationID *string   `json:"ip_allocation_id,omitempty" doc:"Attached or updated IP Allocation ID"`
	ServiceID      *string   `json:"service_id,omitempty" doc:"Merged or created Service ID"`
}

// ReconcileSummary aggregates reconciliation and telemetry outcomes for a completed scan run.
type ReconcileSummary struct {
	NodesOnline     int
	NodesOffline    int
	IPsOnline       int
	IPsOffline      int
	ServicesOnline  int
	ServicesOffline int
	InboxCreated    int
	InboxUpdated    int
	InboxSuppressed int
}

// reconcileScanRun matches a completed scan run's findings against inventory by MAC, IP, and port:
// updating online/offline + last_seen_at telemetry on known in-scope assets and staging unrecognized
// devices, IPs, ports, and applications in the deduplicated Discovery Inbox.
func (s *Service) reconcileScanRun(ctx context.Context, run ScanRun, findings []ScanFinding) (ReconcileSummary, error) {
	var summary ReconcileSummary
	if s.inv == nil || s.repo == nil {
		return summary, nil
	}

	snap, err := s.inv.SnapshotForReconciliation(ctx)
	if err != nil {
		return summary, fmt.Errorf("load inventory snapshot for reconciliation: %w", err)
	}

	// Parse scanned CIDR scopes and port sets so offline transitions only affect in-scope assets.
	scannedPrefixes := parsePrefixList(run.Targets)
	scannedPorts := make(map[int]struct{}, len(run.Ports))
	for _, p := range run.Ports {
		scannedPorts[p] = struct{}{}
	}

	// Build subnet lookup list sorted most-specific prefix first for CIDR containment matching.
	type parsedSubnet struct {
		rec    db.SubnetRecord
		prefix netip.Prefix
	}
	parsedSubnets := make([]parsedSubnet, 0, len(snap.Subnets))
	for _, sub := range snap.Subnets {
		if p, parseErr := netip.ParsePrefix(sub.CIDR); parseErr == nil {
			parsedSubnets = append(parsedSubnets, parsedSubnet{rec: sub, prefix: p.Masked()})
		}
	}
	sort.Slice(parsedSubnets, func(i, j int) bool {
		return parsedSubnets[i].prefix.Bits() > parsedSubnets[j].prefix.Bits()
	})
	matchSubnetForIP := func(ipStr string, existing *string) *string {
		if existing != nil && *existing != "" {
			return existing
		}
		addr, parseErr := netip.ParseAddr(ipStr)
		if parseErr != nil {
			return nil
		}
		for _, ps := range parsedSubnets {
			if ps.prefix.Contains(addr) {
				id := ps.rec.ID
				return &id
			}
		}
		return nil
	}

	// Index existing IP allocations by IP and by normalized MAC, plus services by allocation and node.
	allocByIP := make(map[string]db.IPAllocationRecord, len(snap.IPAllocations))
	allocByMAC := make(map[string]db.IPAllocationRecord)
	allocsByNode := make(map[string][]db.IPAllocationRecord)
	for _, alloc := range snap.IPAllocations {
		allocByIP[alloc.Address] = alloc
		if mac := strings.ToLower(strings.TrimSpace(alloc.MACAddress)); mac != "" {
			if _, exists := allocByMAC[mac]; !exists {
				allocByMAC[mac] = alloc
			}
		}
		if alloc.NodeID != nil && *alloc.NodeID != "" {
			allocsByNode[*alloc.NodeID] = append(allocsByNode[*alloc.NodeID], alloc)
		}
	}

	servicesByAlloc := make(map[string][]db.ServiceRecord)
	servicesByNode := make(map[string][]db.ServiceRecord)
	for _, svc := range snap.Services {
		servicesByNode[svc.NodeID] = append(servicesByNode[svc.NodeID], svc)
		if svc.IPAllocationID != nil && *svc.IPAllocationID != "" {
			servicesByAlloc[*svc.IPAllocationID] = append(servicesByAlloc[*svc.IPAllocationID], svc)
		}
	}

	// Track which inventory assets were observed live during this scan run.
	liveAllocSeenAt := make(map[string]time.Time)
	liveNodeSeenAt := make(map[string]time.Time)
	liveServiceSeenAt := make(map[string]time.Time)

	for _, f := range findings {
		seenAt := f.DiscoveredAt
		if seenAt.IsZero() {
			seenAt = s.nowFunc()
		}
		macNorm := strings.ToLower(strings.TrimSpace(f.MACAddress))
		resolvedSubnetID := matchSubnetForIP(f.IPAddress, f.SubnetID)

		if alloc, ipMatched := allocByIP[f.IPAddress]; ipMatched {
			liveAllocSeenAt[alloc.ID] = seenAt
			if alloc.NodeID != nil && *alloc.NodeID != "" {
				liveNodeSeenAt[*alloc.NodeID] = seenAt
			}

			// Reconcile open ports against known services on this IP/Node.
			for _, dp := range f.OpenPorts {
				matchedServices := findMatchingServices(alloc, dp.Port, servicesByAlloc, servicesByNode)
				if len(matchedServices) > 0 {
					for _, svc := range matchedServices {
						liveServiceSeenAt[svc.ID] = seenAt
					}
					continue
				}

				// Unrecognized port/application on an already-managed IP/Node -> stage as service inbox item.
				allocID := alloc.ID
				subID := alloc.SubnetID
				action, stageErr := s.stageInboxCandidate(ctx, inboxCandidate{
					DedupeKey:             fmt.Sprintf("service:%s:%d/%s", f.IPAddress, dp.Port, normalizePortProto(dp)),
					ItemType:              InboxItemTypeService,
					ProviderType:          run.ProviderType,
					ProfileID:             &run.ProfileID,
					ScanRunID:             &run.ID,
					SubnetID:              &subID,
					IPAddress:             f.IPAddress,
					MACAddress:            firstNonEmpty(macNorm, alloc.MACAddress),
					Hostname:              firstNonEmpty(f.Hostnames...),
					Hostnames:             f.Hostnames,
					Port:                  intPtr(dp.Port),
					Protocol:              serviceProtocolForPort(dp),
					URL:                   dp.URL,
					AppType:               portAppType(dp),
					AppName:               portAppName(dp),
					TLSSANs:               portOrHostSANs(dp, f.TLSSANs),
					OpenPorts:             []DiscoveredPort{dp},
					FingerprintSummary:    portSummary([]DiscoveredPort{dp}),
					MatchedNodeID:         alloc.NodeID,
					MatchedIPAllocationID: &allocID,
					SeenAt:                seenAt,
				})
				if stageErr != nil {
					slog.Warn("failed to stage discovered service in inbox", "ip", f.IPAddress, "port", dp.Port, "error", stageErr)
				} else {
					tallyInboxAction(&summary, action)
				}
			}
			continue
		}

		// IP is not in inventory. Check if MAC matches an existing inventory allocation/node.
		var matchedNodeID *string
		if macNorm != "" {
			if macAlloc, macMatched := allocByMAC[macNorm]; macMatched && macAlloc.NodeID != nil && *macAlloc.NodeID != "" {
				nid := *macAlloc.NodeID
				matchedNodeID = &nid
				liveNodeSeenAt[nid] = seenAt
			}
		}

		dedupeKey := "host:ip:" + f.IPAddress
		if macNorm != "" && matchedNodeID == nil {
			dedupeKey = "host:mac:" + macNorm
		}
		primaryPort := pickPrimaryPort(f.OpenPorts)
		var portPtr *int
		proto, portURL, appType, appName := "", "", "", f.PrimaryApp
		if primaryPort != nil {
			portPtr = intPtr(primaryPort.Port)
			proto = serviceProtocolForPort(*primaryPort)
			portURL = primaryPort.URL
			appType = portAppType(*primaryPort)
			if pn := portAppName(*primaryPort); pn != "" {
				appName = pn
			}
		}

		action, stageErr := s.stageInboxCandidate(ctx, inboxCandidate{
			DedupeKey:          dedupeKey,
			ItemType:           InboxItemTypeHost,
			ProviderType:       run.ProviderType,
			ProfileID:          &run.ProfileID,
			ScanRunID:          &run.ID,
			SubnetID:           resolvedSubnetID,
			IPAddress:          f.IPAddress,
			MACAddress:         macNorm,
			Hostname:           firstNonEmpty(f.Hostnames...),
			Hostnames:          f.Hostnames,
			Port:               portPtr,
			Protocol:           proto,
			URL:                portURL,
			AppType:            appType,
			AppName:            appName,
			TLSSANs:            f.TLSSANs,
			OpenPorts:          f.OpenPorts,
			FingerprintSummary: f.FingerprintSummary,
			MatchedNodeID:      matchedNodeID,
			SeenAt:             seenAt,
		})
		if stageErr != nil {
			slog.Warn("failed to stage discovered host in inbox", "ip", f.IPAddress, "error", stageErr)
		} else {
			tallyInboxAction(&summary, action)
		}
	}

	// Persist IP allocation telemetry (online for matched, offline for unreached in-scope IPs).
	inScopeAlloc := make(map[string]bool, len(snap.IPAllocations))
	for _, alloc := range snap.IPAllocations {
		if ts, online := liveAllocSeenAt[alloc.ID]; online {
			t := ts
			if err := s.inv.RecordIPAllocationTelemetry(ctx, alloc.ID, true, &t); err == nil {
				summary.IPsOnline++
			}
			inScopeAlloc[alloc.ID] = true
			continue
		}
		if ipInAnyPrefix(alloc.Address, scannedPrefixes) {
			inScopeAlloc[alloc.ID] = true
			if err := s.inv.RecordIPAllocationTelemetry(ctx, alloc.ID, false, nil); err == nil {
				summary.IPsOffline++
			}
		}
	}

	// Persist Node telemetry (online if any linked IP/MAC was seen live; offline if all linked IPs were in scope and none seen).
	for _, node := range snap.Nodes {
		if ts, online := liveNodeSeenAt[node.ID]; online {
			t := ts
			if err := s.inv.RecordNodeTelemetry(ctx, node.ID, true, &t); err == nil {
				summary.NodesOnline++
			}
			continue
		}
		nodeAllocs := allocsByNode[node.ID]
		if len(nodeAllocs) == 0 {
			continue
		}
		allInScope := true
		for _, a := range nodeAllocs {
			if !inScopeAlloc[a.ID] {
				allInScope = false
				break
			}
		}
		if allInScope {
			if err := s.inv.RecordNodeTelemetry(ctx, node.ID, false, nil); err == nil {
				summary.NodesOffline++
			}
		}
	}

	// Persist Service telemetry (online if matching port observed open; offline if host was in scope
	// and either host was offline or the TCP service's port was scanned and closed).
	for _, svc := range snap.Services {
		if ts, online := liveServiceSeenAt[svc.ID]; online {
			t := ts
			if err := s.inv.RecordServiceTelemetry(ctx, svc.ID, true, &t); err == nil {
				summary.ServicesOnline++
			}
			continue
		}
		if svc.Port == nil || strings.EqualFold(svc.Protocol, string(inventory.ServiceProtocolUDP)) {
			continue
		}
		hostInScope, hostOnline := serviceHostScanState(svc, inScopeAlloc, liveAllocSeenAt, allocsByNode, liveNodeSeenAt)
		if !hostInScope {
			continue
		}
		_, portWasScanned := scannedPorts[*svc.Port]
		if !hostOnline || portWasScanned {
			if err := s.inv.RecordServiceTelemetry(ctx, svc.ID, false, nil); err == nil {
				summary.ServicesOffline++
			}
		}
	}

	return summary, nil
}

type inboxCandidate struct {
	DedupeKey             string
	ItemType              string
	ProviderType          string
	ProfileID             *string
	ScanRunID             *string
	SubnetID              *string
	IPAddress             string
	MACAddress            string
	Hostname              string
	Hostnames             []string
	Port                  *int
	Protocol              string
	URL                   string
	AppType               string
	AppName               string
	TLSSANs               []string
	OpenPorts             []DiscoveredPort
	FingerprintSummary    string
	MatchedNodeID         *string
	MatchedIPAllocationID *string
	SeenAt                time.Time
}

func (s *Service) stageInboxCandidate(ctx context.Context, c inboxCandidate) (string, error) {
	now := s.nowFunc()
	existing, err := s.repo.GetInboxItemByDedupeKey(ctx, c.DedupeKey)
	if errors.Is(err, sql.ErrNoRows) && c.ItemType == InboxItemTypeHost {
		// Secondary dedupe: if a host was previously staged by IP before its MAC was observed (or vice versa),
		// update the existing host entry in place instead of creating a duplicate.
		existing, err = s.repo.FindHostInboxItemByIP(ctx, c.IPAddress)
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}

	if errors.Is(err, sql.ErrNoRows) {
		_, createErr := s.repo.CreateInboxItem(ctx, db.DiscoveryInboxItemRecord{
			ID:                    uuid.NewString(),
			DedupeKey:             c.DedupeKey,
			ItemType:              c.ItemType,
			Status:                InboxStatusPending,
			ProviderType:          c.ProviderType,
			ProfileID:             c.ProfileID,
			LastScanRunID:         c.ScanRunID,
			SubnetID:              c.SubnetID,
			IPAddress:             c.IPAddress,
			MACAddress:            c.MACAddress,
			Hostname:              c.Hostname,
			HostnamesJSON:         mustMarshalJSON(nonNilStrings(c.Hostnames), "[]"),
			Port:                  c.Port,
			Protocol:              c.Protocol,
			URL:                   c.URL,
			AppType:               c.AppType,
			AppName:               c.AppName,
			TLSSANsJSON:           mustMarshalJSON(nonNilStrings(c.TLSSANs), "[]"),
			OpenPortsJSON:         mustMarshalJSON(nonNilPorts(c.OpenPorts), "[]"),
			FingerprintSummary:    c.FingerprintSummary,
			MatchedNodeID:         c.MatchedNodeID,
			MatchedIPAllocationID: c.MatchedIPAllocationID,
			SeenCount:             1,
			FirstSeenAt:           c.SeenAt,
			LastSeenAt:            c.SeenAt,
			CreatedAt:             now,
			UpdatedAt:             now,
		})
		if createErr != nil {
			return "", createErr
		}
		return "created", nil
	}

	// Preserve ignored status so repeat scans suppress ignored items instead of re-creating inbox noise.
	// Keep promoted/merged items resolved unless all linked inventory references were deleted (SET NULL).
	nextStatus := existing.Status
	action := "updated"
	reopened := false
	switch existing.Status {
	case InboxStatusIgnored:
		action = "suppressed"
	case InboxStatusPromoted, InboxStatusMerged:
		if existing.ResolvedNodeID == nil && existing.ResolvedIPAllocationID == nil && existing.ResolvedServiceID == nil {
			nextStatus = InboxStatusPending
			reopened = true
		} else {
			action = "suppressed"
		}
	}

	// Only upgrade host dedupe_key from host:ip: -> host:mac: (never downgrade an existing host:mac: key
	// if a subsequent scan misses the MAC address).
	nextDedupeKey := existing.DedupeKey
	if c.DedupeKey != existing.DedupeKey &&
		(!strings.HasPrefix(existing.DedupeKey, "host:mac:") || !strings.HasPrefix(c.DedupeKey, "host:ip:")) {
		if _, dupErr := s.repo.GetInboxItemByDedupeKey(ctx, c.DedupeKey); errors.Is(dupErr, sql.ErrNoRows) {
			nextDedupeKey = c.DedupeKey
		}
	}

	existing.DedupeKey = nextDedupeKey
	existing.Status = nextStatus
	existing.ProviderType = c.ProviderType
	existing.ProfileID = c.ProfileID
	existing.LastScanRunID = c.ScanRunID
	if c.SubnetID != nil {
		existing.SubnetID = c.SubnetID
	}
	existing.IPAddress = c.IPAddress
	if c.MACAddress != "" {
		existing.MACAddress = c.MACAddress
	}
	if c.Hostname != "" {
		existing.Hostname = c.Hostname
	}
	if len(c.Hostnames) > 0 {
		existing.HostnamesJSON = mustMarshalJSON(c.Hostnames, "[]")
	}
	if c.Port != nil {
		existing.Port = c.Port
	}
	if c.Protocol != "" {
		existing.Protocol = c.Protocol
	}
	if c.URL != "" {
		existing.URL = c.URL
	}
	if c.AppType != "" {
		existing.AppType = c.AppType
	}
	if c.AppName != "" {
		existing.AppName = c.AppName
	}
	if len(c.TLSSANs) > 0 {
		existing.TLSSANsJSON = mustMarshalJSON(c.TLSSANs, "[]")
	}
	if len(c.OpenPorts) > 0 {
		existing.OpenPortsJSON = mustMarshalJSON(c.OpenPorts, "[]")
	}
	if c.FingerprintSummary != "" {
		existing.FingerprintSummary = c.FingerprintSummary
	}
	existing.MatchedNodeID = c.MatchedNodeID
	existing.MatchedIPAllocationID = c.MatchedIPAllocationID
	existing.SeenCount++
	existing.LastSeenAt = c.SeenAt
	existing.UpdatedAt = now

	if _, updErr := s.repo.UpdateInboxItemObservation(ctx, existing); updErr != nil {
		return "", updErr
	}
	if reopened {
		existing.ResolvedAt = nil
		existing.ResolutionNote = ""
		_, _ = s.repo.UpdateInboxItemResolution(ctx, existing)
	}
	return action, nil
}

// InboxSummary returns global Discovery Inbox counts by triage status.
func (s *Service) InboxSummary(ctx context.Context) (InboxCounts, error) {
	rows, err := s.repo.ListAllInboxItems(ctx)
	if err != nil {
		return InboxCounts{}, err
	}
	return computeInboxCounts(rows), nil
}

// ListInbox returns filtered, paginated Discovery Inbox entries plus status counts.
func (s *Service) ListInbox(ctx context.Context, in ListInboxInput) (InboxListResult, error) {
	rows, err := s.repo.ListAllInboxItems(ctx)
	if err != nil {
		return InboxListResult{}, err
	}
	counts := computeInboxCounts(rows)
	enrich := s.loadInboxEnrichment(ctx)

	statusFilter := strings.TrimSpace(strings.ToLower(in.Status))
	if statusFilter == "" {
		statusFilter = InboxStatusPending
	}
	typeFilter := strings.TrimSpace(strings.ToLower(in.ItemType))
	search := strings.ToLower(strings.TrimSpace(in.Search))

	filtered := make([]InboxItem, 0, len(rows))
	for _, row := range rows {
		if statusFilter != "all" && row.Status != statusFilter {
			continue
		}
		if typeFilter != "" && row.ItemType != typeFilter {
			continue
		}
		item := toInboxItem(row, enrich)
		if search != "" && !matchesInboxSearch(item, search) {
			continue
		}
		filtered = append(filtered, item)
	}

	page := in.Page
	if page < 1 {
		page = 1
	}
	pageSize := in.PageSize
	if pageSize < 1 {
		pageSize = 25
	}
	if pageSize > 100 {
		pageSize = 100
	}

	total := len(filtered)
	totalPages := 0
	if total > 0 {
		totalPages = (total + pageSize - 1) / pageSize
	}
	start := (page - 1) * pageSize
	if start >= total {
		return InboxListResult{
			Items:      []InboxItem{},
			Total:      total,
			Page:       page,
			PageSize:   pageSize,
			TotalPages: totalPages,
			Counts:     counts,
		}, nil
	}
	end := min(start+pageSize, total)
	return InboxListResult{
		Items:      filtered[start:end],
		Total:      total,
		Page:       page,
		PageSize:   pageSize,
		TotalPages: totalPages,
		Counts:     counts,
	}, nil
}

// GetInboxItem returns a single Discovery Inbox entry by ID.
func (s *Service) GetInboxItem(ctx context.Context, id string) (InboxItem, error) {
	rec, err := s.repo.GetInboxItemByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return InboxItem{}, ErrNotFound
		}
		return InboxItem{}, err
	}
	return toInboxItem(rec, s.loadInboxEnrichment(ctx)), nil
}

// PromoteInboxItem promotes a Discovery Inbox finding into a new Node, IP Allocation, and/or Service.
func (s *Service) PromoteInboxItem(ctx context.Context, id string, in PromoteInboxInput) (PromoteInboxResult, error) {
	if s.inv == nil {
		return PromoteInboxResult{}, fmt.Errorf("%w: inventory service is not configured", ErrValidation)
	}
	s.triageMu.Lock()
	defer s.triageMu.Unlock()

	rec, err := s.repo.GetInboxItemByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return PromoteInboxResult{}, ErrNotFound
		}
		return PromoteInboxResult{}, err
	}
	if rec.Status == InboxStatusPromoted || rec.Status == InboxStatusMerged {
		return PromoteInboxResult{}, fmt.Errorf("%w: inbox item has already been %s", ErrConflict, rec.Status)
	}
	if !in.CreateNode && !in.CreateIPAllocation && !in.CreateService {
		return PromoteInboxResult{}, fmt.Errorf("%w: select at least one asset to create (node, IP allocation, or service)", ErrValidation)
	}

	var (
		nodeID    *string
		ipAllocID *string
		serviceID *string
	)
	if in.ExistingNodeID != nil && strings.TrimSpace(*in.ExistingNodeID) != "" {
		trimmed := strings.TrimSpace(*in.ExistingNodeID)
		if _, nodeErr := s.inv.GetNode(ctx, trimmed); nodeErr != nil {
			return PromoteInboxResult{}, mapInventoryPromoteErr(nodeErr)
		}
		nodeID = &trimmed
	} else if rec.MatchedNodeID != nil && !in.CreateNode {
		nid := *rec.MatchedNodeID
		nodeID = &nid
	}
	if in.ExistingIPAllocationID != nil && strings.TrimSpace(*in.ExistingIPAllocationID) != "" {
		trimmed := strings.TrimSpace(*in.ExistingIPAllocationID)
		ipAllocID = &trimmed
	} else if !in.CreateNode && !in.CreateIPAllocation && rec.MatchedIPAllocationID != nil &&
		(nodeID == nil || (rec.MatchedNodeID != nil && *nodeID == *rec.MatchedNodeID)) {
		aid := *rec.MatchedIPAllocationID
		ipAllocID = &aid
	}

	if in.CreateService && !in.CreateNode && nodeID == nil {
		return PromoteInboxResult{}, fmt.Errorf("%w: creating a service requires creating a node or selecting an existing hosting node", ErrValidation)
	}

	seenAt := rec.LastSeenAt
	var (
		createdNodeID string
		createdIPID   string
		createdSvcID  string
	)
	rollbackCreated := func() {
		if createdSvcID != "" {
			_ = s.inv.DeleteService(ctx, createdSvcID)
		}
		if createdIPID != "" {
			_ = s.inv.DeleteIPAllocation(ctx, createdIPID)
		}
		if createdNodeID != "" {
			_ = s.inv.DeleteNode(ctx, createdNodeID)
		}
	}

	if in.CreateNode {
		nodeName := strings.TrimSpace(in.NodeName)
		if nodeName == "" {
			nodeName = firstNonEmpty(rec.Hostname, rec.IPAddress)
		}
		nodeType := strings.TrimSpace(in.NodeType)
		if nodeType == "" {
			nodeType = string(inventory.NodeTypeOther)
		}
		nodeStatus := strings.TrimSpace(in.NodeStatus)
		if nodeStatus == "" {
			nodeStatus = string(inventory.NodeStatusActive)
		}
		createdNode, createErr := s.inv.CreateNode(ctx, inventory.CreateNodeInput{
			Name:         nodeName,
			NodeType:     nodeType,
			Status:       nodeStatus,
			ParentNodeID: in.ParentNodeID,
			Notes:        in.NodeNotes,
		})
		if createErr != nil {
			return PromoteInboxResult{}, mapInventoryPromoteErr(createErr)
		}
		createdNodeID = createdNode.ID
		nid := createdNode.ID
		nodeID = &nid
		_ = s.inv.RecordNodeTelemetry(ctx, createdNode.ID, true, &seenAt)
	}

	if in.CreateIPAllocation {
		subnetID := strings.TrimSpace(in.SubnetID)
		if subnetID == "" && rec.SubnetID != nil {
			subnetID = *rec.SubnetID
		}
		addr := strings.TrimSpace(in.Address)
		if addr == "" {
			addr = rec.IPAddress
		}
		mac := strings.TrimSpace(in.MACAddress)
		if mac == "" {
			mac = rec.MACAddress
		}
		allocType := strings.TrimSpace(in.AllocationType)
		if allocType == "" {
			allocType = string(inventory.AllocationTypeStatic)
		}
		createdIP, createErr := s.inv.CreateIPAllocation(ctx, inventory.CreateIPAllocationInput{
			SubnetID:       subnetID,
			Address:        addr,
			MACAddress:     mac,
			AllocationType: allocType,
			Status:         string(inventory.AllocationStatusActive),
			NodeID:         nodeID,
		})
		if createErr != nil {
			rollbackCreated()
			return PromoteInboxResult{}, mapInventoryPromoteErr(createErr)
		}
		createdIPID = createdIP.ID
		aid := createdIP.ID
		ipAllocID = &aid
		_ = s.inv.RecordIPAllocationTelemetry(ctx, createdIP.ID, true, &seenAt)
	}

	if in.CreateService {
		createdSvc, createErr := s.createServiceFromInbox(ctx, rec, *nodeID, ipAllocID, in.ServiceName, in.Port, in.Protocol, in.URL, in.AppType, in.ServiceNotes)
		if createErr != nil {
			rollbackCreated()
			return PromoteInboxResult{}, createErr
		}
		createdSvcID = createdSvc.ID
		sid := createdSvc.ID
		serviceID = &sid
	}

	now := s.nowFunc()
	rec.Status = InboxStatusPromoted
	rec.ResolvedNodeID = nodeID
	rec.ResolvedIPAllocationID = ipAllocID
	rec.ResolvedServiceID = serviceID
	rec.ResolvedAt = &now
	rec.UpdatedAt = now

	updated, err := s.repo.UpdateInboxItemResolution(ctx, rec)
	if err != nil {
		rollbackCreated()
		return PromoteInboxResult{}, err
	}
	return PromoteInboxResult{
		Item:           toInboxItem(updated, s.loadInboxEnrichment(ctx)),
		NodeID:         nodeID,
		IPAllocationID: ipAllocID,
		ServiceID:      serviceID,
	}, nil
}

// MergeInboxItem merges a discovered IP/MAC/service finding into an existing Node or Service.
func (s *Service) MergeInboxItem(ctx context.Context, id string, in MergeInboxInput) (MergeInboxResult, error) {
	if s.inv == nil {
		return MergeInboxResult{}, fmt.Errorf("%w: inventory service is not configured", ErrValidation)
	}
	s.triageMu.Lock()
	defer s.triageMu.Unlock()

	rec, err := s.repo.GetInboxItemByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return MergeInboxResult{}, ErrNotFound
		}
		return MergeInboxResult{}, err
	}
	if rec.Status == InboxStatusPromoted || rec.Status == InboxStatusMerged {
		return MergeInboxResult{}, fmt.Errorf("%w: inbox item has already been %s", ErrConflict, rec.Status)
	}

	targetType := strings.TrimSpace(strings.ToLower(in.TargetType))
	seenAt := rec.LastSeenAt

	var (
		resolvedNodeID    *string
		resolvedIPAllocID *string
		resolvedServiceID *string
		createdIPID       string
		createdSvcID      string
	)
	rollbackCreated := func() {
		if createdSvcID != "" {
			_ = s.inv.DeleteService(ctx, createdSvcID)
		}
		if createdIPID != "" {
			_ = s.inv.DeleteIPAllocation(ctx, createdIPID)
		}
	}

	switch targetType {
	case "node":
		targetNodeID := strings.TrimSpace(in.TargetNodeID)
		if targetNodeID == "" {
			return MergeInboxResult{}, fmt.Errorf("%w: target_node_id is required when merging into a node", ErrValidation)
		}
		nodeDetail, nodeErr := s.inv.GetNode(ctx, targetNodeID)
		if nodeErr != nil {
			return MergeInboxResult{}, mapInventoryPromoteErr(nodeErr)
		}
		nid := nodeDetail.ID
		resolvedNodeID = &nid

		if in.AttachIP {
			addr := strings.TrimSpace(in.Address)
			if addr == "" {
				addr = rec.IPAddress
			}
			mac := strings.TrimSpace(in.MACAddress)
			if mac == "" {
				mac = rec.MACAddress
			}

			// Check if an IP allocation already exists for this IP address.
			existingAlloc, foundAlloc := s.findIPAllocationByAddress(ctx, addr)
			if foundAlloc {
				if existingAlloc.NodeID != nil && *existingAlloc.NodeID != targetNodeID {
					return MergeInboxResult{}, fmt.Errorf("%w: IP %s is already assigned to another node", ErrConflict, addr)
				}
				upd := inventory.UpdateIPAllocationInput{NodeID: &nid}
				if existingAlloc.MACAddress == "" && mac != "" {
					upd.MACAddress = &mac
				}
				updatedAlloc, updErr := s.inv.UpdateIPAllocation(ctx, existingAlloc.ID, upd)
				if updErr != nil {
					return MergeInboxResult{}, mapInventoryPromoteErr(updErr)
				}
				aid := updatedAlloc.ID
				resolvedIPAllocID = &aid
				_ = s.inv.RecordIPAllocationTelemetry(ctx, updatedAlloc.ID, true, &seenAt)
			} else {
				subnetID := strings.TrimSpace(in.SubnetID)
				if subnetID == "" && rec.SubnetID != nil {
					subnetID = *rec.SubnetID
				}
				allocType := strings.TrimSpace(in.AllocationType)
				if allocType == "" {
					allocType = string(inventory.AllocationTypeStatic)
				}
				createdAlloc, createErr := s.inv.CreateIPAllocation(ctx, inventory.CreateIPAllocationInput{
					SubnetID:       subnetID,
					Address:        addr,
					MACAddress:     mac,
					AllocationType: allocType,
					Status:         string(inventory.AllocationStatusActive),
					NodeID:         &nid,
				})
				if createErr != nil {
					return MergeInboxResult{}, mapInventoryPromoteErr(createErr)
				}
				createdIPID = createdAlloc.ID
				aid := createdAlloc.ID
				resolvedIPAllocID = &aid
				_ = s.inv.RecordIPAllocationTelemetry(ctx, createdAlloc.ID, true, &seenAt)
			}
		} else if rec.MatchedIPAllocationID != nil && rec.MatchedNodeID != nil && *rec.MatchedNodeID == targetNodeID {
			aid := *rec.MatchedIPAllocationID
			resolvedIPAllocID = &aid
		}

		if in.CreateService {
			createdSvc, svcErr := s.createServiceFromInbox(ctx, rec, targetNodeID, resolvedIPAllocID, in.ServiceName, in.Port, in.Protocol, in.URL, in.AppType, "")
			if svcErr != nil {
				rollbackCreated()
				return MergeInboxResult{}, svcErr
			}
			createdSvcID = createdSvc.ID
			sid := createdSvc.ID
			resolvedServiceID = &sid
		}

		_ = s.inv.RecordNodeTelemetry(ctx, targetNodeID, true, &seenAt)

	case "service":
		targetSvcID := strings.TrimSpace(in.TargetServiceID)
		if targetSvcID == "" {
			return MergeInboxResult{}, fmt.Errorf("%w: target_service_id is required when merging into a service", ErrValidation)
		}
		existingSvc, svcErr := s.inv.GetService(ctx, targetSvcID)
		if svcErr != nil {
			return MergeInboxResult{}, mapInventoryPromoteErr(svcErr)
		}
		nid := existingSvc.NodeID
		sid := existingSvc.ID
		resolvedNodeID = &nid
		resolvedServiceID = &sid
		resolvedIPAllocID = existingSvc.IPAllocationID

		upd := inventory.UpdateServiceInput{}
		needsUpdate := false
		if in.UpdatePort {
			port := in.Port
			if port == nil {
				port = rec.Port
			}
			if port != nil {
				upd.Port = port
				needsUpdate = true
			}
			proto := strings.TrimSpace(in.Protocol)
			if proto == "" {
				proto = rec.Protocol
			}
			if proto != "" {
				upd.Protocol = &proto
				needsUpdate = true
			}
		}
		if in.UpdateURL {
			u := strings.TrimSpace(in.URL)
			if u == "" {
				u = rec.URL
			}
			if u != "" {
				upd.URL = &u
				needsUpdate = true
			}
		}
		if in.UpdateAppType {
			at := strings.TrimSpace(in.AppType)
			if at == "" {
				at = rec.AppType
			}
			if at != "" {
				upd.AppType = &at
				needsUpdate = true
			}
		}
		if existingSvc.IPAllocationID == nil && rec.MatchedIPAllocationID != nil {
			if alloc, found := s.findIPAllocationByAddress(ctx, rec.IPAddress); found && (alloc.NodeID == nil || *alloc.NodeID == existingSvc.NodeID) {
				aid := alloc.ID
				upd.IPAllocationID = &aid
				resolvedIPAllocID = &aid
				needsUpdate = true
			}
		}
		if needsUpdate {
			if _, updErr := s.inv.UpdateService(ctx, targetSvcID, upd); updErr != nil {
				return MergeInboxResult{}, mapInventoryPromoteErr(updErr)
			}
		}
		_ = s.inv.RecordServiceTelemetry(ctx, existingSvc.ID, true, &seenAt)
		_ = s.inv.RecordNodeTelemetry(ctx, existingSvc.NodeID, true, &seenAt)
		if resolvedIPAllocID != nil {
			_ = s.inv.RecordIPAllocationTelemetry(ctx, *resolvedIPAllocID, true, &seenAt)
		}

	default:
		return MergeInboxResult{}, fmt.Errorf("%w: target_type must be \"node\" or \"service\"", ErrValidation)
	}

	now := s.nowFunc()
	rec.Status = InboxStatusMerged
	rec.ResolvedNodeID = resolvedNodeID
	rec.ResolvedIPAllocationID = resolvedIPAllocID
	rec.ResolvedServiceID = resolvedServiceID
	rec.ResolutionNote = strings.TrimSpace(in.ResolutionNote)
	rec.ResolvedAt = &now
	rec.UpdatedAt = now

	updated, err := s.repo.UpdateInboxItemResolution(ctx, rec)
	if err != nil {
		rollbackCreated()
		return MergeInboxResult{}, err
	}
	return MergeInboxResult{
		Item:           toInboxItem(updated, s.loadInboxEnrichment(ctx)),
		NodeID:         resolvedNodeID,
		IPAllocationID: resolvedIPAllocID,
		ServiceID:      resolvedServiceID,
	}, nil
}

func (s *Service) createServiceFromInbox(
	ctx context.Context,
	rec db.DiscoveryInboxItemRecord,
	nodeID string,
	ipAllocID *string,
	name string,
	port *int,
	protocol string,
	svcURL string,
	appType string,
	notes string,
) (inventory.HostedService, error) {
	svcName := strings.TrimSpace(name)
	if svcName == "" {
		svcName = firstNonEmpty(rec.AppName, rec.AppType, rec.Hostname)
		if svcName == "" && rec.Port != nil {
			svcName = fmt.Sprintf("service-%d", *rec.Port)
		}
	}
	if port == nil {
		port = rec.Port
	}
	proto := strings.TrimSpace(protocol)
	if proto == "" {
		proto = firstNonEmpty(rec.Protocol, string(inventory.ServiceProtocolTCP))
	}
	trimmedURL := strings.TrimSpace(svcURL)
	if trimmedURL == "" {
		trimmedURL = rec.URL
	}
	trimmedApp := strings.TrimSpace(appType)
	if trimmedApp == "" {
		trimmedApp = rec.AppType
	}
	createdSvc, err := s.inv.CreateService(ctx, inventory.CreateServiceInput{
		Name:           svcName,
		NodeID:         nodeID,
		IPAllocationID: ipAllocID,
		Port:           port,
		Protocol:       proto,
		URL:            trimmedURL,
		AppType:        trimmedApp,
		Status:         string(inventory.ServiceStatusActive),
		Notes:          notes,
	})
	if err != nil {
		return inventory.HostedService{}, mapInventoryPromoteErr(err)
	}
	seenAt := rec.LastSeenAt
	_ = s.inv.RecordServiceTelemetry(ctx, createdSvc.ID, true, &seenAt)
	return createdSvc, nil
}

// IgnoreInboxItem suppresses a finding so future scans do not re-create pending inbox noise.
func (s *Service) IgnoreInboxItem(ctx context.Context, id, note string) (InboxItem, error) {
	rec, err := s.repo.GetInboxItemByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return InboxItem{}, ErrNotFound
		}
		return InboxItem{}, err
	}
	if rec.Status == InboxStatusPromoted || rec.Status == InboxStatusMerged {
		return InboxItem{}, fmt.Errorf("%w: cannot ignore an item already %s", ErrConflict, rec.Status)
	}

	now := s.nowFunc()
	rec.Status = InboxStatusIgnored
	rec.ResolutionNote = strings.TrimSpace(note)
	rec.ResolvedAt = &now
	rec.UpdatedAt = now
	updated, err := s.repo.UpdateInboxItemResolution(ctx, rec)
	if err != nil {
		return InboxItem{}, err
	}
	return toInboxItem(updated, s.loadInboxEnrichment(ctx)), nil
}

// UnignoreInboxItem restores an ignored finding back to pending status for operator triage.
func (s *Service) UnignoreInboxItem(ctx context.Context, id string) (InboxItem, error) {
	rec, err := s.repo.GetInboxItemByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return InboxItem{}, ErrNotFound
		}
		return InboxItem{}, err
	}
	if rec.Status != InboxStatusIgnored {
		return InboxItem{}, fmt.Errorf("%w: only ignored items can be restored to pending", ErrConflict)
	}

	now := s.nowFunc()
	rec.Status = InboxStatusPending
	rec.ResolutionNote = ""
	rec.ResolvedAt = nil
	rec.UpdatedAt = now
	updated, err := s.repo.UpdateInboxItemResolution(ctx, rec)
	if err != nil {
		return InboxItem{}, err
	}
	return toInboxItem(updated, s.loadInboxEnrichment(ctx)), nil
}

func (s *Service) findIPAllocationByAddress(ctx context.Context, address string) (db.IPAllocationRecord, bool) {
	if s.inv == nil {
		return db.IPAllocationRecord{}, false
	}
	snap, err := s.inv.SnapshotForReconciliation(ctx)
	if err != nil {
		return db.IPAllocationRecord{}, false
	}
	for _, a := range snap.IPAllocations {
		if a.Address == address {
			return a, true
		}
	}
	return db.IPAllocationRecord{}, false
}

type inboxEnrichment struct {
	subnets  map[string]ScanSubnetSummary
	nodes    map[string]string
	services map[string]string
}

func (s *Service) loadInboxEnrichment(ctx context.Context) inboxEnrichment {
	out := inboxEnrichment{
		subnets:  make(map[string]ScanSubnetSummary),
		nodes:    make(map[string]string),
		services: make(map[string]string),
	}
	if s.inv == nil {
		return out
	}
	snap, err := s.inv.SnapshotForReconciliation(ctx)
	if err != nil {
		return out
	}
	for _, sub := range snap.Subnets {
		out.subnets[sub.ID] = ScanSubnetSummary{ID: sub.ID, Name: sub.Name, CIDR: sub.CIDR}
	}
	for _, node := range snap.Nodes {
		out.nodes[node.ID] = node.Name
	}
	for _, svc := range snap.Services {
		out.services[svc.ID] = svc.Name
	}
	return out
}

func toInboxItem(rec db.DiscoveryInboxItemRecord, enrich inboxEnrichment) InboxItem {
	var openPorts []DiscoveredPort
	if err := json.Unmarshal([]byte(rec.OpenPortsJSON), &openPorts); err != nil || openPorts == nil {
		openPorts = []DiscoveredPort{}
	}
	item := InboxItem{
		ID:                     rec.ID,
		DedupeKey:              rec.DedupeKey,
		ItemType:               rec.ItemType,
		Status:                 rec.Status,
		ProviderType:           rec.ProviderType,
		ProfileID:              rec.ProfileID,
		LastScanRunID:          rec.LastScanRunID,
		SubnetID:               rec.SubnetID,
		IPAddress:              rec.IPAddress,
		MACAddress:             rec.MACAddress,
		Hostname:               rec.Hostname,
		Hostnames:              decodeStringSlice(rec.HostnamesJSON),
		Port:                   rec.Port,
		Protocol:               rec.Protocol,
		URL:                    rec.URL,
		AppType:                rec.AppType,
		AppName:                rec.AppName,
		TLSSANs:                decodeStringSlice(rec.TLSSANsJSON),
		OpenPorts:              openPorts,
		FingerprintSummary:     rec.FingerprintSummary,
		MatchedNodeID:          rec.MatchedNodeID,
		MatchedIPAllocationID:  rec.MatchedIPAllocationID,
		ResolvedNodeID:         rec.ResolvedNodeID,
		ResolvedIPAllocationID: rec.ResolvedIPAllocationID,
		ResolvedServiceID:      rec.ResolvedServiceID,
		ResolutionNote:         rec.ResolutionNote,
		SeenCount:              rec.SeenCount,
		FirstSeenAt:            rec.FirstSeenAt,
		LastSeenAt:             rec.LastSeenAt,
		ResolvedAt:             rec.ResolvedAt,
		CreatedAt:              rec.CreatedAt,
		UpdatedAt:              rec.UpdatedAt,
	}
	if rec.SubnetID != nil {
		if sub, ok := enrich.subnets[*rec.SubnetID]; ok {
			item.SubnetName = sub.Name
			item.SubnetCIDR = sub.CIDR
		}
	}
	if rec.MatchedNodeID != nil {
		item.MatchedNodeName = enrich.nodes[*rec.MatchedNodeID]
	}
	if rec.ResolvedNodeID != nil {
		item.ResolvedNodeName = enrich.nodes[*rec.ResolvedNodeID]
	}
	if rec.ResolvedServiceID != nil {
		item.ResolvedServiceName = enrich.services[*rec.ResolvedServiceID]
	}
	return item
}

func computeInboxCounts(rows []db.DiscoveryInboxItemRecord) InboxCounts {
	var counts InboxCounts
	counts.Total = len(rows)
	for _, r := range rows {
		switch r.Status {
		case InboxStatusPending:
			counts.Pending++
		case InboxStatusIgnored:
			counts.Ignored++
		case InboxStatusPromoted:
			counts.Promoted++
		case InboxStatusMerged:
			counts.Merged++
		}
	}
	return counts
}

func matchesInboxSearch(item InboxItem, q string) bool {
	if strings.Contains(strings.ToLower(item.IPAddress), q) ||
		strings.Contains(strings.ToLower(item.MACAddress), q) ||
		strings.Contains(strings.ToLower(item.Hostname), q) ||
		strings.Contains(strings.ToLower(item.AppName), q) ||
		strings.Contains(strings.ToLower(item.AppType), q) ||
		strings.Contains(strings.ToLower(item.MatchedNodeName), q) ||
		strings.Contains(strings.ToLower(item.FingerprintSummary), q) {
		return true
	}
	if item.Port != nil && strings.Contains(strconv.Itoa(*item.Port), q) {
		return true
	}
	for _, h := range item.Hostnames {
		if strings.Contains(strings.ToLower(h), q) {
			return true
		}
	}
	return false
}

func mapInventoryPromoteErr(err error) error {
	switch {
	case errors.Is(err, inventory.ErrNotFound):
		return fmt.Errorf("%w: %w", ErrNotFound, err)
	case errors.Is(err, inventory.ErrConflict):
		return fmt.Errorf("%w: %w", ErrConflict, err)
	case errors.Is(err, inventory.ErrValidation):
		return fmt.Errorf("%w: %w", ErrValidation, err)
	default:
		return err
	}
}

func findMatchingServices(
	alloc db.IPAllocationRecord,
	port int,
	servicesByAlloc map[string][]db.ServiceRecord,
	servicesByNode map[string][]db.ServiceRecord,
) []db.ServiceRecord {
	seen := make(map[string]struct{})
	var matched []db.ServiceRecord
	for _, svc := range servicesByAlloc[alloc.ID] {
		if strings.EqualFold(svc.Protocol, string(inventory.ServiceProtocolUDP)) {
			continue
		}
		if svc.Port != nil && *svc.Port == port {
			seen[svc.ID] = struct{}{}
			matched = append(matched, svc)
		}
	}
	if alloc.NodeID != nil && *alloc.NodeID != "" {
		for _, svc := range servicesByNode[*alloc.NodeID] {
			if _, dup := seen[svc.ID]; dup {
				continue
			}
			if strings.EqualFold(svc.Protocol, string(inventory.ServiceProtocolUDP)) {
				continue
			}
			// Match node-level services with no specific IP allocation bound, or bound to this IP.
			if svc.IPAllocationID != nil && *svc.IPAllocationID != alloc.ID {
				continue
			}
			if svc.Port != nil && *svc.Port == port {
				matched = append(matched, svc)
			}
		}
	}
	return matched
}

func serviceHostScanState(
	svc db.ServiceRecord,
	inScopeAlloc map[string]bool,
	liveAlloc map[string]time.Time,
	allocsByNode map[string][]db.IPAllocationRecord,
	liveNode map[string]time.Time,
) (inScope bool, hostOnline bool) {
	if svc.IPAllocationID != nil && *svc.IPAllocationID != "" {
		if !inScopeAlloc[*svc.IPAllocationID] {
			return false, false
		}
		_, online := liveAlloc[*svc.IPAllocationID]
		return true, online
	}
	nodeAllocs := allocsByNode[svc.NodeID]
	if len(nodeAllocs) == 0 {
		return false, false
	}
	allInScope := true
	for _, a := range nodeAllocs {
		if !inScopeAlloc[a.ID] {
			allInScope = false
			break
		}
	}
	if !allInScope {
		return false, false
	}
	_, online := liveNode[svc.NodeID]
	return true, online
}

func parsePrefixList(cidrs []string) []netip.Prefix {
	out := make([]netip.Prefix, 0, len(cidrs))
	for _, raw := range cidrs {
		if p, err := netip.ParsePrefix(strings.TrimSpace(raw)); err == nil && p.IsValid() {
			out = append(out, p.Masked())
		}
	}
	return out
}

func ipInAnyPrefix(ipStr string, prefixes []netip.Prefix) bool {
	addr, err := netip.ParseAddr(strings.TrimSpace(ipStr))
	if err != nil || !addr.IsValid() {
		return false
	}
	for _, p := range prefixes {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

func pickPrimaryPort(ports []DiscoveredPort) *DiscoveredPort {
	if len(ports) == 0 {
		return nil
	}
	bestIdx := 0
	bestScore := -1
	for i, dp := range ports {
		score := 0
		if dp.AppFingerprint != nil {
			score += 10
			if dp.AppFingerprint.AppType != "openssh" && dp.AppFingerprint.AppType != "nginx" {
				score += 5
			}
		}
		if dp.URL != "" {
			score += 3
		}
		if score > bestScore {
			bestScore = score
			bestIdx = i
		}
	}
	p := ports[bestIdx]
	return &p
}

func normalizePortProto(dp DiscoveredPort) string {
	if dp.Protocol != "" {
		return strings.ToLower(dp.Protocol)
	}
	return "tcp"
}

func serviceProtocolForPort(dp DiscoveredPort) string {
	switch strings.ToLower(dp.Scheme) {
	case "https":
		return string(inventory.ServiceProtocolHTTPS)
	case "http":
		return string(inventory.ServiceProtocolHTTP)
	default:
		return string(inventory.ServiceProtocolTCP)
	}
}

func portAppType(dp DiscoveredPort) string {
	if dp.AppFingerprint != nil {
		return dp.AppFingerprint.AppType
	}
	return ""
}

func portAppName(dp DiscoveredPort) string {
	if dp.AppFingerprint != nil {
		return dp.AppFingerprint.AppName
	}
	return dp.ServiceName
}

func portOrHostSANs(dp DiscoveredPort, hostSANs []string) []string {
	if dp.TLS != nil && len(dp.TLS.SANs) > 0 {
		return dp.TLS.SANs
	}
	return hostSANs
}

func tallyInboxAction(s *ReconcileSummary, action string) {
	switch action {
	case "created":
		s.InboxCreated++
	case "updated":
		s.InboxUpdated++
	case "suppressed":
		s.InboxSuppressed++
	}
}

func intPtr(v int) *int {
	return &v
}

func nonNilStrings(list []string) []string {
	if list == nil {
		return []string{}
	}
	return list
}

func nonNilPorts(list []DiscoveredPort) []DiscoveredPort {
	if list == nil {
		return []DiscoveredPort{}
	}
	return list
}
