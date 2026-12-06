package inventory

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"github.com/google/uuid"

	"homa/internal/db"
)

// AllocationType categorizes how an IP address is assigned within a subnet.
type AllocationType string

// Supported AllocationType values.
const (
	AllocationTypeStatic   AllocationType = "static"
	AllocationTypeDHCP     AllocationType = "dhcp"
	AllocationTypeReserved AllocationType = "reserved"
	AllocationTypeVIP      AllocationType = "vip"
)

// AllocationStatus represents the operational lifecycle status of an IP allocation.
type AllocationStatus string

// Supported AllocationStatus values.
const (
	AllocationStatusActive     AllocationStatus = "active"
	AllocationStatusReserved   AllocationStatus = "reserved"
	AllocationStatusDeprecated AllocationStatus = "deprecated"
	AllocationStatusOffline    AllocationStatus = "offline"
)

var validAllocationTypes = map[AllocationType]struct{}{
	AllocationTypeStatic:   {},
	AllocationTypeDHCP:     {},
	AllocationTypeReserved: {},
	AllocationTypeVIP:      {},
}

var validAllocationStatuses = map[AllocationStatus]struct{}{
	AllocationStatusActive:     {},
	AllocationStatusReserved:   {},
	AllocationStatusDeprecated: {},
	AllocationStatusOffline:    {},
}

// SubnetUtilization summarizes IP address capacity and pool consumption for a subnet.
type SubnetUtilization struct {
	AllocatedCount     int     `json:"allocated_count" doc:"Number of allocated IP addresses in this subnet"`
	OccupiedCount      string  `json:"occupied_count" doc:"Usable addresses counted as occupied (IP allocations plus unallocated DHCP pool when enabled; decimal string for IPv6 precision)"`
	TotalUsable        string  `json:"total_usable" doc:"Total usable host addresses in this CIDR (decimal string for IPv6 precision)"`
	AvailableCount     string  `json:"available_count" doc:"Remaining unallocated usable addresses (decimal string)"`
	UtilizationPercent float64 `json:"utilization_percent" doc:"Percentage of usable addresses currently occupied (0-100)"`
	DHCPPoolSize       string  `json:"dhcp_pool_size,omitempty" doc:"Total addresses inside the configured DHCP range, if any"`
	DHCPAllocatedCount int     `json:"dhcp_allocated_count" doc:"Number of IP allocations falling inside the configured DHCP range"`
}

// Subnet represents an IPv4 or IPv6 network/VLAN CIDR subnet with live utilization metrics.
type Subnet struct {
	ID            string            `json:"id" doc:"Unique subnet identifier"`
	Name          string            `json:"name" doc:"Human-readable network or subnet name"`
	VLANID        *int              `json:"vlan_id,omitempty" doc:"Optional IEEE 802.1Q VLAN ID (1-4094)"`
	CIDR          string            `json:"cidr" doc:"Canonical IPv4 or IPv6 CIDR prefix"`
	IPVersion     int               `json:"ip_version" doc:"IP address family (4 or 6)"`
	Gateway       string            `json:"gateway,omitempty" doc:"Optional gateway IP address contained in the subnet"`
	DHCPStart     string            `json:"dhcp_start,omitempty" doc:"Optional DHCP pool start IP address"`
	DHCPEnd       string            `json:"dhcp_end,omitempty" doc:"Optional DHCP pool end IP address"`
	CountDHCPPool bool              `json:"count_dhcp_pool" doc:"Whether the subnet's DHCP pool is counted as occupied in utilization metrics"`
	Description   string            `json:"description" doc:"Short operational summary"`
	Tags          []Tag             `json:"tags" doc:"Shared tags assigned to this subnet"`
	Notes         string            `json:"notes" doc:"Markdown documentation notes"`
	Utilization   SubnetUtilization `json:"utilization" doc:"Real-time address utilization metrics"`
	CreatedAt     time.Time         `json:"created_at" doc:"UTC creation timestamp"`
	UpdatedAt     time.Time         `json:"updated_at" doc:"UTC last-updated timestamp"`
}

// SubnetListResult holds a paginated page of Subnets plus total counts.
type SubnetListResult struct {
	Items      []Subnet `json:"items" doc:"Subnets matching the active filters for the requested page"`
	Total      int      `json:"total" doc:"Total number of matching subnets across all pages"`
	Page       int      `json:"page" doc:"Current 1-indexed page number"`
	PageSize   int      `json:"page_size" doc:"Maximum items per page"`
	TotalPages int      `json:"total_pages" doc:"Total number of pages"`
}

// ListSubnetsInput specifies filtering, sorting, and pagination parameters for subnets.
type ListSubnetsInput struct {
	Search    string
	IPVersion int
	VLANID    *int
	TagID     string
	SortBy    string
	SortDir   string
	Page      int
	PageSize  int
}

// CreateSubnetInput specifies fields for creating a new Subnet.
type CreateSubnetInput struct {
	Name          string
	VLANID        *int
	CIDR          string
	Gateway       string
	DHCPStart     string
	DHCPEnd       string
	CountDHCPPool bool
	Description   string
	TagIDs        []string
	Notes         string
}

// UpdateSubnetInput specifies partial fields for updating an existing Subnet.
// Setting VLANID to 0 clears the VLAN assignment; setting gateway/dhcp bounds to "" clears them.
type UpdateSubnetInput struct {
	Name          *string
	VLANID        *int
	CIDR          *string
	Gateway       *string
	DHCPStart     *string
	DHCPEnd       *string
	CountDHCPPool *bool
	Description   *string
	TagIDs        *[]string
	Notes         *string
}

