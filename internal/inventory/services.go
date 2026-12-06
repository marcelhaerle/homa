package inventory

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	"homa/internal/db"
)

// ServiceProtocol categorizes the transport or application protocol of a Service.
type ServiceProtocol string

// Supported ServiceProtocol values.
const (
	ServiceProtocolTCP   ServiceProtocol = "tcp"
	ServiceProtocolUDP   ServiceProtocol = "udp"
	ServiceProtocolHTTP  ServiceProtocol = "http"
	ServiceProtocolHTTPS ServiceProtocol = "https"
)

// ServiceStatus represents the operational lifecycle status of a Service.
type ServiceStatus string

// Supported ServiceStatus values.
const (
	ServiceStatusActive      ServiceStatus = "active"
	ServiceStatusPlanned     ServiceStatus = "planned"
	ServiceStatusDegraded    ServiceStatus = "degraded"
	ServiceStatusMaintenance ServiceStatus = "maintenance"
	ServiceStatusOffline     ServiceStatus = "offline"
	ServiceStatusDeprecated  ServiceStatus = "deprecated"
)

var validServiceProtocols = map[ServiceProtocol]struct{}{
	ServiceProtocolTCP:   {},
	ServiceProtocolUDP:   {},
	ServiceProtocolHTTP:  {},
	ServiceProtocolHTTPS: {},
}

var validServiceStatuses = map[ServiceStatus]struct{}{
	ServiceStatusActive:      {},
	ServiceStatusPlanned:     {},
	ServiceStatusDegraded:    {},
	ServiceStatusMaintenance: {},
	ServiceStatusOffline:     {},
	ServiceStatusDeprecated:  {},
}

// HostedService represents a homelab application or service running on a Node.
type HostedService struct {
	ID             string             `json:"id" doc:"Unique service identifier"`
	Name           string             `json:"name" doc:"Human-readable service or application name"`
	NodeID         string             `json:"node_id" doc:"Hosting inventory Node ID"`
	NodeName       string             `json:"node_name" doc:"Display name of the hosting Node"`
	IPAllocationID *string            `json:"ip_allocation_id,omitempty" doc:"Optional linked IP Allocation ID"`
	IPAddress      string             `json:"ip_address,omitempty" doc:"Canonical IP address of linked IP Allocation, if any"`
	SubnetID       string             `json:"subnet_id,omitempty" doc:"Subnet ID of linked IP Allocation, if any"`
	SubnetName     string             `json:"subnet_name,omitempty" doc:"Subnet name of linked IP Allocation, if any"`
	Port           *int               `json:"port,omitempty" doc:"Optional listening network port (1-65535)"`
	Protocol       ServiceProtocol    `json:"protocol" doc:"Transport or application protocol (tcp, udp, http, https)"`
	URL            string             `json:"url,omitempty" doc:"Optional external URL (http/https) or relative path (/...)"`
	AppType        string             `json:"app_type,omitempty" doc:"Optional application type or fingerprint signature"`
	Status         ServiceStatus      `json:"status" doc:"Operational status (active, planned, degraded, maintenance, offline, deprecated)"`
	Tags           []Tag              `json:"tags" doc:"Shared tags assigned to this service"`
	Notes          string             `json:"notes" doc:"Markdown documentation notes"`
	Online         *bool              `json:"online,omitempty" doc:"Last scan-observed port reachability state (omitted if never scanned)"`
	LastSeenAt     *time.Time         `json:"last_seen_at,omitempty" doc:"UTC timestamp when this service port was last observed live by a scan"`
	Health         string             `json:"health,omitempty" doc:"Derived monitoring Entity Health from linked Checks (healthy, unhealthy, paused, unknown)"`
	DNSRecords     []LinkedDNSRecord  `json:"dns_records,omitempty" doc:"DNS records linked to this service or its IP allocation (populated on detail responses)"`
	ProxyRoutes    []LinkedProxyRoute `json:"proxy_routes,omitempty" doc:"Reverse proxy routes targeting this service (populated on detail responses)"`
	CreatedAt      time.Time          `json:"created_at" doc:"UTC creation timestamp"`
	UpdatedAt      time.Time          `json:"updated_at" doc:"UTC last-updated timestamp"`
}

