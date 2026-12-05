package inventory

import (
	"context"
	"sort"
	"strconv"
	"strings"

	"homa/internal/db"
)

const (
	defaultSearchLimit = 5
	maxSearchLimit     = 25
)

// SearchNodeHit is a lightweight Node result returned by global search.
type SearchNodeHit struct {
	ID         string     `json:"id" doc:"Unique node identifier"`
	Name       string     `json:"name" doc:"Node hostname or display name"`
	NodeType   NodeType   `json:"node_type" doc:"Node infrastructure category"`
	Status     NodeStatus `json:"status" doc:"Operational status"`
	ParentName string     `json:"parent_name,omitempty" doc:"Parent node name, if any"`
}

// SearchSubnetHit is a lightweight Subnet result returned by global search.
type SearchSubnetHit struct {
	ID          string `json:"id" doc:"Unique subnet identifier"`
	Name        string `json:"name" doc:"Subnet name"`
	CIDR        string `json:"cidr" doc:"Canonical CIDR prefix"`
	VLANID      *int   `json:"vlan_id,omitempty" doc:"Optional VLAN ID"`
	IPVersion   int    `json:"ip_version" doc:"IP address family (4 or 6)"`
	Description string `json:"description,omitempty" doc:"Short subnet description"`
}

// SearchIPAllocationHit is a lightweight IP Allocation result returned by global search.
type SearchIPAllocationHit struct {
	ID             string           `json:"id" doc:"Unique IP allocation identifier"`
	SubnetID       string           `json:"subnet_id" doc:"Parent subnet identifier"`
	SubnetName     string           `json:"subnet_name" doc:"Parent subnet name"`
	Address        string           `json:"address" doc:"Allocated IPv4 or IPv6 address"`
	MACAddress     string           `json:"mac_address,omitempty" doc:"Normalized MAC address, if set"`
	AllocationType AllocationType   `json:"allocation_type" doc:"Allocation kind"`
	Status         AllocationStatus `json:"status" doc:"Operational status"`
	NodeID         *string          `json:"node_id,omitempty" doc:"Linked node ID, if any"`
	NodeName       string           `json:"node_name,omitempty" doc:"Linked node name, if any"`
}

// SearchServiceHit is a lightweight Service result returned by global search.
type SearchServiceHit struct {
	ID        string          `json:"id" doc:"Unique service identifier"`
	Name      string          `json:"name" doc:"Service name"`
	NodeID    string          `json:"node_id" doc:"Hosting node ID"`
	NodeName  string          `json:"node_name" doc:"Hosting node name"`
	IPAddress string          `json:"ip_address,omitempty" doc:"Linked IP address, if any"`
	Port      *int            `json:"port,omitempty" doc:"Listening port, if configured"`
	Protocol  ServiceProtocol `json:"protocol" doc:"Transport/application protocol"`
	URL       string          `json:"url,omitempty" doc:"Configured URL or path"`
	AppType   string          `json:"app_type,omitempty" doc:"Application type/signature"`
	Status    ServiceStatus   `json:"status" doc:"Operational status"`
}

// SearchDNSZoneHit is a lightweight DNS Zone result returned by global search.
type SearchDNSZoneHit struct {
	ID                  string  `json:"id" doc:"Unique DNS zone identifier"`
	Name                string  `json:"name" doc:"DNS zone name"`
	DefaultTTL          int     `json:"default_ttl" doc:"Default TTL in seconds"`
	TargetID            *string `json:"target_id,omitempty" doc:"Assigned target identifier, if any"`
	RecordCount         int     `json:"record_count" doc:"Number of DNS records in this zone"`
	ImpactedRecordCount int     `json:"impacted_record_count" doc:"Number of impacted records in this zone"`
}

// SearchDNSRecordHit is a lightweight DNS Record result returned by global search.
type SearchDNSRecordHit struct {
	ID            string        `json:"id" doc:"Unique DNS record identifier"`
	ZoneID        string        `json:"zone_id" doc:"Parent DNS zone ID"`
	ZoneName      string        `json:"zone_name" doc:"Parent DNS zone name"`
	RecordType    DNSRecordType `json:"record_type" doc:"DNS record type"`
	Name          string        `json:"name" doc:"Relative record name"`
	FQDN          string        `json:"fqdn" doc:"Fully qualified domain name"`
	ResolvedValue string        `json:"resolved_value" doc:"Current resolved record value"`
	IPChanged     bool          `json:"ip_changed" doc:"Whether the linked IP changed"`
	Managed       bool          `json:"managed" doc:"Managed ownership flag"`
}