// NextAvailableIP represents a suggested free host address inside a subnet.
type NextAvailableIP struct {
	SubnetID    string `json:"subnet_id" doc:"Subnet identifier"`
	Address     string `json:"address" doc:"Next available host IP address skipping network, broadcast, gateway, and existing allocations"`
	InDHCPRange bool   `json:"in_dhcp_range" doc:"Whether the suggested address falls inside the subnet's configured DHCP range"`
}

// IPAllocationService is a lightweight summary of a Service linked to an IP allocation.
type IPAllocationService struct {
	ID       string          `json:"id" doc:"Unique service identifier"`
	Name     string          `json:"name" doc:"Service name"`
	NodeID   string          `json:"node_id" doc:"Hosting node identifier"`
	NodeName string          `json:"node_name" doc:"Hosting node name"`
	Port     *int            `json:"port,omitempty" doc:"Listening port, if configured"`
	Protocol ServiceProtocol `json:"protocol" doc:"Transport or application protocol"`
	Status   ServiceStatus   `json:"status" doc:"Operational status"`
}

// IPAllocation represents an IPv4 or IPv6 address allocated within a subnet.
type IPAllocation struct {
	ID               string                `json:"id" doc:"Unique IP allocation identifier"`
	SubnetID         string                `json:"subnet_id" doc:"Parent subnet identifier"`
	SubnetName       string                `json:"subnet_name" doc:"Display name of the parent subnet"`
	SubnetCIDR       string                `json:"subnet_cidr" doc:"CIDR prefix of the parent subnet"`
	SubnetVLANID     *int                  `json:"subnet_vlan_id,omitempty" doc:"VLAN ID of the parent subnet, if set"`
	Address          string                `json:"address" doc:"Canonical allocated IPv4 or IPv6 address"`
	MACAddress       string                `json:"mac_address,omitempty" doc:"Normalized colon-separated MAC address, if recorded"`
	AllocationType   AllocationType        `json:"allocation_type" doc:"Allocation kind (static, dhcp, reserved, vip)"`
	Status           AllocationStatus      `json:"status" doc:"Operational status (active, reserved, deprecated, offline)"`
	NodeID           *string               `json:"node_id,omitempty" doc:"Optional linked inventory Node ID"`
	NodeName         string                `json:"node_name,omitempty" doc:"Display name of linked Node, if any"`
	InDHCPRange      bool                  `json:"in_dhcp_range" doc:"Whether this IP falls within the parent subnet's DHCP pool"`
	Notes            string                `json:"notes" doc:"Optional notes about this allocation"`
	Online           *bool                 `json:"online,omitempty" doc:"Last scan-observed online reachability state (omitted if never scanned)"`
	LastSeenAt       *time.Time            `json:"last_seen_at,omitempty" doc:"UTC timestamp when this IP allocation was last observed live by a scan"`
	DNSRecordCount   int                   `json:"dns_record_count,omitempty" doc:"Number of DNS records linked directly or via services to this IP"`
	ImpactedDNSCount int                   `json:"impacted_dns_count,omitempty" doc:"Number of linked DNS records impacted by an IP change"`
	Services         []IPAllocationService `json:"services,omitempty" doc:"Services bound to this IP allocation (populated on detail responses)"`
	DNSRecords       []LinkedDNSRecord     `json:"dns_records,omitempty" doc:"DNS records dynamically linked to this IP allocation or its services (populated on detail responses)"`
	ProxyRoutes      []LinkedProxyRoute    `json:"proxy_routes,omitempty" doc:"Reverse proxy routes targeting services bound to this IP allocation (populated on detail responses)"`
	CreatedAt        time.Time             `json:"created_at" doc:"UTC creation timestamp"`
	UpdatedAt        time.Time             `json:"updated_at" doc:"UTC last-updated timestamp"`
}

// NodeIPAllocation is the embedded summary of an IP allocation returned on Node detail views.
type NodeIPAllocation struct {
	ID             string           `json:"id" doc:"Unique IP allocation identifier"`
	SubnetID       string           `json:"subnet_id" doc:"Parent subnet identifier"`
	SubnetName     string           `json:"subnet_name" doc:"Display name of the parent subnet"`
	SubnetCIDR     string           `json:"subnet_cidr" doc:"CIDR prefix of the parent subnet"`
	SubnetVLANID   *int             `json:"subnet_vlan_id,omitempty" doc:"VLAN ID of the parent subnet, if set"`
	Address        string           `json:"address" doc:"Canonical IPv4 or IPv6 address"`
	MACAddress     string           `json:"mac_address,omitempty" doc:"Normalized MAC address, if recorded"`
	AllocationType AllocationType   `json:"allocation_type" doc:"Allocation kind (static, dhcp, reserved, vip)"`
	Status         AllocationStatus `json:"status" doc:"Operational status"`
	InDHCPRange    bool             `json:"in_dhcp_range" doc:"Whether this IP falls within the parent subnet's DHCP pool"`
	Notes          string           `json:"notes" doc:"Optional notes"`
	Online         *bool            `json:"online,omitempty" doc:"Last scan-observed online state"`
	LastSeenAt     *time.Time       `json:"last_seen_at,omitempty" doc:"UTC timestamp when last observed live"`
}

// IPAllocationListResult holds a paginated page of IP allocations plus total counts.
type IPAllocationListResult struct {
	Items      []IPAllocation `json:"items" doc:"IP allocations matching the active filters for the requested page"`
	Total      int            `json:"total" doc:"Total number of matching IP allocations across all pages"`
	Page       int            `json:"page" doc:"Current 1-indexed page number"`
	PageSize   int            `json:"page_size" doc:"Maximum items per page"`
	TotalPages int            `json:"total_pages" doc:"Total number of pages"`
}