// NodeService is the embedded summary of a Service returned on Node detail views.
type NodeService struct {
	ID             string          `json:"id" doc:"Unique service identifier"`
	Name           string          `json:"name" doc:"Service name"`
	IPAllocationID *string         `json:"ip_allocation_id,omitempty" doc:"Optional linked IP Allocation ID"`
	IPAddress      string          `json:"ip_address,omitempty" doc:"Canonical IP address of linked allocation, if any"`
	Port           *int            `json:"port,omitempty" doc:"Optional network port (1-65535)"`
	Protocol       ServiceProtocol `json:"protocol" doc:"Transport/application protocol"`
	URL            string          `json:"url,omitempty" doc:"Configured external URL or relative path"`
	AppType        string          `json:"app_type,omitempty" doc:"Application type/signature"`
	Status         ServiceStatus   `json:"status" doc:"Operational status"`
	Tags           []Tag           `json:"tags" doc:"Assigned shared tags"`
	Notes          string          `json:"notes" doc:"Markdown documentation notes"`
	Online         *bool           `json:"online,omitempty" doc:"Last scan-observed online state"`
	LastSeenAt     *time.Time      `json:"last_seen_at,omitempty" doc:"UTC timestamp when last observed live"`
}

// ServiceListResult holds a paginated page of Services plus total counts and distinct app types.
type ServiceListResult struct {
	Items      []HostedService `json:"items" doc:"Services matching the active filters for the requested page"`
	Total      int             `json:"total" doc:"Total number of matching services across all pages"`
	Page       int             `json:"page" doc:"Current 1-indexed page number"`
	PageSize   int             `json:"page_size" doc:"Maximum items per page"`
	TotalPages int             `json:"total_pages" doc:"Total number of pages"`
	AppTypes   []string        `json:"app_types" doc:"Distinct non-empty application types available for filtering"`
}

// ListServicesInput specifies filtering, sorting, and pagination parameters for services.
type ListServicesInput struct {
	Search   string
	NodeID   string
	Status   string
	Protocol string
	AppType  string
	TagID    string
	SortBy   string
	SortDir  string
	Page     int
	PageSize int
}

// CreateServiceInput specifies fields for creating a new Service.
type CreateServiceInput struct {
	Name           string
	NodeID         string
	IPAllocationID *string
	Port           *int
	Protocol       string
	URL            string
	AppType        string
	Status         string
	TagIDs         []string
	Notes          string
}

// UpdateServiceInput specifies partial fields for updating an existing Service.
// An empty-string IPAllocationID unlinks the IP; setting Port to 0 clears the port.
type UpdateServiceInput struct {
	Name           *string
	NodeID         *string
	IPAllocationID *string
	Port           *int
	Protocol       *string
	URL            *string
	AppType        *string
	Status         *string
	TagIDs         *[]string
	Notes          *string
}

// CreateService validates inputs, enforces Node/IP relationship integrity, and persists a Service.
func (s *Service) CreateService(ctx context.Context, input CreateServiceInput) (HostedService, error) {
	name, err := validateServiceName(input.Name)
	if err != nil {
		return HostedService{}, err
	}

	nodeID, err := s.validateHostingNode(ctx, input.NodeID)
	if err != nil {
		return HostedService{}, err
	}

	ipAllocID := cleanOptionalID(input.IPAllocationID)
	if err := s.validateServiceIPAllocation(ctx, nodeID, ipAllocID); err != nil {
		return HostedService{}, err
	}

	port, err := validateServicePort(input.Port)
	if err != nil {
		return HostedService{}, err
	}

	protocolStr := input.Protocol
	if strings.TrimSpace(protocolStr) == "" {
		protocolStr = string(ServiceProtocolTCP)
	}
	protocol, err := parseServiceProtocol(protocolStr)
	if err != nil {
		return HostedService{}, err
	}

	cleanURL, err := validateServiceURL(input.URL)
	if err != nil {
		return HostedService{}, err
	}

	appType, err := validateServiceAppType(input.AppType)
	if err != nil {
		return HostedService{}, err
	}

	statusStr := input.Status
	if strings.TrimSpace(statusStr) == "" {
		statusStr = string(ServiceStatusActive)
	}
	status, err := parseServiceStatus(statusStr)
	if err != nil {
		return HostedService{}, err
	}

	tagIDs, err := s.validateTagIDs(ctx, input.TagIDs)
	if err != nil {
		return HostedService{}, err
	}

	now := s.now()
	created, err := s.repo.CreateService(ctx, db.ServiceRecord{
		ID:             uuid.NewString(),
		Name:           name,
		NodeID:         nodeID,
		IPAllocationID: ipAllocID,
		Port:           port,
		Protocol:       string(protocol),
		URL:            cleanURL,
		AppType:        appType,
		Status:         string(status),
		Notes:          input.Notes,
		CreatedAt:      now,
		UpdatedAt:      now,
	}, tagIDs)
	if err != nil {
		return HostedService{}, err
	}

	return s.GetService(ctx, created.ID)
}

