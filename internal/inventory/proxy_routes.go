package inventory

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"homa/internal/db"
)

// ProxyTLSMode enumerates supported TLS modes for Reverse Proxy Routes.
type ProxyTLSMode string

// Supported ProxyTLSMode values.
const (
	ProxyTLSModeAuto     ProxyTLSMode = "auto"
	ProxyTLSModeInternal ProxyTLSMode = "internal"
	ProxyTLSModeOff      ProxyTLSMode = "off"
	ProxyTLSModeCustom   ProxyTLSMode = "custom"
)

var validProxyTLSModes = map[ProxyTLSMode]struct{}{
	ProxyTLSModeAuto:     {},
	ProxyTLSModeInternal: {},
	ProxyTLSModeOff:      {},
	ProxyTLSModeCustom:   {},
}

// ReverseProxyRoute models an external or internal domain routed to a homelab Service or explicit upstream URL.
type ReverseProxyRoute struct {
	ID               string       `json:"id" doc:"Unique reverse proxy route identifier"`
	Hostname         string       `json:"hostname" doc:"Normalized external or internal hostname/domain (supports leading wildcard *.)"`
	ServiceID        *string      `json:"service_id,omitempty" doc:"Optional linked upstream Service ID"`
	ServiceName      string       `json:"service_name,omitempty" doc:"Display name of the linked upstream Service, if any"`
	ServiceNodeID    string       `json:"service_node_id,omitempty" doc:"Hosting node ID of the linked Service, if any"`
	ServiceNodeName  string       `json:"service_node_name,omitempty" doc:"Hosting node name of the linked Service, if any"`
	ServiceIPAddress string       `json:"service_ip_address,omitempty" doc:"Current canonical IP address of the linked Service, if any"`
	ServicePort      *int         `json:"service_port,omitempty" doc:"Listening port of the linked Service, if any"`
	ServiceProtocol  string       `json:"service_protocol,omitempty" doc:"Protocol of the linked Service, if any"`
	UpstreamURL      string       `json:"upstream_url,omitempty" doc:"Explicit upstream URL when not linked to a Service"`
	ResolvedUpstream string       `json:"resolved_upstream" doc:"Effective upstream URL resolved from linked Service or explicit upstream_url"`
	TargetID         *string      `json:"target_id,omitempty" doc:"Optional assigned reverse proxy automation target identifier"`
	TLSMode          ProxyTLSMode `json:"tls_mode" doc:"TLS termination mode (auto, internal, off, custom)"`
	CustomDirectives string       `json:"custom_directives" doc:"Optional custom Caddy directive snippet"`
	Enabled          bool         `json:"enabled" doc:"Whether this route is enabled for reconciliation"`
	Tags             []Tag        `json:"tags" doc:"Shared tags assigned to this reverse proxy route"`
	Notes            string       `json:"notes" doc:"Markdown documentation notes"`
	CreatedAt        time.Time    `json:"created_at" doc:"UTC creation timestamp"`
	UpdatedAt        time.Time    `json:"updated_at" doc:"UTC last-updated timestamp"`
}

// LinkedProxyRoute is a compact summary of a Reverse Proxy Route displayed on Service and IP detail pages.
type LinkedProxyRoute struct {
	ID               string       `json:"id" doc:"Unique reverse proxy route identifier"`
	Hostname         string       `json:"hostname" doc:"Routed hostname or domain"`
	ResolvedUpstream string       `json:"resolved_upstream" doc:"Effective upstream URL"`
	TargetID         *string      `json:"target_id,omitempty" doc:"Assigned reverse proxy target, if any"`
	TLSMode          ProxyTLSMode `json:"tls_mode" doc:"TLS mode"`
	Enabled          bool         `json:"enabled" doc:"Whether the route is enabled"`
	ServiceID        *string      `json:"service_id,omitempty" doc:"Linked Service ID, if any"`
	ServiceName      string       `json:"service_name,omitempty" doc:"Linked Service name, if any"`
}

// ReverseProxyRouteListResult holds a paginated page of Reverse Proxy Routes plus total counts.
type ReverseProxyRouteListResult struct {
	Items      []ReverseProxyRoute `json:"items" doc:"Reverse proxy routes matching the active filters for the requested page"`
	Total      int                 `json:"total" doc:"Total number of matching reverse proxy routes across all pages"`
	Page       int                 `json:"page" doc:"Current 1-indexed page number"`
	PageSize   int                 `json:"page_size" doc:"Maximum items per page"`
	TotalPages int                 `json:"total_pages" doc:"Total number of pages"`
}