// ListIPAllocationsInput specifies filtering, sorting, and pagination parameters for IP allocations.
type ListIPAllocationsInput struct {
	SubnetID       string
	NodeID         string
	Status         string
	AllocationType string
	Search         string
	SortBy         string
	SortDir        string
	Page           int
	PageSize       int
}

// CreateIPAllocationInput specifies fields for creating a new IP allocation.
type CreateIPAllocationInput struct {
	SubnetID       string
	Address        string
	MACAddress     string
	AllocationType string
	Status         string
	NodeID         *string
	Notes          string
}

// UpdateIPAllocationInput specifies partial fields for updating an existing IP allocation.
// An empty-string NodeID unlinks the node; nil leaves it unchanged.
type UpdateIPAllocationInput struct {
	Address        *string
	MACAddress     *string
	AllocationType *string
	Status         *string
	NodeID         *string
	Notes          *string
}

// CreateSubnet validates CIDR, gateway/DHCP bounds, and VLAN overlap rules, then persists a Subnet.
func (s *Service) CreateSubnet(ctx context.Context, input CreateSubnetInput) (Subnet, error) {
	name, err := validateSubnetName(input.Name)
	if err != nil {
		return Subnet{}, err
	}

	vlanID, err := validateVLANID(input.VLANID)
	if err != nil {
		return Subnet{}, err
	}

	prefix, ipVersion, err := parseSubnetPrefix(input.CIDR)
	if err != nil {
		return Subnet{}, err
	}

	gateway, dhcpStart, dhcpEnd, err := validateSubnetAddresses(prefix, input.Gateway, input.DHCPStart, input.DHCPEnd)
	if err != nil {
		return Subnet{}, err
	}

	if err := s.checkSubnetOverlap(ctx, "", vlanID, prefix); err != nil {
		return Subnet{}, err
	}

	tagIDs, err := s.validateTagIDs(ctx, input.TagIDs)
	if err != nil {
		return Subnet{}, err
	}

	now := s.now()
	countDHCPPool := input.CountDHCPPool && dhcpStart != "" && dhcpEnd != ""
	created, err := s.repo.CreateSubnet(ctx, db.SubnetRecord{
		ID:            uuid.NewString(),
		Name:          name,
		VLANID:        vlanID,
		CIDR:          prefix.String(),
		IPVersion:     ipVersion,
		Gateway:       gateway,
		DHCPStart:     dhcpStart,
		DHCPEnd:       dhcpEnd,
		CountDHCPPool: countDHCPPool,
		Description:   strings.TrimSpace(input.Description),
		Notes:         input.Notes,
		CreatedAt:     now,
		UpdatedAt:     now,
	}, tagIDs)
	if err != nil {
		return Subnet{}, err
	}

	return s.GetSubnet(ctx, created.ID)
}

// GetSubnet loads a single Subnet enriched with shared tags and real-time utilization metrics.
func (s *Service) GetSubnet(ctx context.Context, id string) (Subnet, error) {
	rec, err := s.repo.GetSubnetByID(ctx, id)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return Subnet{}, ErrNotFound
		}
		return Subnet{}, err
	}

	tags, err := s.repo.ListTagsForEntity(ctx, entityTypeSubnet, rec.ID)
	if err != nil {
		return Subnet{}, err
	}

	allocs, err := s.repo.ListIPAllocationsBySubnet(ctx, rec.ID)
	if err != nil {
		return Subnet{}, err
	}

	return buildSubnet(rec, toTags(tags), allocs), nil
}

// ListSubnets queries filtered, sorted, paginated Subnets enriched with tags and utilization.
func (s *Service) ListSubnets(ctx context.Context, input ListSubnetsInput) (SubnetListResult, error) {
	if input.IPVersion != 0 && input.IPVersion != 4 && input.IPVersion != 6 {
		return SubnetListResult{}, fmt.Errorf("%w: ip_version must be 4 or 6", ErrValidation)
	}
	if input.VLANID != nil {
		if _, err := validateVLANID(input.VLANID); err != nil {
			return SubnetListResult{}, err
		}
	}

	page, pageSize := normalizePagination(input.Page, input.PageSize)
	sortBy := strings.TrimSpace(strings.ToLower(input.SortBy))
	if sortBy == "" {
		sortBy = "name"
	}
	sortDir := normalizeSortDir(input.SortDir)

	pageRes, err := s.repo.ListSubnetsPage(ctx, db.SubnetListFilter{
		Search:    strings.TrimSpace(input.Search),
		IPVersion: input.IPVersion,
		VLANID:    input.VLANID,
		TagID:     strings.TrimSpace(input.TagID),
		SortBy:    sortBy,
		SortDir:   sortDir,
		Page:      page,
		PageSize:  pageSize,
	})
	if err != nil {
		return SubnetListResult{}, err
	}

	tagsBySubnet, err := s.repo.ListEntityTagsByType(ctx, entityTypeSubnet)
	if err != nil {
		return SubnetListResult{}, err
	}

	allAllocs, err := s.repo.ListAllIPAllocations(ctx)
	if err != nil {
		return SubnetListResult{}, err
	}
	allocsBySubnet := make(map[string][]db.IPAllocationRecord)
	for _, alloc := range allAllocs {
		allocsBySubnet[alloc.SubnetID] = append(allocsBySubnet[alloc.SubnetID], alloc)
	}

	items := make([]Subnet, 0, len(pageRes.Items))
	for _, rec := range pageRes.Items {
		items = append(items, buildSubnet(rec, toTags(tagsBySubnet[rec.ID]), allocsBySubnet[rec.ID]))
	}

	return SubnetListResult{
		Items:      items,
		Total:      pageRes.Total,
		Page:       page,
		PageSize:   pageSize,
		TotalPages: computeTotalPages(pageRes.Total, pageSize),
	}, nil
}