// GetService fetches a single Service enriched with hosting Node, IP Allocation, Subnet, and Tag details.
func (s *Service) GetService(ctx context.Context, id string) (HostedService, error) {
	rec, err := s.repo.GetServiceByID(ctx, id)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return HostedService{}, ErrNotFound
		}
		return HostedService{}, err
	}

	node, err := s.repo.GetNodeByID(ctx, rec.NodeID)
	if err != nil {
		return HostedService{}, err
	}

	var ipAddress, subnetID, subnetName string
	if rec.IPAllocationID != nil {
		if alloc, allocErr := s.repo.GetIPAllocationByID(ctx, *rec.IPAllocationID); allocErr == nil {
			ipAddress = alloc.Address
			subnetID = alloc.SubnetID
			if sub, subErr := s.repo.GetSubnetByID(ctx, alloc.SubnetID); subErr == nil {
				subnetName = sub.Name
			}
		}
	}

	tags, err := s.repo.ListTagsForEntity(ctx, entityTypeService, rec.ID)
	if err != nil {
		return HostedService{}, err
	}

	linkedDNS, err := s.listLinkedDNSRecordsForService(ctx, rec.ID, rec.IPAllocationID)
	if err != nil {
		return HostedService{}, err
	}

	linkedRoutes, err := s.listLinkedProxyRoutesForService(ctx, rec.ID)
	if err != nil {
		return HostedService{}, err
	}

	out := buildHostedService(rec, serviceEnrichment{
		nodeName:   node.Name,
		ipAddress:  ipAddress,
		subnetID:   subnetID,
		subnetName: subnetName,
	}, toTags(tags))
	out.DNSRecords = linkedDNS
	out.ProxyRoutes = linkedRoutes
	return out, nil
}