// ListReverseProxyRoutesInput specifies filtering, sorting, and pagination parameters for proxy routes.
type ListReverseProxyRoutesInput struct {
	Search    string
	TargetID  string
	ServiceID string
	TLSMode   string
	Enabled   *bool
	TagID     string
	SortBy    string
	SortDir   string
	Page      int
	PageSize  int
}

// CreateReverseProxyRouteInput specifies fields for creating a Reverse Proxy Route.
type CreateReverseProxyRouteInput struct {
	Hostname         string
	ServiceID        *string
	UpstreamURL      string
	TargetID         *string
	TLSMode          string
	CustomDirectives string
	Enabled          *bool
	TagIDs           []string
	Notes            string
}

// UpdateReverseProxyRouteInput specifies partial fields for updating a Reverse Proxy Route.
// Passing an empty string for ServiceID or TargetID clears that reference.
type UpdateReverseProxyRouteInput struct {
	Hostname         *string
	ServiceID        *string
	UpstreamURL      *string
	TargetID         *string
	TLSMode          *string
	CustomDirectives *string
	Enabled          *bool
	TagIDs           *[]string
	Notes            *string
}

// CreateReverseProxyRoute validates hostname uniqueness per target, upstream linkage, and TLS mode, then persists the route.
func (s *Service) CreateReverseProxyRoute(ctx context.Context, input CreateReverseProxyRouteInput) (ReverseProxyRoute, error) {
	hostname, err := normalizeProxyHostname(input.Hostname)
	if err != nil {
		return ReverseProxyRoute{}, err
	}

	serviceID := cleanOptionalID(input.ServiceID)
	upstreamURL, err := s.validateProxyUpstream(ctx, serviceID, input.UpstreamURL)
	if err != nil {
		return ReverseProxyRoute{}, err
	}

	targetID, err := normalizeOptionalTargetID(input.TargetID)
	if err != nil {
		return ReverseProxyRoute{}, err
	}

	tlsModeStr := input.TLSMode
	if strings.TrimSpace(tlsModeStr) == "" {
		tlsModeStr = string(ProxyTLSModeAuto)
	}
	tlsMode, err := parseProxyTLSMode(tlsModeStr)
	if err != nil {
		return ReverseProxyRoute{}, err
	}

	customDirectives, err := validateCustomDirectives(input.CustomDirectives)
	if err != nil {
		return ReverseProxyRoute{}, err
	}

	enabled := true
	if input.Enabled != nil {
		enabled = *input.Enabled
	}

	tagIDs, err := s.validateTagIDs(ctx, input.TagIDs)
	if err != nil {
		return ReverseProxyRoute{}, err
	}

	now := s.now()
	created, err := s.repo.CreateReverseProxyRoute(ctx, db.ReverseProxyRouteRecord{
		ID:               uuid.NewString(),
		Hostname:         hostname,
		ServiceID:        serviceID,
		UpstreamURL:      upstreamURL,
		TargetID:         targetID,
		TLSMode:          string(tlsMode),
		CustomDirectives: customDirectives,
		Enabled:          enabled,
		Notes:            input.Notes,
		CreatedAt:        now,
		UpdatedAt:        now,
	}, tagIDs)
	if err != nil {
		if errors.Is(err, db.ErrConflict) {
			return ReverseProxyRoute{}, fmt.Errorf("%w: hostname %q is already assigned on %s", ErrConflict, hostname, formatTargetScope(targetID))
		}
		return ReverseProxyRoute{}, err
	}

	createdView, err := s.GetReverseProxyRoute(ctx, created.ID)
	if err != nil {
		return ReverseProxyRoute{}, err
	}
	if createdView.Enabled && createdView.TargetID != nil {
		s.notifyProxyRouteChange(ctx, createdView.TargetID, fmt.Sprintf("Created reverse proxy route %s", createdView.Hostname))
	}
	return createdView, nil
}