// UpdateSubnet validates partial updates to a Subnet, re-verifying containment, overlaps, and existing allocations.
func (s *Service) UpdateSubnet(ctx context.Context, id string, input UpdateSubnetInput) (Subnet, error) {
	existing, err := s.repo.GetSubnetByID(ctx, id)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return Subnet{}, ErrNotFound
		}
		return Subnet{}, err
	}

	next := existing
	if input.Name != nil {
		name, nameErr := validateSubnetName(*input.Name)
		if nameErr != nil {
			return Subnet{}, nameErr
		}
		next.Name = name
	}
	if input.VLANID != nil {
		if *input.VLANID == 0 {
			next.VLANID = nil
		} else {
			v, vlanErr := validateVLANID(input.VLANID)
			if vlanErr != nil {
				return Subnet{}, vlanErr
			}
			next.VLANID = v
		}
	}

	cidrRaw := existing.CIDR
	if input.CIDR != nil {
		cidrRaw = *input.CIDR
	}
	prefix, ipVersion, err := parseSubnetPrefix(cidrRaw)
	if err != nil {
		return Subnet{}, err
	}
	next.CIDR = prefix.String()
	next.IPVersion = ipVersion

	gatewayRaw := existing.Gateway
	if input.Gateway != nil {
		gatewayRaw = *input.Gateway
	}
	dhcpStartRaw := existing.DHCPStart
	if input.DHCPStart != nil {
		dhcpStartRaw = *input.DHCPStart
	}
	dhcpEndRaw := existing.DHCPEnd
	if input.DHCPEnd != nil {
		dhcpEndRaw = *input.DHCPEnd
	}

	gateway, dhcpStart, dhcpEnd, err := validateSubnetAddresses(prefix, gatewayRaw, dhcpStartRaw, dhcpEndRaw)
	if err != nil {
		return Subnet{}, err
	}
	next.Gateway = gateway
	next.DHCPStart = dhcpStart
	next.DHCPEnd = dhcpEnd

	if input.CountDHCPPool != nil {
		next.CountDHCPPool = *input.CountDHCPPool
	}
	if dhcpStart == "" || dhcpEnd == "" {
		next.CountDHCPPool = false
	}

	if input.Description != nil {
		next.Description = strings.TrimSpace(*input.Description)
	}
	if input.Notes != nil {
		next.Notes = *input.Notes
	}

	if err := s.checkSubnetOverlap(ctx, existing.ID, next.VLANID, prefix); err != nil {
		return Subnet{}, err
	}

	if next.CIDR != existing.CIDR {
		allocs, allocErr := s.repo.ListIPAllocationsBySubnet(ctx, existing.ID)
		if allocErr != nil {
			return Subnet{}, allocErr
		}
		for _, alloc := range allocs {
			if _, hostErr := validateHostInSubnet(prefix, alloc.Address, "existing allocation"); hostErr != nil {
				return Subnet{}, fmt.Errorf("%w: cannot change CIDR to %s because existing allocation %s would fall outside usable bounds", ErrValidation, prefix.String(), alloc.Address)
			}
		}
	}

	var (
		tagIDs      []string
		replaceTags bool
	)
	if input.TagIDs != nil {
		replaceTags = true
		tagIDs, err = s.validateTagIDs(ctx, *input.TagIDs)
		if err != nil {
			return Subnet{}, err
		}
	}

	next.UpdatedAt = s.now()
	if _, err := s.repo.UpdateSubnet(ctx, next, tagIDs, replaceTags); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return Subnet{}, ErrNotFound
		}
		return Subnet{}, err
	}

	return s.GetSubnet(ctx, existing.ID)
}

// DeleteSubnet removes a Subnet and its cascaded IP allocations and tag links.
func (s *Service) DeleteSubnet(ctx context.Context, id string) error {
	var cascadedAllocs []db.IPAllocationRecord
	if s.entityDeleteHook != nil {
		cascadedAllocs, _ = s.repo.ListIPAllocationsBySubnet(ctx, id)
	}
	deleted, err := s.repo.DeleteSubnet(ctx, id)
	if err != nil {
		return err
	}
	if !deleted {
		return ErrNotFound
	}
	s.notifyEntityDeleted(ctx, EntityTypeSubnet, id)
	for _, alloc := range cascadedAllocs {
		s.notifyEntityDeleted(ctx, EntityTypeIP, alloc.ID)
	}
	return nil
}

// GetNextAvailableIP computes the first free usable IP address in subnetID, skipping network/broadcast/gateway/allocated IPs and an occupied DHCP pool.
func (s *Service) GetNextAvailableIP(ctx context.Context, subnetID string) (NextAvailableIP, error) {
	subnet, err := s.repo.GetSubnetByID(ctx, subnetID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return NextAvailableIP{}, ErrNotFound
		}
		return NextAvailableIP{}, err
	}

	prefix, err := netip.ParsePrefix(subnet.CIDR)
	if err != nil {
		return NextAvailableIP{}, fmt.Errorf("parse stored subnet CIDR: %w", err)
	}

	allocs, err := s.repo.ListIPAllocationsBySubnet(ctx, subnet.ID)
	if err != nil {
		return NextAvailableIP{}, err
	}

	nextAddr, ok := findNextAvailableIP(prefix, subnet.Gateway, subnet.DHCPStart, subnet.DHCPEnd, subnet.CountDHCPPool, allocs)
	if !ok {
		return NextAvailableIP{}, fmt.Errorf("%w: no available IP addresses remaining in subnet %s", ErrConflict, subnet.CIDR)
	}

	return NextAvailableIP{
		SubnetID:    subnet.ID,
		Address:     nextAddr.String(),
		InDHCPRange: addrInRange(nextAddr, subnet.DHCPStart, subnet.DHCPEnd),
	}, nil
}