// SearchReverseProxyRouteHit is a lightweight Reverse Proxy Route result returned by global search.
type SearchReverseProxyRouteHit struct {
	ID               string       `json:"id" doc:"Unique reverse proxy route identifier"`
	Hostname         string       `json:"hostname" doc:"Routed hostname or domain"`
	ResolvedUpstream string       `json:"resolved_upstream" doc:"Effective upstream URL"`
	ServiceID        *string      `json:"service_id,omitempty" doc:"Linked upstream Service ID, if any"`
	ServiceName      string       `json:"service_name,omitempty" doc:"Linked upstream Service name, if any"`
	TargetID         *string      `json:"target_id,omitempty" doc:"Assigned target identifier, if any"`
	TLSMode          ProxyTLSMode `json:"tls_mode" doc:"TLS termination mode"`
	Enabled          bool         `json:"enabled" doc:"Whether the route is enabled"`
}

// SearchTagHit is a lightweight Tag result returned by global search.
type SearchTagHit struct {
	ID              string `json:"id" doc:"Unique tag identifier"`
	Name            string `json:"name" doc:"Tag label"`
	Slug            string `json:"slug" doc:"Normalized unique tag slug"`
	Color           string `json:"color" doc:"Hex color (#RRGGBB)"`
	NodeCount       int    `json:"node_count" doc:"Number of nodes assigned this tag"`
	SubnetCount     int    `json:"subnet_count" doc:"Number of subnets assigned this tag"`
	ServiceCount    int    `json:"service_count" doc:"Number of services assigned this tag"`
	DNSZoneCount    int    `json:"dns_zone_count,omitempty" doc:"Number of DNS zones assigned this tag"`
	ProxyRouteCount int    `json:"proxy_route_count,omitempty" doc:"Number of reverse proxy routes assigned this tag"`
}

// SearchWikiPageHit is a lightweight Wiki Page result returned by global search.
type SearchWikiPageHit struct {
	ID    string `json:"id" doc:"Unique Wiki Page identifier"`
	Title string `json:"title" doc:"Wiki Page title"`
	Path  string `json:"path" doc:"Full slash-delimited Wiki Page Path"`
}

// SearchCheckHit is a lightweight Check result returned by global search.
type SearchCheckHit struct {
	ID     string `json:"id" doc:"Unique Check identifier"`
	Name   string `json:"name" doc:"Check name"`
	Type   string `json:"type" doc:"Check probe type (http or tcp)"`
	Target string `json:"target" doc:"Probe target"`
	Health string `json:"health" doc:"Derived Health state (unknown, healthy, unhealthy)"`
}

// GlobalSearchResult groups ranked search matches across all core inventory entities and Wiki Pages.
type GlobalSearchResult struct {
	Query         string                       `json:"query" doc:"Normalized search query string"`
	Total         int                          `json:"total" doc:"Total number of returned hits across all groups"`
	Nodes         []SearchNodeHit              `json:"nodes" doc:"Matching inventory nodes"`
	Subnets       []SearchSubnetHit            `json:"subnets" doc:"Matching networks/subnets"`
	IPAllocations []SearchIPAllocationHit      `json:"ip_allocations" doc:"Matching IP allocations (by IP, MAC, node, or notes)"`
	Services      []SearchServiceHit           `json:"services" doc:"Matching services (by name, port, URL, app type, or host)"`
	DNSZones      []SearchDNSZoneHit           `json:"dns_zones,omitempty" doc:"Matching DNS zones (by zone name, target, notes, or tags)"`
	DNSRecords    []SearchDNSRecordHit         `json:"dns_records,omitempty" doc:"Matching DNS records (by FQDN, record name, type, resolved value, service, or notes)"`
	ProxyRoutes   []SearchReverseProxyRouteHit `json:"proxy_routes,omitempty" doc:"Matching reverse proxy routes (by hostname, upstream, service, target, or tags)"`
	Checks        []SearchCheckHit             `json:"checks,omitempty" doc:"Matching monitoring Checks (by name, target, type, or notes)"`
	Tags          []SearchTagHit               `json:"tags" doc:"Matching shared tags"`
	Pages         []SearchWikiPageHit          `json:"pages,omitempty" doc:"Matching Wiki Pages (by title and body)"`
}