// GetReverseProxyRoute fetches a single Reverse Proxy Route enriched with dynamic upstream resolution and tags.
func (s *Service) GetReverseProxyRoute(ctx context.Context, id string) (ReverseProxyRoute, error) {
	rec, err := s.repo.GetReverseProxyRouteByID(ctx, id)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return ReverseProxyRoute{}, ErrNotFound
		}
		return ReverseProxyRoute{}, err
	}

	resolveCtx, err := s.loadProxyResolutionContext(ctx)
	if err != nil {
		return ReverseProxyRoute{}, err
	}
	tags, err := s.repo.ListTagsForEntity(ctx, entityTypeProxyRoute, rec.ID)
	if err != nil {
		return ReverseProxyRoute{}, err
	}

	return resolveReverseProxyRoute(rec, resolveCtx, toTags(tags)), nil
}

// ListReverseProxyRoutes queries filtered, sorted, paginated Reverse Proxy Routes with dynamic upstream resolution.
func (s *Service) ListReverseProxyRoutes(ctx context.Context, input ListReverseProxyRoutesInput) (ReverseProxyRouteListResult, error) {
	tlsMode := ""
	if strings.TrimSpace(input.TLSMode) != "" {
		parsed, err := parseProxyTLSMode(input.TLSMode)
		if err != nil {
			return ReverseProxyRouteListResult{}, err
		}
		tlsMode = string(parsed)
	}

	page, pageSize := normalizePagination(input.Page, input.PageSize)
	sortBy := strings.TrimSpace(strings.ToLower(input.SortBy))
	if sortBy == "" {
		sortBy = "hostname"
	}
	sortDir := normalizeSortDir(input.SortDir)

	pageRes, err := s.repo.ListReverseProxyRoutesPage(ctx, db.ReverseProxyRouteListFilter{
		Search:    strings.TrimSpace(input.Search),
		TargetID:  strings.TrimSpace(input.TargetID),
		ServiceID: strings.TrimSpace(input.ServiceID),
		TLSMode:   tlsMode,
		Enabled:   input.Enabled,
		TagID:     strings.TrimSpace(input.TagID),
		SortBy:    sortBy,
		SortDir:   sortDir,
		Page:      page,
		PageSize:  pageSize,
	})
	if err != nil {
		return ReverseProxyRouteListResult{}, err
	}

	resolveCtx, err := s.loadProxyResolutionContext(ctx)
	if err != nil {
		return ReverseProxyRouteListResult{}, err
	}
	tagsByRoute, err := s.repo.ListEntityTagsByType(ctx, entityTypeProxyRoute)
	if err != nil {
		return ReverseProxyRouteListResult{}, err
	}

	items := make([]ReverseProxyRoute, 0, len(pageRes.Items))
	for _, rec := range pageRes.Items {
		items = append(items, resolveReverseProxyRoute(rec, resolveCtx, toTags(tagsByRoute[rec.ID])))
	}

	return ReverseProxyRouteListResult{
		Items:      items,
		Total:      pageRes.Total,
		Page:       page,
		PageSize:   pageSize,
		TotalPages: computeTotalPages(pageRes.Total, pageSize),
	}, nil
}

// UpdateReverseProxyRoute validates partial updates and persists them.
func (s *Service) UpdateReverseProxyRoute(ctx context.Context, id string, input UpdateReverseProxyRouteInput) (ReverseProxyRoute, error) {
	existing, err := s.repo.GetReverseProxyRouteByID(ctx, id)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return ReverseProxyRoute{}, ErrNotFound
		}
		return ReverseProxyRoute{}, err
	}

	next := existing
	if input.Hostname != nil {
		hostname, hostErr := normalizeProxyHostname(*input.Hostname)
		if hostErr != nil {
			return ReverseProxyRoute{}, hostErr
		}
		next.Hostname = hostname
	}

	if input.ServiceID != nil {
		next.ServiceID = cleanOptionalID(input.ServiceID)
	}
	candidateUpstream := next.UpstreamURL
	if input.UpstreamURL != nil {
		candidateUpstream = *input.UpstreamURL
	}
	if input.ServiceID != nil || input.UpstreamURL != nil {
		upstreamURL, upErr := s.validateProxyUpstream(ctx, next.ServiceID, candidateUpstream)
		if upErr != nil {
			return ReverseProxyRoute{}, upErr
		}
		next.UpstreamURL = upstreamURL
	}

	if input.TargetID != nil {
		targetID, targetErr := normalizeOptionalTargetID(input.TargetID)
		if targetErr != nil {
			return ReverseProxyRoute{}, targetErr
		}
		next.TargetID = targetID
	}

	if input.TLSMode != nil {
		tlsMode, tlsErr := parseProxyTLSMode(*input.TLSMode)
		if tlsErr != nil {
			return ReverseProxyRoute{}, tlsErr
		}
		next.TLSMode = string(tlsMode)
	}

	if input.CustomDirectives != nil {
		directives, dirErr := validateCustomDirectives(*input.CustomDirectives)
		if dirErr != nil {
			return ReverseProxyRoute{}, dirErr
		}
		next.CustomDirectives = directives
	}

	if input.Enabled != nil {
		next.Enabled = *input.Enabled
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
			return ReverseProxyRoute{}, err
		}
	}

	next.UpdatedAt = s.now()
	if _, err := s.repo.UpdateReverseProxyRoute(ctx, next, tagIDs, replaceTags); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return ReverseProxyRoute{}, ErrNotFound
		}
		if errors.Is(err, db.ErrConflict) {
			return ReverseProxyRoute{}, fmt.Errorf("%w: hostname %q is already assigned on %s", ErrConflict, next.Hostname, formatTargetScope(next.TargetID))
		}
		return ReverseProxyRoute{}, err
	}

	updatedView, err := s.GetReverseProxyRoute(ctx, existing.ID)
	if err != nil {
		return ReverseProxyRoute{}, err
	}
	if existing.TargetID != nil && !equalOptionalString(existing.TargetID, next.TargetID) {
		s.notifyProxyRouteChange(ctx, existing.TargetID, fmt.Sprintf("Reassigned reverse proxy route %s away from target", existing.Hostname))
	}
	if next.TargetID != nil {
		s.notifyProxyRouteChange(ctx, next.TargetID, fmt.Sprintf("Updated reverse proxy route %s", updatedView.Hostname))
	}
	return updatedView, nil
}