// CreateIPAllocation validates address containment, uniqueness, MAC syntax, and optional Node linkage before saving.
func (s *Service) CreateIPAllocation(ctx context.Context, input CreateIPAllocationInput) (IPAllocation, error) {
	subnetID := strings.TrimSpace(input.SubnetID)
	if subnetID == "" {
		return IPAllocation{}, fmt.Errorf("%w: subnet_id is required", ErrValidation)
	}
	subnet, err := s.repo.GetSubnetByID(ctx, subnetID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return IPAllocation{}, fmt.Errorf("%w: subnet not found", ErrValidation)
		}
		return IPAllocation{}, err
	}

	prefix, err := netip.ParsePrefix(subnet.CIDR)
	if err != nil {
		return IPAllocation{}, fmt.Errorf("parse stored subnet CIDR: %w", err)
	}

	addr, err := validateHostInSubnet(prefix, input.Address, "allocation")
	if err != nil {
		return IPAllocation{}, err
	}

	mac, err := normalizeMAC(input.MACAddress)
	if err != nil {
		return IPAllocation{}, err
	}

	allocTypeStr := input.AllocationType
	if strings.TrimSpace(allocTypeStr) == "" {
		allocTypeStr = string(AllocationTypeStatic)
	}
	allocType, err := parseAllocationType(allocTypeStr)
	if err != nil {
		return IPAllocation{}, err
	}

	statusStr := input.Status
	if strings.TrimSpace(statusStr) == "" {
		statusStr = string(AllocationStatusActive)
	}
	status, err := parseAllocationStatus(statusStr)
	if err != nil {
		return IPAllocation{}, err
	}

	nodeID := cleanOptionalID(input.NodeID)
	if nodeID != nil {
		if _, nodeErr := s.repo.GetNodeByID(ctx, *nodeID); nodeErr != nil {
			if errors.Is(nodeErr, db.ErrNotFound) {
				return IPAllocation{}, fmt.Errorf("%w: linked node not found", ErrValidation)
			}
			return IPAllocation{}, nodeErr
		}
	}

	now := s.now()
	created, err := s.repo.CreateIPAllocation(ctx, db.IPAllocationRecord{
		ID:             uuid.NewString(),
		SubnetID:       subnet.ID,
		Address:        addr.String(),
		AddressSort:    addressSortKey(addr),
		MACAddress:     mac,
		AllocationType: string(allocType),
		Status:         string(status),
		NodeID:         nodeID,
		Notes:          input.Notes,
		CreatedAt:      now,
		UpdatedAt:      now,
	})
	if err != nil {
		if errors.Is(err, db.ErrConflict) {
			return IPAllocation{}, fmt.Errorf("%w: IP address %s is already allocated in subnet %s", ErrConflict, addr.String(), subnet.Name)
		}
		return IPAllocation{}, err
	}

	return s.GetIPAllocation(ctx, created.ID)
}

// GetIPAllocation loads an IP allocation enriched with subnet, node, linked services, and DNS records.
func (s *Service) GetIPAllocation(ctx context.Context, id string) (IPAllocation, error) {
	rec, err := s.repo.GetIPAllocationByID(ctx, id)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return IPAllocation{}, ErrNotFound
		}
		return IPAllocation{}, err
	}

	subnet, err := s.repo.GetSubnetByID(ctx, rec.SubnetID)
	if err != nil {
		return IPAllocation{}, err
	}

	nodeName := ""
	if rec.NodeID != nil {
		if node, nodeErr := s.repo.GetNodeByID(ctx, *rec.NodeID); nodeErr == nil {
			nodeName = node.Name
		}
	}

	linkedDNS, err := s.listLinkedDNSRecordsForIP(ctx, rec.ID)
	if err != nil {
		return IPAllocation{}, err
	}
	impactedCount := 0
	for _, d := range linkedDNS {
		if d.IPChanged {
			impactedCount++
		}
	}

	svcRecords, err := s.repo.ListServicesByIPAllocation(ctx, rec.ID)
	if err != nil {
		return IPAllocation{}, err
	}
	linkedServices := make([]IPAllocationService, 0, len(svcRecords))
	if len(svcRecords) > 0 {
		allNodes, nodesErr := s.repo.ListAllNodes(ctx)
		if nodesErr != nil {
			return IPAllocation{}, nodesErr
		}
		nodeNameByID := make(map[string]string, len(allNodes))
		for _, n := range allNodes {
			nodeNameByID[n.ID] = n.Name
		}
		for _, svc := range svcRecords {
			linkedServices = append(linkedServices, IPAllocationService{
				ID:       svc.ID,
				Name:     svc.Name,
				NodeID:   svc.NodeID,
				NodeName: nodeNameByID[svc.NodeID],
				Port:     svc.Port,
				Protocol: ServiceProtocol(svc.Protocol),
				Status:   ServiceStatus(svc.Status),
			})
		}
	}

	linkedRoutes, err := s.listLinkedProxyRoutesForIP(ctx, rec.ID)
	if err != nil {
		return IPAllocation{}, err
	}

	out := buildIPAllocation(rec, subnet, nodeName)
	out.DNSRecordCount = len(linkedDNS)
	out.ImpactedDNSCount = impactedCount
	out.Services = linkedServices
	out.DNSRecords = linkedDNS
	out.ProxyRoutes = linkedRoutes
	return out, nil
}