// GlobalSearch searches across Nodes, Subnets, IP Allocations, Services, and Tags,
// ranking exact and prefix primary-field matches ahead of substring and secondary matches.
func (s *Service) GlobalSearch(ctx context.Context, rawQuery string, limit int) (GlobalSearchResult, error) {
	query := strings.TrimSpace(rawQuery)
	if limit <= 0 {
		limit = defaultSearchLimit
	}
	if limit > maxSearchLimit {
		limit = maxSearchLimit
	}

	empty := GlobalSearchResult{
		Query:         query,
		Total:         0,
		Nodes:         []SearchNodeHit{},
		Subnets:       []SearchSubnetHit{},
		IPAllocations: []SearchIPAllocationHit{},
		Services:      []SearchServiceHit{},
		DNSZones:      []SearchDNSZoneHit{},
		DNSRecords:    []SearchDNSRecordHit{},
		ProxyRoutes:   []SearchReverseProxyRouteHit{},
		Checks:        []SearchCheckHit{},
		Tags:          []SearchTagHit{},
		Pages:         []SearchWikiPageHit{},
	}
	if query == "" {
		return empty, nil
	}

	q := strings.ToLower(query)
	qMACCompact := compactMAC(q)
	qPort := strings.TrimPrefix(q, ":")

	allNodes, err := s.repo.ListAllNodes(ctx)
	if err != nil {
		return GlobalSearchResult{}, err
	}
	allSubnets, err := s.repo.ListAllSubnets(ctx)
	if err != nil {
		return GlobalSearchResult{}, err
	}
	allAllocs, err := s.repo.ListAllIPAllocations(ctx)
	if err != nil {
		return GlobalSearchResult{}, err
	}
	allServices, err := s.repo.ListAllServices(ctx)
	if err != nil {
		return GlobalSearchResult{}, err
	}
	allDNSZones, err := s.repo.ListAllDNSZones(ctx)
	if err != nil {
		return GlobalSearchResult{}, err
	}
	allDNSRecords, err := s.repo.ListAllDNSRecords(ctx)
	if err != nil {
		return GlobalSearchResult{}, err
	}
	allProxyRoutes, err := s.repo.ListAllReverseProxyRoutes(ctx)
	if err != nil {
		return GlobalSearchResult{}, err
	}
	allTags, err := s.repo.ListTags(ctx)
	if err != nil {
		return GlobalSearchResult{}, err
	}

	nodeTagsByID, err := s.repo.ListEntityTagsByType(ctx, entityTypeNode)
	if err != nil {
		return GlobalSearchResult{}, err
	}
	subnetTagsByID, err := s.repo.ListEntityTagsByType(ctx, entityTypeSubnet)
	if err != nil {
		return GlobalSearchResult{}, err
	}
	serviceTagsByID, err := s.repo.ListEntityTagsByType(ctx, entityTypeService)
	if err != nil {
		return GlobalSearchResult{}, err
	}
	dnsZoneTagsByID, err := s.repo.ListEntityTagsByType(ctx, entityTypeDNSZone)
	if err != nil {
		return GlobalSearchResult{}, err
	}
	proxyRouteTagsByID, err := s.repo.ListEntityTagsByType(ctx, entityTypeProxyRoute)
	if err != nil {
		return GlobalSearchResult{}, err
	}

	nodeNameByID := make(map[string]string, len(allNodes))
	for _, n := range allNodes {
		nodeNameByID[n.ID] = n.Name
	}
	subnetByID := make(map[string]db.SubnetRecord, len(allSubnets))
	for _, sub := range allSubnets {
		subnetByID[sub.ID] = sub
	}
	allocByID := make(map[string]db.IPAllocationRecord, len(allAllocs))
	for _, a := range allAllocs {
		allocByID[a.ID] = a
	}
	serviceByID := make(map[string]db.ServiceRecord, len(allServices))
	for _, svc := range allServices {
		serviceByID[svc.ID] = svc
	}
	zoneByID := make(map[string]db.DNSZoneRecord, len(allDNSZones))
	for _, z := range allDNSZones {
		zoneByID[z.ID] = z
	}

	dnsCtx := dnsResolutionContext{
		allocByID:   allocByID,
		subnetByID:  subnetByID,
		serviceByID: serviceByID,
	}
	proxyCtx := proxyResolutionContext{
		serviceByID:  serviceByID,
		nodeNameByID: nodeNameByID,
		allocByID:    allocByID,
	}

	nodes := rankNodeHits(allNodes, nodeNameByID, nodeTagsByID, q, limit)
	subnets := rankSubnetHits(allSubnets, subnetTagsByID, q, limit)
	allocs := rankIPAllocationHits(allAllocs, subnetByID, nodeNameByID, q, qMACCompact, limit)
	services := rankServiceHits(allServices, nodeNameByID, allocByID, serviceTagsByID, q, qPort, limit)
	dnsZones, dnsRecords := rankDNSHits(allDNSZones, allDNSRecords, zoneByID, dnsCtx, dnsZoneTagsByID, q, limit)
	proxyRoutes := rankProxyRouteHits(allProxyRoutes, proxyCtx, proxyRouteTagsByID, q, limit)
	tags := rankTagHits(allTags, nodeTagsByID, subnetTagsByID, serviceTagsByID, dnsZoneTagsByID, proxyRouteTagsByID, q, limit)

	total := len(nodes) + len(subnets) + len(allocs) + len(services) + len(dnsZones) + len(dnsRecords) + len(proxyRoutes) + len(tags)
	return GlobalSearchResult{
		Query:         query,
		Total:         total,
		Nodes:         nodes,
		Subnets:       subnets,
		IPAllocations: allocs,
		Services:      services,
		DNSZones:      dnsZones,
		DNSRecords:    dnsRecords,
		ProxyRoutes:   proxyRoutes,
		Tags:          tags,
		Pages:         []SearchWikiPageHit{},
	}, nil
}