// DeleteReverseProxyRoute removes a Reverse Proxy Route and its tag assignments.
func (s *Service) DeleteReverseProxyRoute(ctx context.Context, id string) error {
	existing, getErr := s.repo.GetReverseProxyRouteByID(ctx, id)
	deleted, err := s.repo.DeleteReverseProxyRoute(ctx, id)
	if err != nil {
		return err
	}
	if !deleted {
		return ErrNotFound
	}
	if getErr == nil && existing.TargetID != nil {
		s.notifyProxyRouteChange(ctx, existing.TargetID, fmt.Sprintf("Deleted reverse proxy route %s", existing.Hostname))
	}
	s.notifyEntityDeleted(ctx, EntityTypeProxyRoute, id)
	return nil
}

// ListReverseProxyRoutesForTarget returns all Reverse Proxy Routes assigned to targetID (or legacy targetName)
// with dynamically resolved upstreams from any linked services.
func (s *Service) ListReverseProxyRoutesForTarget(ctx context.Context, targetID, targetName string) ([]ReverseProxyRoute, error) {
	allRoutes, err := s.repo.ListAllReverseProxyRoutes(ctx)
	if err != nil {
		return nil, err
	}

	matched := make([]db.ReverseProxyRouteRecord, 0)
	for _, r := range allRoutes {
		if r.TargetID == nil {
			continue
		}
		tid := strings.TrimSpace(*r.TargetID)
		if tid == "" {
			continue
		}
		if tid == targetID || (targetName != "" && strings.EqualFold(tid, targetName)) {
			matched = append(matched, r)
		}
	}
	if len(matched) == 0 {
		return []ReverseProxyRoute{}, nil
	}

	resolveCtx, err := s.loadProxyResolutionContext(ctx)
	if err != nil {
		return nil, err
	}

	out := make([]ReverseProxyRoute, 0, len(matched))
	for _, r := range matched {
		out = append(out, resolveReverseProxyRoute(r, resolveCtx, nil))
	}
	return out, nil
}

type proxyResolutionContext struct {
	serviceByID  map[string]db.ServiceRecord
	nodeNameByID map[string]string
	allocByID    map[string]db.IPAllocationRecord
}

func (s *Service) loadProxyResolutionContext(ctx context.Context) (proxyResolutionContext, error) {
	allServices, err := s.repo.ListAllServices(ctx)
	if err != nil {
		return proxyResolutionContext{}, err
	}
	allNodes, err := s.repo.ListAllNodes(ctx)
	if err != nil {
		return proxyResolutionContext{}, err
	}
	allAllocs, err := s.repo.ListAllIPAllocations(ctx)
	if err != nil {
		return proxyResolutionContext{}, err
	}

	serviceByID := make(map[string]db.ServiceRecord, len(allServices))
	for _, svc := range allServices {
		serviceByID[svc.ID] = svc
	}
	nodeNameByID := make(map[string]string, len(allNodes))
	for _, n := range allNodes {
		nodeNameByID[n.ID] = n.Name
	}
	allocByID := make(map[string]db.IPAllocationRecord, len(allAllocs))
	for _, a := range allAllocs {
		allocByID[a.ID] = a
	}

	return proxyResolutionContext{
		serviceByID:  serviceByID,
		nodeNameByID: nodeNameByID,
		allocByID:    allocByID,
	}, nil
}