// ListIPAllocations queries filtered, sorted, paginated IP allocations across subnets.
func (s *Service) ListIPAllocations(ctx context.Context, input ListIPAllocationsInput) (IPAllocationListResult, error) {
	status := ""
	if strings.TrimSpace(input.Status) != "" {
		parsed, err := parseAllocationStatus(input.Status)
		if err != nil {
			return IPAllocationListResult{}, err
		}
		status = string(parsed)
	}

	allocType := ""
	if strings.TrimSpace(input.AllocationType) != "" {
		parsed, err := parseAllocationType(input.AllocationType)
		if err != nil {
			return IPAllocationListResult{}, err
		}
		allocType = string(parsed)
	}

	page, pageSize := normalizePagination(input.Page, input.PageSize)
	sortBy := strings.TrimSpace(strings.ToLower(input.SortBy))
	if sortBy == "" {
		sortBy = "address"
	}
	sortDir := normalizeSortDir(input.SortDir)

	pageRes, err := s.repo.ListIPAllocationsPage(ctx, db.IPAllocationListFilter{
		SubnetID:       strings.TrimSpace(input.SubnetID),
		NodeID:         strings.TrimSpace(input.NodeID),
		Status:         status,
		AllocationType: allocType,
		Search:         strings.TrimSpace(input.Search),
		SortBy:         sortBy,
		SortDir:        sortDir,
		Page:           page,
		PageSize:       pageSize,
	})
	if err != nil {
		return IPAllocationListResult{}, err
	}

	allSubnets, err := s.repo.ListAllSubnets(ctx)
	if err != nil {
		return IPAllocationListResult{}, err
	}
	subnetByID := make(map[string]db.SubnetRecord, len(allSubnets))
	for _, sub := range allSubnets {
		subnetByID[sub.ID] = sub
	}

	allNodes, err := s.repo.ListAllNodes(ctx)
	if err != nil {
		return IPAllocationListResult{}, err
	}
	nodeNameByID := make(map[string]string, len(allNodes))
	for _, node := range allNodes {
		nodeNameByID[node.ID] = node.Name
	}

	allZones, err := s.repo.ListAllDNSZones(ctx)
	if err != nil {
		return IPAllocationListResult{}, err
	}
	zoneByID := make(map[string]db.DNSZoneRecord, len(allZones))
	for _, z := range allZones {
		zoneByID[z.ID] = z
	}
	allDNSRecords, err := s.repo.ListAllDNSRecords(ctx)
	if err != nil {
		return IPAllocationListResult{}, err
	}
	resolveCtx, err := s.loadDNSResolutionContext(ctx)
	if err != nil {
		return IPAllocationListResult{}, err
	}
	dnsCountByIP := make(map[string]int)
	impactedCountByIP := make(map[string]int)
	for _, dnsRec := range allDNSRecords {
		targetIPID := ""
		if dnsRec.IPAllocationID != nil {
			targetIPID = *dnsRec.IPAllocationID
		} else if dnsRec.ServiceID != nil {
			if svc, ok := resolveCtx.serviceByID[*dnsRec.ServiceID]; ok && svc.IPAllocationID != nil {
				targetIPID = *svc.IPAllocationID
			}
		}
		if targetIPID == "" {
			continue
		}
		dnsCountByIP[targetIPID]++
		if resolveDNSRecord(dnsRec, zoneByID[dnsRec.ZoneID], resolveCtx).IPChanged {
			impactedCountByIP[targetIPID]++
		}
	}

	items := make([]IPAllocation, 0, len(pageRes.Items))
	for _, rec := range pageRes.Items {
		sub := subnetByID[rec.SubnetID]
		nodeName := ""
		if rec.NodeID != nil {
			nodeName = nodeNameByID[*rec.NodeID]
		}
		item := buildIPAllocation(rec, sub, nodeName)
		item.DNSRecordCount = dnsCountByIP[rec.ID]
		item.ImpactedDNSCount = impactedCountByIP[rec.ID]
		items = append(items, item)
	}

	return IPAllocationListResult{
		Items:      items,
		Total:      pageRes.Total,
		Page:       page,
		PageSize:   pageSize,
		TotalPages: computeTotalPages(pageRes.Total, pageSize),
	}, nil
}

