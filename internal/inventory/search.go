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

// SearchTagHit is a lightweight Tag result returned by global search.
type SearchTagHit struct {
	ID           string `json:"id" doc:"Unique tag identifier"`
	Name         string `json:"name" doc:"Tag label"`
	Slug         string `json:"slug" doc:"Normalized unique tag slug"`
	Color        string `json:"color" doc:"Hex color (#RRGGBB)"`
	NodeCount    int    `json:"node_count" doc:"Number of nodes assigned this tag"`
	SubnetCount  int    `json:"subnet_count" doc:"Number of subnets assigned this tag"`
	ServiceCount int    `json:"service_count" doc:"Number of services assigned this tag"`
}

// GlobalSearchResult groups ranked search matches across all core inventory entities.
type GlobalSearchResult struct {
	Query         string                  `json:"query" doc:"Normalized search query string"`
	Total         int                     `json:"total" doc:"Total number of returned hits across all groups"`
	Nodes         []SearchNodeHit         `json:"nodes" doc:"Matching inventory nodes"`
	Subnets       []SearchSubnetHit       `json:"subnets" doc:"Matching networks/subnets"`
	IPAllocations []SearchIPAllocationHit `json:"ip_allocations" doc:"Matching IP allocations (by IP, MAC, node, or notes)"`
	Services      []SearchServiceHit      `json:"services" doc:"Matching services (by name, port, URL, app type, or host)"`
	Tags          []SearchTagHit          `json:"tags" doc:"Matching shared tags"`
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
		Tags:          []SearchTagHit{},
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

	nodes := rankNodeHits(allNodes, nodeNameByID, nodeTagsByID, q, limit)
	subnets := rankSubnetHits(allSubnets, subnetTagsByID, q, limit)
	allocs := rankIPAllocationHits(allAllocs, subnetByID, nodeNameByID, q, qMACCompact, limit)
	services := rankServiceHits(allServices, nodeNameByID, allocByID, serviceTagsByID, q, qPort, limit)
	tags := rankTagHits(allTags, nodeTagsByID, subnetTagsByID, serviceTagsByID, q, limit)

	total := len(nodes) + len(subnets) + len(allocs) + len(services) + len(tags)
	return GlobalSearchResult{
		Query:         query,
		Total:         total,
		Nodes:         nodes,
		Subnets:       subnets,
		IPAllocations: allocs,
		Services:      services,
		Tags:          tags,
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

func rankTagHits(
	allTags []db.TagRecord,
	nodeTagsByID map[string][]db.TagRecord,
	subnetTagsByID map[string][]db.TagRecord,
	serviceTagsByID map[string][]db.TagRecord,
	q string,
	limit int,
) []SearchTagHit {
	nodeCounts := countTagUsage(nodeTagsByID)
	subnetCounts := countTagUsage(subnetTagsByID)
	serviceCounts := countTagUsage(serviceTagsByID)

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
				ID:           t.ID,
				Name:         t.Name,
				Slug:         t.Slug,
				Color:        t.Color,
				NodeCount:    nodeCounts[t.ID],
				SubnetCount:  subnetCounts[t.ID],
				ServiceCount: serviceCounts[t.ID],
			},
			score:   score,
			sortKey: strings.ToLower(t.Name),
			id:      t.ID,
		})
	}
	return sortAndCap(scored, limit)
}