func resolveReverseProxyRoute(rec db.ReverseProxyRouteRecord, ctx proxyResolutionContext, tags []Tag) ReverseProxyRoute {
	out := ReverseProxyRoute{
		ID:               rec.ID,
		Hostname:         rec.Hostname,
		ServiceID:        rec.ServiceID,
		UpstreamURL:      rec.UpstreamURL,
		ResolvedUpstream: rec.UpstreamURL,
		TargetID:         rec.TargetID,
		TLSMode:          ProxyTLSMode(rec.TLSMode),
		CustomDirectives: rec.CustomDirectives,
		Enabled:          rec.Enabled,
		Tags:             tags,
		Notes:            rec.Notes,
		CreatedAt:        rec.CreatedAt,
		UpdatedAt:        rec.UpdatedAt,
	}

	if rec.ServiceID != nil {
		if svc, ok := ctx.serviceByID[*rec.ServiceID]; ok {
			nodeName := ctx.nodeNameByID[svc.NodeID]
			ipAddr := ""
			if svc.IPAllocationID != nil {
				if alloc, allocOK := ctx.allocByID[*svc.IPAllocationID]; allocOK {
					ipAddr = alloc.Address
				}
			}
			out.ServiceName = svc.Name
			out.ServiceNodeID = svc.NodeID
			out.ServiceNodeName = nodeName
			out.ServiceIPAddress = ipAddr
			out.ServicePort = svc.Port
			out.ServiceProtocol = svc.Protocol
			out.ResolvedUpstream = deriveServiceUpstreamURL(svc, nodeName, ipAddr)
		}
	}

	return out
}

func deriveServiceUpstreamURL(svc db.ServiceRecord, nodeName, ipAddr string) string {
	scheme := "http"
	if strings.EqualFold(svc.Protocol, string(ServiceProtocolHTTPS)) {
		scheme = "https"
	}

	if ipAddr != "" {
		host := ipAddr
		if addr, err := netip.ParseAddr(ipAddr); err == nil && addr.Is6() {
			host = "[" + addr.String() + "]"
		}
		if svc.Port != nil {
			return fmt.Sprintf("%s://%s:%d", scheme, host, *svc.Port)
		}
		return fmt.Sprintf("%s://%s", scheme, host)
	}

	if strings.HasPrefix(strings.ToLower(svc.URL), "http://") || strings.HasPrefix(strings.ToLower(svc.URL), "https://") {
		return svc.URL
	}

	if nodeName != "" {
		if svc.Port != nil {
			return fmt.Sprintf("%s://%s:%d", scheme, nodeName, *svc.Port)
		}
		return fmt.Sprintf("%s://%s", scheme, nodeName)
	}

	return ""
}

func (s *Service) listLinkedProxyRoutesForService(ctx context.Context, serviceID string) ([]LinkedProxyRoute, error) {
	routes, err := s.repo.ListReverseProxyRoutesByService(ctx, serviceID)
	if err != nil {
		return nil, err
	}
	if len(routes) == 0 {
		return []LinkedProxyRoute{}, nil
	}
	resolveCtx, err := s.loadProxyResolutionContext(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]LinkedProxyRoute, 0, len(routes))
	for _, r := range routes {
		resolved := resolveReverseProxyRoute(r, resolveCtx, nil)
		out = append(out, toLinkedProxyRoute(resolved))
	}
	return out, nil
}