type scoredItem[T any] struct {
	item    T
	score   int
	sortKey string
	id      string
}

func sortAndCap[T any](scored []scoredItem[T], limit int) []T {
	sort.Slice(scored, func(i, j int) bool {
		if scored[i].score != scored[j].score {
			return scored[i].score < scored[j].score
		}
		if scored[i].sortKey != scored[j].sortKey {
			return scored[i].sortKey < scored[j].sortKey
		}
		return scored[i].id < scored[j].id
	})
	if len(scored) > limit {
		scored = scored[:limit]
	}
	out := make([]T, 0, len(scored))
	for _, s := range scored {
		out = append(out, s.item)
	}
	return out
}

const (
	scoreExact     = 0
	scorePrefix    = 1
	scoreSubstring = 2
	scoreSecondary = 3
	scoreNoMatch   = 999
)

func primaryMatchScore(val, q string) int {
	if val == "" {
		return scoreNoMatch
	}
	lower := strings.ToLower(val)
	if lower == q {
		return scoreExact
	}
	if strings.HasPrefix(lower, q) {
		return scorePrefix
	}
	if strings.Contains(lower, q) {
		return scoreSubstring
	}
	return scoreNoMatch
}

func secondaryMatchScore(val, q string) int {
	if val == "" {
		return scoreNoMatch
	}
	if strings.Contains(strings.ToLower(val), q) {
		return scoreSecondary
	}
	return scoreNoMatch
}

func tagsMatchScore(tags []db.TagRecord, q string) int {
	for _, t := range tags {
		if strings.Contains(strings.ToLower(t.Name), q) || strings.Contains(strings.ToLower(t.Slug), q) {
			return scoreSecondary
		}
	}
	return scoreNoMatch
}

func minScore(scores ...int) int {
	best := scoreNoMatch
	for _, s := range scores {
		if s < best {
			best = s
		}
	}
	return best
}

func compactMAC(raw string) string {
	return strings.NewReplacer(":", "", "-", "", ".", "").Replace(strings.ToLower(raw))
}