// ListServices queries filtered, sorted, paginated Services enriched with node/IP metadata and distinct app types.
func (s *Service) ListServices(ctx context.Context, input ListServicesInput) (ServiceListResult, error) {
	status := ""
	if strings.TrimSpace(input.Status) != "" {
		parsed, err := parseServiceStatus(input.Status)
		if err != nil {
			return ServiceListResult{}, err
		}
		status = string(parsed)
	}

	protocol := ""
	if strings.TrimSpace(input.Protocol) != "" {
		parsed, err := parseServiceProtocol(input.Protocol)
		if err != nil {
			return ServiceListResult{}, err
		}
		protocol = string(parsed)
	}

	page, pageSize := normalizePagination(input.Page, input.PageSize)
	sortBy := strings.TrimSpace(strings.ToLower(input.SortBy))
	if sortBy == "" {
		sortBy = "name"
	}
	sortDir := normalizeSortDir(input.SortDir)

	pageRes, err := s.repo.ListServicesPage(ctx, db.ServiceListFilter{
		Search:   strings.TrimSpace(input.Search),
		NodeID:   strings.TrimSpace(input.NodeID),
		Status:   status,
		Protocol: protocol,
		AppType:  strings.TrimSpace(input.AppType),
		TagID:    strings.TrimSpace(input.TagID),
		SortBy:   sortBy,
		SortDir:  sortDir,
		Page:     page,
		PageSize: pageSize,
	})
	if err != nil {
		return ServiceListResult{}, err
	}

	appTypes, err := s.repo.ListDistinctServiceAppTypes(ctx)
	if err != nil {
		return ServiceListResult{}, err
	}

	allNodes, err := s.repo.ListAllNodes(ctx)
	if err != nil {
		return ServiceListResult{}, err
	}
	nodeNameByID := make(map[string]string, len(allNodes))
	for _, n := range allNodes {
		nodeNameByID[n.ID] = n.Name
	}

	allAllocs, err := s.repo.ListAllIPAllocations(ctx)
	if err != nil {
		return ServiceListResult{}, err
	}
	allocByID := make(map[string]db.IPAllocationRecord, len(allAllocs))
	for _, a := range allAllocs {
		allocByID[a.ID] = a
	}

	allSubnets, err := s.repo.ListAllSubnets(ctx)
	if err != nil {
		return ServiceListResult{}, err
	}
	subnetNameByID := make(map[string]string, len(allSubnets))
	for _, sub := range allSubnets {
		subnetNameByID[sub.ID] = sub.Name
	}

	tagsByService, err := s.repo.ListEntityTagsByType(ctx, entityTypeService)
	if err != nil {
		return ServiceListResult{}, err
	}

	items := make([]HostedService, 0, len(pageRes.Items))
	for _, rec := range pageRes.Items {
		var ipAddress, subnetID, subnetName string
		if rec.IPAllocationID != nil {
			if alloc, ok := allocByID[*rec.IPAllocationID]; ok {
				ipAddress = alloc.Address
				subnetID = alloc.SubnetID
				subnetName = subnetNameByID[alloc.SubnetID]
			}
		}
		items = append(items, buildHostedService(
			rec,
			serviceEnrichment{
				nodeName:   nodeNameByID[rec.NodeID],
				ipAddress:  ipAddress,
				subnetID:   subnetID,
				subnetName: subnetName,
			},
			toTags(tagsByService[rec.ID]),
		))
	}

	return ServiceListResult{
		Items:      items,
		Total:      pageRes.Total,
		Page:       page,
		PageSize:   pageSize,
		TotalPages: computeTotalPages(pageRes.Total, pageSize),
		AppTypes:   appTypes,
	}, nil
}