func (s *Service) listLinkedProxyRoutesForIP(ctx context.Context, ipAllocationID string) ([]LinkedProxyRoute, error) {
	servicesOnIP, err := s.repo.ListServicesByIPAllocation(ctx, ipAllocationID)
	if err != nil {
		return nil, err
	}
	if len(servicesOnIP) == 0 {
		return []LinkedProxyRoute{}, nil
	}
	resolveCtx, err := s.loadProxyResolutionContext(ctx)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]struct{})
	out := make([]LinkedProxyRoute, 0)
	for _, svc := range servicesOnIP {
		routes, routeErr := s.repo.ListReverseProxyRoutesByService(ctx, svc.ID)
		if routeErr != nil {
			return nil, routeErr
		}
		for _, r := range routes {
			if _, exists := seen[r.ID]; exists {
				continue
			}
			seen[r.ID] = struct{}{}
			resolved := resolveReverseProxyRoute(r, resolveCtx, nil)
			out = append(out, toLinkedProxyRoute(resolved))
		}
	}
	return out, nil
}

func toLinkedProxyRoute(r ReverseProxyRoute) LinkedProxyRoute {
	return LinkedProxyRoute{
		ID:               r.ID,
		Hostname:         r.Hostname,
		ResolvedUpstream: r.ResolvedUpstream,
		TargetID:         r.TargetID,
		TLSMode:          r.TLSMode,
		Enabled:          r.Enabled,
		ServiceID:        r.ServiceID,
		ServiceName:      r.ServiceName,
	}
}

func (s *Service) validateProxyUpstream(ctx context.Context, serviceID *string, rawUpstreamURL string) (string, error) {
	trimmedURL := strings.TrimSpace(rawUpstreamURL)
	if serviceID != nil && trimmedURL != "" {
		return "", fmt.Errorf("%w: specify either service_id or upstream_url, not both", ErrValidation)
	}
	if serviceID == nil && trimmedURL == "" {
		return "", fmt.Errorf("%w: either service_id or upstream_url is required", ErrValidation)
	}

	if serviceID != nil {
		if _, err := s.repo.GetServiceByID(ctx, *serviceID); err != nil {
			if errors.Is(err, db.ErrNotFound) {
				return "", fmt.Errorf("%w: linked upstream service not found", ErrValidation)
			}
			return "", err
		}
		return "", nil
	}

	return validateExplicitUpstreamURL(trimmedURL)
}

func normalizeProxyHostname(raw string) (string, error) {
	trimmed := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(raw), "."))
	if trimmed == "" || len(trimmed) > 253 {
		return "", fmt.Errorf("%w: hostname must be between 1 and 253 characters", ErrValidation)
	}
	if strings.ContainsAny(trimmed, " \t\r\n/:@") {
		return "", fmt.Errorf("%w: hostname %q must be a bare domain name without scheme or path", ErrValidation, raw)
	}
	if !isValidDomainName(trimmed, true) {
		return "", fmt.Errorf("%w: invalid reverse proxy hostname %q", ErrValidation, raw)
	}
	return trimmed, nil
}

func validateExplicitUpstreamURL(raw string) (string, error) {
	if len(raw) > 2048 {
		return "", fmt.Errorf("%w: upstream_url must be 2048 characters or fewer", ErrValidation)
	}
	if strings.ContainsAny(raw, " \t\r\n") {
		return "", fmt.Errorf("%w: upstream_url cannot contain whitespace", ErrValidation)
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("%w: invalid upstream_url %q", ErrValidation, raw)
	}
	scheme := strings.ToLower(parsed.Scheme)
	if (scheme != "http" && scheme != "https") || parsed.Host == "" {
		return "", fmt.Errorf("%w: upstream_url must be a valid http:// or https:// URL", ErrValidation)
	}
	if portStr := parsed.Port(); portStr != "" {
		port, portErr := strconv.Atoi(portStr)
		if portErr != nil || port < 1 || port > 65535 {
			return "", fmt.Errorf("%w: upstream_url port %q is invalid", ErrValidation, portStr)
		}
	}
	return raw, nil
}

func parseProxyTLSMode(raw string) (ProxyTLSMode, error) {
	mode := ProxyTLSMode(strings.TrimSpace(strings.ToLower(raw)))
	if _, ok := validProxyTLSModes[mode]; !ok {
		return "", fmt.Errorf("%w: invalid tls_mode %q (must be auto, internal, off, or custom)", ErrValidation, raw)
	}
	return mode, nil
}

func validateCustomDirectives(raw string) (string, error) {
	if len(raw) > 16384 {
		return "", fmt.Errorf("%w: custom_directives must be 16384 characters or fewer", ErrValidation)
	}
	return raw, nil
}

func formatTargetScope(targetID *string) string {
	if targetID == nil || *targetID == "" {
		return "default target"
	}
	return fmt.Sprintf("target %q", *targetID)
}