func rankNodeHits(
	allNodes []db.NodeRecord,
	nodeNameByID map[string]string,
	tagsByNode map[string][]db.TagRecord,
	q string,
	limit int,
) []SearchNodeHit {
	scored := make([]scoredItem[SearchNodeHit], 0)
	for _, n := range allNodes {
		parentName := ""
		if n.ParentNodeID != nil {
			parentName = nodeNameByID[*n.ParentNodeID]
		}
		score := minScore(
			primaryMatchScore(n.Name, q),
			secondaryMatchScore(n.NodeType, q),
			secondaryMatchScore(n.Notes, q),
			secondaryMatchScore(parentName, q),
			tagsMatchScore(tagsByNode[n.ID], q),
		)
		if score == scoreNoMatch {
			continue
		}
		scored = append(scored, scoredItem[SearchNodeHit]{
			item: SearchNodeHit{
				ID:         n.ID,
				Name:       n.Name,
				NodeType:   NodeType(n.NodeType),
				Status:     NodeStatus(n.Status),
				ParentName: parentName,
			},
			score:   score,
			sortKey: strings.ToLower(n.Name),
			id:      n.ID,
		})
	}
	return sortAndCap(scored, limit)
}

func rankSubnetHits(
	allSubnets []db.SubnetRecord,
	tagsBySubnet map[string][]db.TagRecord,
	q string,
	limit int,
) []SearchSubnetHit {
	scored := make([]scoredItem[SearchSubnetHit], 0)
	for _, sub := range allSubnets {
		vlanStr := ""
		vlanLabel := ""
		if sub.VLANID != nil {
			vlanStr = strconv.Itoa(*sub.VLANID)
			vlanLabel = "vlan " + vlanStr
		}
		score := minScore(
			primaryMatchScore(sub.Name, q),
			primaryMatchScore(sub.CIDR, q),
			primaryMatchScore(sub.Gateway, q),
			primaryMatchScore(vlanLabel, q),
			secondaryMatchScore(vlanStr, q),
			secondaryMatchScore(sub.Description, q),
			secondaryMatchScore(sub.Notes, q),
			tagsMatchScore(tagsBySubnet[sub.ID], q),
		)
		if score == scoreNoMatch {
			continue
		}
		scored = append(scored, scoredItem[SearchSubnetHit]{
			item: SearchSubnetHit{
				ID:          sub.ID,
				Name:        sub.Name,
				CIDR:        sub.CIDR,
				VLANID:      sub.VLANID,
				IPVersion:   sub.IPVersion,
				Description: sub.Description,
			},
			score:   score,
			sortKey: strings.ToLower(sub.Name),
			id:      sub.ID,
		})
	}
	return sortAndCap(scored, limit)
}

func rankIPAllocationHits(
	allAllocs []db.IPAllocationRecord,
	subnetByID map[string]db.SubnetRecord,
	nodeNameByID map[string]string,
	q, qMACCompact string,
	limit int,
) []SearchIPAllocationHit {
	scored := make([]scoredItem[SearchIPAllocationHit], 0)
	for _, alloc := range allAllocs {
		sub := subnetByID[alloc.SubnetID]
		nodeName := ""
		if alloc.NodeID != nil {
			nodeName = nodeNameByID[*alloc.NodeID]
		}

		macScore := primaryMatchScore(alloc.MACAddress, q)
		if qMACCompact != "" && alloc.MACAddress != "" {
			allocCompact := compactMAC(alloc.MACAddress)
			macScore = minScore(macScore, primaryMatchScore(allocCompact, qMACCompact))
		}

		score := minScore(
			primaryMatchScore(alloc.Address, q),
			macScore,
			secondaryMatchScore(nodeName, q),
			secondaryMatchScore(sub.Name, q),
			secondaryMatchScore(alloc.Notes, q),
		)
		if score == scoreNoMatch {
			continue
		}
		scored = append(scored, scoredItem[SearchIPAllocationHit]{
			item: SearchIPAllocationHit{
				ID:             alloc.ID,
				SubnetID:       alloc.SubnetID,
				SubnetName:     sub.Name,
				Address:        alloc.Address,
				MACAddress:     alloc.MACAddress,
				AllocationType: AllocationType(alloc.AllocationType),
				Status:         AllocationStatus(alloc.Status),
				NodeID:         alloc.NodeID,
				NodeName:       nodeName,
			},
			score:   score,
			sortKey: alloc.AddressSort,
			id:      alloc.ID,
		})
	}
	return sortAndCap(scored, limit)
}