// UpdateService validates partial updates, re-checks Node/IP integrity, and persists changes.
func (s *Service) UpdateService(ctx context.Context, id string, input UpdateServiceInput) (HostedService, error) {
	existing, err := s.repo.GetServiceByID(ctx, id)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return HostedService{}, ErrNotFound
		}
		return HostedService{}, err
	}

	next := existing
	if input.Name != nil {
		name, nameErr := validateServiceName(*input.Name)
		if nameErr != nil {
			return HostedService{}, nameErr
		}
		next.Name = name
	}

	if input.NodeID != nil {
		nodeID, nodeErr := s.validateHostingNode(ctx, *input.NodeID)
		if nodeErr != nil {
			return HostedService{}, nodeErr
		}
		next.NodeID = nodeID
	}

	if input.IPAllocationID != nil {
		next.IPAllocationID = cleanOptionalID(input.IPAllocationID)
	}

	if input.NodeID != nil || input.IPAllocationID != nil {
		if err := s.validateServiceIPAllocation(ctx, next.NodeID, next.IPAllocationID); err != nil {
			return HostedService{}, err
		}
	}

	if input.Port != nil {
		if *input.Port == 0 {
			next.Port = nil
		} else {
			p, portErr := validateServicePort(input.Port)
			if portErr != nil {
				return HostedService{}, portErr
			}
			next.Port = p
		}
	}

	if input.Protocol != nil {
		protocol, protoErr := parseServiceProtocol(*input.Protocol)
		if protoErr != nil {
			return HostedService{}, protoErr
		}
		next.Protocol = string(protocol)
	}

	if input.URL != nil {
		cleanURL, urlErr := validateServiceURL(*input.URL)
		if urlErr != nil {
			return HostedService{}, urlErr
		}
		next.URL = cleanURL
	}

	if input.AppType != nil {
		appType, appErr := validateServiceAppType(*input.AppType)
		if appErr != nil {
			return HostedService{}, appErr
		}
		next.AppType = appType
	}

	if input.Status != nil {
		status, stErr := parseServiceStatus(*input.Status)
		if stErr != nil {
			return HostedService{}, stErr
		}
		next.Status = string(status)
	}

	if input.Notes != nil {
		next.Notes = *input.Notes
	}

	var (
		tagIDs      []string
		replaceTags bool
	)
	if input.TagIDs != nil {
		replaceTags = true
		tagIDs, err = s.validateTagIDs(ctx, *input.TagIDs)
		if err != nil {
			return HostedService{}, err
		}
	}

	next.UpdatedAt = s.now()
	if _, err := s.repo.UpdateService(ctx, next, tagIDs, replaceTags); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return HostedService{}, ErrNotFound
		}
		return HostedService{}, err
	}

	if !equalOptionalString(next.IPAllocationID, existing.IPAllocationID) && s.dnsChangeHook != nil {
		if linkedDNS, dnsErr := s.repo.ListDNSRecordsByService(ctx, existing.ID); dnsErr == nil {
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
					s.notifyDNSChange(ctx, zone.TargetID, fmt.Sprintf("Service %q linked IP updated", next.Name))
				}
			}
		}
	}

	upstreamChanged := !equalOptionalString(next.IPAllocationID, existing.IPAllocationID) ||
		!equalOptionalInt(next.Port, existing.Port) ||
		next.Protocol != existing.Protocol ||
		next.URL != existing.URL ||
		next.NodeID != existing.NodeID
	if upstreamChanged && s.proxyRouteChangeHook != nil {
		if linkedRoutes, routeErr := s.repo.ListReverseProxyRoutesByService(ctx, existing.ID); routeErr == nil {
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
					s.notifyProxyRouteChange(ctx, route.TargetID, fmt.Sprintf("Service %q upstream updated", next.Name))
				}
			}
		}
	}

	return s.GetService(ctx, existing.ID)
}

func equalOptionalInt(a, b *int) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

// DeleteService deletes a Service and its tag assignments.
func (s *Service) DeleteService(ctx context.Context, id string) error {
	deleted, err := s.repo.DeleteService(ctx, id)
	if err != nil {
		return err
	}
	if !deleted {
		return ErrNotFound
	}
	s.notifyEntityDeleted(ctx, EntityTypeService, id)
	return nil
}

func (s *Service) listNodeServices(ctx context.Context, nodeID string) ([]NodeService, error) {
	services, err := s.repo.ListServicesByNode(ctx, nodeID)
	if err != nil {
		return nil, err
	}
	if len(services) == 0 {
		return []NodeService{}, nil
	}

	allAllocs, err := s.repo.ListAllIPAllocations(ctx)
	if err != nil {
		return nil, err
	}
	allocByID := make(map[string]db.IPAllocationRecord, len(allAllocs))
	for _, a := range allAllocs {
		allocByID[a.ID] = a
	}

	tagsByService, err := s.repo.ListEntityTagsByType(ctx, entityTypeService)
	if err != nil {
		return nil, err
	}

	out := make([]NodeService, 0, len(services))
	for _, rec := range services {
		ipAddress := ""
		if rec.IPAllocationID != nil {
			if alloc, ok := allocByID[*rec.IPAllocationID]; ok {
				ipAddress = alloc.Address
			}
		}
		out = append(out, NodeService{
			ID:             rec.ID,
			Name:           rec.Name,
			IPAllocationID: rec.IPAllocationID,
			IPAddress:      ipAddress,
			Port:           rec.Port,
			Protocol:       ServiceProtocol(rec.Protocol),
			URL:            rec.URL,
			AppType:        rec.AppType,
			Status:         ServiceStatus(rec.Status),
			Tags:           toTags(tagsByService[rec.ID]),
			Notes:          rec.Notes,
			Online:         rec.Online,
			LastSeenAt:     rec.LastSeenAt,
		})
	}
	return out, nil
}