// UpdateIPAllocation validates partial updates to an IP allocation and persists them.
func (s *Service) UpdateIPAllocation(ctx context.Context, id string, input UpdateIPAllocationInput) (IPAllocation, error) {
	existing, err := s.repo.GetIPAllocationByID(ctx, id)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return IPAllocation{}, ErrNotFound
		}
		return IPAllocation{}, err
	}

	subnet, err := s.repo.GetSubnetByID(ctx, existing.SubnetID)
	if err != nil {
		return IPAllocation{}, err
	}

	next := existing
	if input.Address != nil {
		prefix, prefixErr := netip.ParsePrefix(subnet.CIDR)
		if prefixErr != nil {
			return IPAllocation{}, fmt.Errorf("parse stored subnet CIDR: %w", prefixErr)
		}
		addr, hostErr := validateHostInSubnet(prefix, *input.Address, "allocation")
		if hostErr != nil {
			return IPAllocation{}, hostErr
		}
		next.Address = addr.String()
		next.AddressSort = addressSortKey(addr)
	}
	if input.MACAddress != nil {
		mac, macErr := normalizeMAC(*input.MACAddress)
		if macErr != nil {
			return IPAllocation{}, macErr
		}
		next.MACAddress = mac
	}
	if input.AllocationType != nil {
		at, atErr := parseAllocationType(*input.AllocationType)
		if atErr != nil {
			return IPAllocation{}, atErr
		}
		next.AllocationType = string(at)
	}
	if input.Status != nil {
		st, stErr := parseAllocationStatus(*input.Status)
		if stErr != nil {
			return IPAllocation{}, stErr
		}
		next.Status = string(st)
	}
	if input.NodeID != nil {
		candidateNodeID := cleanOptionalID(input.NodeID)
		if candidateNodeID != nil {
			if _, nodeErr := s.repo.GetNodeByID(ctx, *candidateNodeID); nodeErr != nil {
				if errors.Is(nodeErr, db.ErrNotFound) {
					return IPAllocation{}, fmt.Errorf("%w: linked node not found", ErrValidation)
				}
				return IPAllocation{}, nodeErr
			}
			linkedServices, svcErr := s.repo.ListServicesByIPAllocation(ctx, existing.ID)
			if svcErr != nil {
				return IPAllocation{}, svcErr
			}
			for _, svc := range linkedServices {
				if svc.NodeID != *candidateNodeID {
					return IPAllocation{}, fmt.Errorf("%w: IP allocation is linked to service %q on another node", ErrValidation, svc.Name)
				}
			}
		}
		next.NodeID = candidateNodeID
	}
	if input.Notes != nil {
		next.Notes = *input.Notes
	}

	next.UpdatedAt = s.now()
	if _, err := s.repo.UpdateIPAllocation(ctx, next); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return IPAllocation{}, ErrNotFound
		}
		if errors.Is(err, db.ErrConflict) {
			return IPAllocation{}, fmt.Errorf("%w: IP address %s is already allocated in subnet %s", ErrConflict, next.Address, subnet.Name)
		}
		return IPAllocation{}, err
	}

	if next.Address != existing.Address && s.dnsChangeHook != nil {
		if linkedDNS, dnsErr := s.listLinkedDNSRecordsForIP(ctx, existing.ID); dnsErr == nil {
			notifiedTargets := make(map[string]struct{})
			for _, rec := range linkedDNS {
				if !rec.Managed {
					continue
				}
				zone, zErr := s.repo.GetDNSZoneByID(ctx, rec.ZoneID)
				if zErr != nil || zone.TargetID == nil {
					continue
				}
				tid := strings.TrimSpace(*zone.TargetID)
				if tid == "" {
					continue
				}
				if _, seen := notifiedTargets[tid]; !seen {
					notifiedTargets[tid] = struct{}{}
					s.notifyDNSChange(ctx, zone.TargetID, fmt.Sprintf("Linked IP updated (%s → %s)", existing.Address, next.Address))
				}
			}
		}
	}

	if next.Address != existing.Address && s.proxyRouteChangeHook != nil {
		if linkedRoutes, routeErr := s.listLinkedProxyRoutesForIP(ctx, existing.ID); routeErr == nil {
			notifiedTargets := make(map[string]struct{})
			for _, route := range linkedRoutes {
				if !route.Enabled || route.TargetID == nil {
					continue
				}
				tid := strings.TrimSpace(*route.TargetID)
				if tid == "" {
					continue
				}
				if _, seen := notifiedTargets[tid]; !seen {
					notifiedTargets[tid] = struct{}{}
					s.notifyProxyRouteChange(ctx, route.TargetID, fmt.Sprintf("Linked IP updated (%s → %s)", existing.Address, next.Address))
				}
			}
		}
	}

	return s.GetIPAllocation(ctx, existing.ID)
}

// DeleteIPAllocation deletes an IP allocation by ID.
func (s *Service) DeleteIPAllocation(ctx context.Context, id string) error {
	deleted, err := s.repo.DeleteIPAllocation(ctx, id)
	if err != nil {
		return err
	}
	if !deleted {
		return ErrNotFound
	}
	s.notifyEntityDeleted(ctx, EntityTypeIP, id)
	return nil
}

func (s *Service) listNodeIPAllocations(ctx context.Context, nodeID string) ([]NodeIPAllocation, error) {
	allocs, err := s.repo.ListIPAllocationsByNode(ctx, nodeID)
	if err != nil {
		return nil, err
	}
	if len(allocs) == 0 {
		return []NodeIPAllocation{}, nil
	}

	allSubnets, err := s.repo.ListAllSubnets(ctx)
	if err != nil {
		return nil, err
	}
	subnetByID := make(map[string]db.SubnetRecord, len(allSubnets))
	for _, sub := range allSubnets {
		subnetByID[sub.ID] = sub
	}

	out := make([]NodeIPAllocation, 0, len(allocs))
	for _, rec := range allocs {
		sub := subnetByID[rec.SubnetID]
		out = append(out, NodeIPAllocation{
			ID:             rec.ID,
			SubnetID:       rec.SubnetID,
			SubnetName:     sub.Name,
			SubnetCIDR:     sub.CIDR,
			SubnetVLANID:   sub.VLANID,
			Address:        rec.Address,
			MACAddress:     rec.MACAddress,
			AllocationType: AllocationType(rec.AllocationType),
			Status:         AllocationStatus(rec.Status),
			InDHCPRange:    isAddrInDHCPRange(rec.Address, sub.DHCPStart, sub.DHCPEnd),
			Notes:          rec.Notes,
			Online:         rec.Online,
			LastSeenAt:     rec.LastSeenAt,
		})
	}
	return out, nil
}