func rankServiceHits(
	allServices []db.ServiceRecord,
	nodeNameByID map[string]string,
	allocByID map[string]db.IPAllocationRecord,
	tagsByService map[string][]db.TagRecord,
	q, qPort string,
	limit int,
) []SearchServiceHit {
	scored := make([]scoredItem[SearchServiceHit], 0)
	for _, svc := range allServices {
		nodeName := nodeNameByID[svc.NodeID]
		ipAddress := ""
		if svc.IPAllocationID != nil {
			if alloc, ok := allocByID[*svc.IPAllocationID]; ok {
				ipAddress = alloc.Address
			}
		}

		portStr := ""
		portScore := scoreNoMatch
		if svc.Port != nil {
			portStr = strconv.Itoa(*svc.Port)
			if qPort != "" {
				portScore = primaryMatchScore(portStr, qPort)
			}
		}

		score := minScore(
			primaryMatchScore(svc.Name, q),
			portScore,
			primaryMatchScore(svc.URL, q),
			primaryMatchScore(svc.AppType, q),
			secondaryMatchScore(svc.Protocol, q),
			secondaryMatchScore(nodeName, q),
			secondaryMatchScore(ipAddress, q),
			secondaryMatchScore(svc.Notes, q),
			tagsMatchScore(tagsByService[svc.ID], q),
		)
		if score == scoreNoMatch {
			continue
		}
		scored = append(scored, scoredItem[SearchServiceHit]{
			item: SearchServiceHit{
				ID:        svc.ID,
				Name:      svc.Name,
				NodeID:    svc.NodeID,
				NodeName:  nodeName,
				IPAddress: ipAddress,
				Port:      svc.Port,
				Protocol:  ServiceProtocol(svc.Protocol),
				URL:       svc.URL,
				AppType:   svc.AppType,
				Status:    ServiceStatus(svc.Status),
			},
			score:   score,
			sortKey: strings.ToLower(svc.Name),
			id:      svc.ID,
		})
	}
	return sortAndCap(scored, limit)
}

func countTagUsage(tagsByEntity map[string][]db.TagRecord) map[string]int {
	counts := make(map[string]int)
	for _, tags := range tagsByEntity {
		for _, t := range tags {
			counts[t.ID]++
		}
	}
	return counts
}

func rankDNSHits(
	allZones []db.DNSZoneRecord,
	allRecords []db.DNSRecordRow,
	zoneByID map[string]db.DNSZoneRecord,
	dnsCtx dnsResolutionContext,
	tagsByZone map[string][]db.TagRecord,
	q string,
	limit int,
) ([]SearchDNSZoneHit, []SearchDNSRecordHit) {
	recordCounts := make(map[string]int, len(allZones))
	impactedCounts := make(map[string]int, len(allZones))
	scoredRecords := make([]scoredItem[SearchDNSRecordHit], 0)

	for _, rec := range allRecords {
		zone := zoneByID[rec.ZoneID]
		resolved := resolveDNSRecord(rec, zone, dnsCtx)
		recordCounts[rec.ZoneID]++
		if resolved.IPChanged {
			impactedCounts[rec.ZoneID]++
		}

		score := minScore(
			primaryMatchScore(resolved.FQDN, q),
			primaryMatchScore(resolved.Name, q),
			primaryMatchScore(resolved.ResolvedValue, q),
			secondaryMatchScore(string(resolved.RecordType), q),
			secondaryMatchScore(resolved.ZoneName, q),
			secondaryMatchScore(resolved.ServiceName, q),
			secondaryMatchScore(resolved.Notes, q),
		)
		if score == scoreNoMatch {
			continue
		}
		scoredRecords = append(scoredRecords, scoredItem[SearchDNSRecordHit]{
			item: SearchDNSRecordHit{
				ID:            resolved.ID,
				ZoneID:        resolved.ZoneID,
				ZoneName:      resolved.ZoneName,
				RecordType:    resolved.RecordType,
				Name:          resolved.Name,
				FQDN:          resolved.FQDN,
				ResolvedValue: resolved.ResolvedValue,
				IPChanged:     resolved.IPChanged,
				Managed:       resolved.Managed,
			},
			score:   score,
			sortKey: strings.ToLower(resolved.FQDN),
			id:      resolved.ID,
		})
	}

	scoredZones := make([]scoredItem[SearchDNSZoneHit], 0)
	for _, z := range allZones {
		targetStr := ""
		if z.TargetID != nil {
			targetStr = *z.TargetID
		}
		score := minScore(
			primaryMatchScore(z.Name, q),
			secondaryMatchScore(targetStr, q),
			secondaryMatchScore(z.Notes, q),
			tagsMatchScore(tagsByZone[z.ID], q),
		)
		if score == scoreNoMatch {
			continue
		}
		scoredZones = append(scoredZones, scoredItem[SearchDNSZoneHit]{
			item: SearchDNSZoneHit{
				ID:                  z.ID,
				Name:                z.Name,
				DefaultTTL:          z.DefaultTTL,
				TargetID:            z.TargetID,
				RecordCount:         recordCounts[z.ID],
				ImpactedRecordCount: impactedCounts[z.ID],
			},
			score:   score,
			sortKey: strings.ToLower(z.Name),
			id:      z.ID,
		})
	}

	return sortAndCap(scoredZones, limit), sortAndCap(scoredRecords, limit)
}