func (s *Service) validateHostingNode(ctx context.Context, rawNodeID string) (string, error) {
	nodeID := strings.TrimSpace(rawNodeID)
	if nodeID == "" {
		return "", fmt.Errorf("%w: node_id is required", ErrValidation)
	}
	if _, err := s.repo.GetNodeByID(ctx, nodeID); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return "", fmt.Errorf("%w: hosting node not found", ErrValidation)
		}
		return "", err
	}
	return nodeID, nil
}

func (s *Service) validateServiceIPAllocation(ctx context.Context, nodeID string, ipAllocationID *string) error {
	if ipAllocationID == nil {
		return nil
	}
	alloc, err := s.repo.GetIPAllocationByID(ctx, *ipAllocationID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return fmt.Errorf("%w: linked IP allocation not found", ErrValidation)
		}
		return err
	}
	if alloc.NodeID != nil && *alloc.NodeID != nodeID {
		return fmt.Errorf("%w: linked IP allocation %s belongs to a different node", ErrValidation, alloc.Address)
	}
	return nil
}

func validateServiceName(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > 120 {
		return "", fmt.Errorf("%w: service name must be between 1 and 120 characters", ErrValidation)
	}
	return trimmed, nil
}

func validateServicePort(raw *int) (*int, error) {
	if raw == nil {
		return nil, nil
	}
	if *raw < 1 || *raw > 65535 {
		return nil, fmt.Errorf("%w: port must be between 1 and 65535", ErrValidation)
	}
	v := *raw
	return &v, nil
}

func parseServiceProtocol(raw string) (ServiceProtocol, error) {
	p := ServiceProtocol(strings.TrimSpace(strings.ToLower(raw)))
	if _, ok := validServiceProtocols[p]; !ok {
		return "", fmt.Errorf("%w: invalid protocol %q (must be tcp, udp, http, or https)", ErrValidation, raw)
	}
	return p, nil
}

func parseServiceStatus(raw string) (ServiceStatus, error) {
	st := ServiceStatus(strings.TrimSpace(strings.ToLower(raw)))
	if _, ok := validServiceStatuses[st]; !ok {
		return "", fmt.Errorf("%w: invalid service status %q", ErrValidation, raw)
	}
	return st, nil
}

func validateServiceURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if len(trimmed) > 2048 {
		return "", fmt.Errorf("%w: URL must be 2048 characters or fewer", ErrValidation)
	}
	if strings.ContainsAny(trimmed, " \t\r\n") {
		return "", fmt.Errorf("%w: URL cannot contain whitespace", ErrValidation)
	}
	if strings.HasPrefix(trimmed, "/") {
		return trimmed, nil
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("%w: invalid URL %q", ErrValidation, trimmed)
	}
	scheme := strings.ToLower(parsed.Scheme)
	if (scheme != "http" && scheme != "https") || parsed.Host == "" {
		return "", fmt.Errorf("%w: URL must start with http://, https://, or /", ErrValidation)
	}
	return trimmed, nil
}

func validateServiceAppType(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) > 80 {
		return "", fmt.Errorf("%w: app_type must be 80 characters or fewer", ErrValidation)
	}
	return trimmed, nil
}

type serviceEnrichment struct {
	nodeName   string
	ipAddress  string
	subnetID   string
	subnetName string
}

func buildHostedService(rec db.ServiceRecord, enriched serviceEnrichment, tags []Tag) HostedService {
	return HostedService{
		ID:             rec.ID,
		Name:           rec.Name,
		NodeID:         rec.NodeID,
		NodeName:       enriched.nodeName,
		IPAllocationID: rec.IPAllocationID,
		IPAddress:      enriched.ipAddress,
		SubnetID:       enriched.subnetID,
		SubnetName:     enriched.subnetName,
		Port:           rec.Port,
		Protocol:       ServiceProtocol(rec.Protocol),
		URL:            rec.URL,
		AppType:        rec.AppType,
		Status:         ServiceStatus(rec.Status),
		Tags:           tags,
		Notes:          rec.Notes,
		Online:         rec.Online,
		LastSeenAt:     rec.LastSeenAt,
		CreatedAt:      rec.CreatedAt,
		UpdatedAt:      rec.UpdatedAt,
	}
}