func (s *Service) checkSubnetOverlap(ctx context.Context, excludeID string, vlanID *int, candidate netip.Prefix) error {
	existing, err := s.repo.ListAllSubnets(ctx)
	if err != nil {
		return err
	}
	for _, sub := range existing {
		if sub.ID == excludeID {
			continue
		}
		if !sameVLANScope(sub.VLANID, vlanID) {
			continue
		}
		other, parseErr := netip.ParsePrefix(sub.CIDR)
		if parseErr != nil {
			continue
		}
		if other.Overlaps(candidate) {
			scope := "untagged network scope"
			if vlanID != nil {
				scope = fmt.Sprintf("VLAN %d", *vlanID)
			}
			return fmt.Errorf("%w: CIDR %s overlaps existing subnet %q (%s) in %s", ErrConflict, candidate.String(), sub.Name, sub.CIDR, scope)
		}
	}
	return nil
}

func validateSubnetName(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > 120 {
		return "", fmt.Errorf("%w: subnet name must be between 1 and 120 characters", ErrValidation)
	}
	return trimmed, nil
}

func validateVLANID(raw *int) (*int, error) {
	if raw == nil {
		return nil, nil
	}
	if *raw < 1 || *raw > 4094 {
		return nil, fmt.Errorf("%w: vlan_id must be between 1 and 4094", ErrValidation)
	}
	v := *raw
	return &v, nil
}

func validateSubnetAddresses(prefix netip.Prefix, gatewayRaw, dhcpStartRaw, dhcpEndRaw string) (string, string, string, error) {
	gateway := ""
	if strings.TrimSpace(gatewayRaw) != "" {
		gw, err := validateHostInSubnet(prefix, gatewayRaw, "gateway")
		if err != nil {
			return "", "", "", err
		}
		gateway = gw.String()
	}

	startTrimmed := strings.TrimSpace(dhcpStartRaw)
	endTrimmed := strings.TrimSpace(dhcpEndRaw)
	if (startTrimmed == "") != (endTrimmed == "") {
		return "", "", "", fmt.Errorf("%w: dhcp_start and dhcp_end must both be provided together", ErrValidation)
	}

	dhcpStart := ""
	dhcpEnd := ""
	if startTrimmed != "" {
		startAddr, err := validateHostInSubnet(prefix, startTrimmed, "dhcp_start")
		if err != nil {
			return "", "", "", err
		}
		endAddr, err := validateHostInSubnet(prefix, endTrimmed, "dhcp_end")
		if err != nil {
			return "", "", "", err
		}
		if startAddr.Compare(endAddr) > 0 {
			return "", "", "", fmt.Errorf("%w: dhcp_start (%s) must be less than or equal to dhcp_end (%s)", ErrValidation, startAddr.String(), endAddr.String())
		}
		dhcpStart = startAddr.String()
		dhcpEnd = endAddr.String()
	}

	return gateway, dhcpStart, dhcpEnd, nil
}

func parseAllocationType(raw string) (AllocationType, error) {
	at := AllocationType(strings.TrimSpace(strings.ToLower(raw)))
	if _, ok := validAllocationTypes[at]; !ok {
		return "", fmt.Errorf("%w: invalid allocation_type %q", ErrValidation, raw)
	}
	return at, nil
}

func parseAllocationStatus(raw string) (AllocationStatus, error) {
	st := AllocationStatus(strings.TrimSpace(strings.ToLower(raw)))
	if _, ok := validAllocationStatuses[st]; !ok {
		return "", fmt.Errorf("%w: invalid status %q", ErrValidation, raw)
	}
	return st, nil
}

func buildSubnet(rec db.SubnetRecord, tags []Tag, allocs []db.IPAllocationRecord) Subnet {
	var util SubnetUtilization
	if prefix, err := netip.ParsePrefix(rec.CIDR); err == nil {
		util = computeUtilization(prefix, rec.Gateway, rec.DHCPStart, rec.DHCPEnd, rec.CountDHCPPool, allocs)
	}
	return Subnet{
		ID:            rec.ID,
		Name:          rec.Name,
		VLANID:        rec.VLANID,
		CIDR:          rec.CIDR,
		IPVersion:     rec.IPVersion,
		Gateway:       rec.Gateway,
		DHCPStart:     rec.DHCPStart,
		DHCPEnd:       rec.DHCPEnd,
		CountDHCPPool: rec.CountDHCPPool,
		Description:   rec.Description,
		Tags:          tags,
		Notes:         rec.Notes,
		Utilization:   util,
		CreatedAt:     rec.CreatedAt,
		UpdatedAt:     rec.UpdatedAt,
	}
}

func buildIPAllocation(rec db.IPAllocationRecord, subnet db.SubnetRecord, nodeName string) IPAllocation {
	return IPAllocation{
		ID:             rec.ID,
		SubnetID:       rec.SubnetID,
		SubnetName:     subnet.Name,
		SubnetCIDR:     subnet.CIDR,
		SubnetVLANID:   subnet.VLANID,
		Address:        rec.Address,
		MACAddress:     rec.MACAddress,
		AllocationType: AllocationType(rec.AllocationType),
		Status:         AllocationStatus(rec.Status),
		NodeID:         rec.NodeID,
		NodeName:       nodeName,
		InDHCPRange:    isAddrInDHCPRange(rec.Address, subnet.DHCPStart, subnet.DHCPEnd),
		Notes:          rec.Notes,
		Online:         rec.Online,
		LastSeenAt:     rec.LastSeenAt,
		CreatedAt:      rec.CreatedAt,
		UpdatedAt:      rec.UpdatedAt,
	}
}

func normalizePagination(page, pageSize int) (int, int) {
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 25
	}
	if pageSize > 100 {
		pageSize = 100
	}
	return page, pageSize
}

func normalizeSortDir(raw string) string {
	if strings.EqualFold(strings.TrimSpace(raw), "desc") {
		return "desc"
	}
	return "asc"
}

func computeTotalPages(total, pageSize int) int {
	if total <= 0 {
		return 0
	}
	return (total + pageSize - 1) / pageSize
}