func rankProxyRouteHits(
	allRoutes []db.ReverseProxyRouteRecord,
	proxyCtx proxyResolutionContext,
	tagsByRoute map[string][]db.TagRecord,
	q string,
	limit int,
) []SearchReverseProxyRouteHit {
	scored := make([]scoredItem[SearchReverseProxyRouteHit], 0)
	for _, r := range allRoutes {
		resolved := resolveReverseProxyRoute(r, proxyCtx, nil)
		targetStr := ""
		if resolved.TargetID != nil {
			targetStr = *resolved.TargetID
		}
		score := minScore(
			primaryMatchScore(resolved.Hostname, q),
			primaryMatchScore(resolved.ResolvedUpstream, q),
			secondaryMatchScore(resolved.ServiceName, q),
			secondaryMatchScore(targetStr, q),
			secondaryMatchScore(string(resolved.TLSMode), q),
			secondaryMatchScore(resolved.CustomDirectives, q),
			secondaryMatchScore(resolved.Notes, q),
			tagsMatchScore(tagsByRoute[r.ID], q),
		)
		if score == scoreNoMatch {
			continue
		}
		scored = append(scored, scoredItem[SearchReverseProxyRouteHit]{
			item: SearchReverseProxyRouteHit{
				ID:               resolved.ID,
				Hostname:         resolved.Hostname,
				ResolvedUpstream: resolved.ResolvedUpstream,
				ServiceID:        resolved.ServiceID,
				ServiceName:      resolved.ServiceName,
				TargetID:         resolved.TargetID,
				TLSMode:          resolved.TLSMode,
				Enabled:          resolved.Enabled,
			},
			score:   score,
			sortKey: strings.ToLower(resolved.Hostname),
			id:      resolved.ID,
		})
	}
	return sortAndCap(scored, limit)
}

func rankTagHits(
	allTags []db.TagRecord,
	nodeTagsByID map[string][]db.TagRecord,
	subnetTagsByID map[string][]db.TagRecord,
	serviceTagsByID map[string][]db.TagRecord,
	dnsZoneTagsByID map[string][]db.TagRecord,
	proxyRouteTagsByID map[string][]db.TagRecord,
	q string,
	limit int,
) []SearchTagHit {
	nodeCounts := countTagUsage(nodeTagsByID)
	subnetCounts := countTagUsage(subnetTagsByID)
	serviceCounts := countTagUsage(serviceTagsByID)
	dnsZoneCounts := countTagUsage(dnsZoneTagsByID)
	proxyRouteCounts := countTagUsage(proxyRouteTagsByID)

	scored := make([]scoredItem[SearchTagHit], 0)
	for _, t := range allTags {
		score := minScore(
			primaryMatchScore(t.Name, q),
			primaryMatchScore(t.Slug, q),
		)
		if score == scoreNoMatch {
			continue
		}
		scored = append(scored, scoredItem[SearchTagHit]{
			item: SearchTagHit{
				ID:              t.ID,
				Name:            t.Name,
				Slug:            t.Slug,
				Color:           t.Color,
				NodeCount:       nodeCounts[t.ID],
				SubnetCount:     subnetCounts[t.ID],
				ServiceCount:    serviceCounts[t.ID],
				DNSZoneCount:    dnsZoneCounts[t.ID],
				ProxyRouteCount: proxyRouteCounts[t.ID],
			},
			score:   score,
			sortKey: strings.ToLower(t.Name),
			id:      t.ID,
		})
	}
	return sortAndCap(scored, limit)
}
