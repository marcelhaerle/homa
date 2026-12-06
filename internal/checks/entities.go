package checks

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"homa/internal/db"
)

// InventoryReader supplies read-only access to inventory Entities for Check enrichment,
// drift detection, and on-demand Check suggestions.
type InventoryReader interface {
	ListAllNodes(ctx context.Context) ([]db.NodeRecord, error)
	ListAllSubnets(ctx context.Context) ([]db.SubnetRecord, error)
	ListAllIPAllocations(ctx context.Context) ([]db.IPAllocationRecord, error)
	ListAllServices(ctx context.Context) ([]db.ServiceRecord, error)
	ListAllDNSZones(ctx context.Context) ([]db.DNSZoneRecord, error)
	ListAllDNSRecords(ctx context.Context) ([]db.DNSRecordRow, error)
	ListAllReverseProxyRoutes(ctx context.Context) ([]db.ReverseProxyRouteRecord, error)
}

// AutomationReader supplies read-only access to Automation Targets for Entity label resolution.
type AutomationReader interface {
	ListAllTargets(ctx context.Context) ([]db.AutomationTargetRecord, error)
}

type inventorySnapshot struct {
	nodes         []db.NodeRecord
	nodeByID      map[string]db.NodeRecord
	nodePrimaryIP map[string]string

	subnets    map[string]db.SubnetRecord
	allocByID  map[string]db.IPAllocationRecord
	services   []db.ServiceRecord
	serviceBy  map[string]db.ServiceRecord
	zones      map[string]db.DNSZoneRecord
	dnsRecords []db.DNSRecordRow
	dnsByID    map[string]db.DNSRecordRow
	routes     []db.ReverseProxyRouteRecord
	routeByID  map[string]db.ReverseProxyRouteRecord
	targets    map[string]db.AutomationTargetRecord
}

func (s *Service) loadInventorySnapshot(ctx context.Context) (*inventorySnapshot, error) {
	if s.inv == nil && s.auto == nil {
		return nil, nil
	}
	snap := &inventorySnapshot{
		nodeByID:      make(map[string]db.NodeRecord),
		nodePrimaryIP: make(map[string]string),
		subnets:       make(map[string]db.SubnetRecord),
		allocByID:     make(map[string]db.IPAllocationRecord),
		serviceBy:     make(map[string]db.ServiceRecord),
		zones:         make(map[string]db.DNSZoneRecord),
		dnsByID:       make(map[string]db.DNSRecordRow),
		routeByID:     make(map[string]db.ReverseProxyRouteRecord),
		targets:       make(map[string]db.AutomationTargetRecord),
	}

	if s.inv != nil {
		nodes, err := s.inv.ListAllNodes(ctx)
		if err != nil {
			return nil, fmt.Errorf("list nodes for checks: %w", err)
		}
		snap.nodes = nodes
		for _, n := range nodes {
			snap.nodeByID[n.ID] = n
		}

		subnets, err := s.inv.ListAllSubnets(ctx)
		if err != nil {
			return nil, fmt.Errorf("list subnets for checks: %w", err)
		}
		for _, sub := range subnets {
			snap.subnets[sub.ID] = sub
		}

		allocs, err := s.inv.ListAllIPAllocations(ctx)
		if err != nil {
			return nil, fmt.Errorf("list ip allocations for checks: %w", err)
		}
		allocsByNode := make(map[string][]db.IPAllocationRecord)
		for _, a := range allocs {
			snap.allocByID[a.ID] = a
			if a.NodeID != nil && strings.TrimSpace(*a.NodeID) != "" {
				allocsByNode[*a.NodeID] = append(allocsByNode[*a.NodeID], a)
			}
		}
		for nodeID, nodeAllocs := range allocsByNode {
			if ip := pickPrimaryIP(nodeAllocs); ip != "" {
				snap.nodePrimaryIP[nodeID] = ip
			}
		}

		services, err := s.inv.ListAllServices(ctx)
		if err != nil {
			return nil, fmt.Errorf("list services for checks: %w", err)
		}
		snap.services = services
		for _, svc := range services {
			snap.serviceBy[svc.ID] = svc
		}

		zones, err := s.inv.ListAllDNSZones(ctx)
		if err != nil {
			return nil, fmt.Errorf("list dns zones for checks: %w", err)
		}
		for _, z := range zones {
			snap.zones[z.ID] = z
		}

		dnsRecords, err := s.inv.ListAllDNSRecords(ctx)
		if err != nil {
			return nil, fmt.Errorf("list dns records for checks: %w", err)
		}
		snap.dnsRecords = dnsRecords
		for _, rec := range dnsRecords {
			snap.dnsByID[rec.ID] = rec
		}

		routes, err := s.inv.ListAllReverseProxyRoutes(ctx)
		if err != nil {
			return nil, fmt.Errorf("list proxy routes for checks: %w", err)
		}
		snap.routes = routes
		for _, r := range routes {
			snap.routeByID[r.ID] = r
		}
	}

	if s.auto != nil {
		targets, err := s.auto.ListAllTargets(ctx)
		if err != nil {
			return nil, fmt.Errorf("list automation targets for checks: %w", err)
		}
		for _, t := range targets {
			snap.targets[t.ID] = t
		}
	}

	return snap, nil
}

// HandleEntityDeleted unlinks any Checks tied to the deleted Entity and flags them as orphaned
// while keeping them enabled and running.
func (s *Service) HandleEntityDeleted(ctx context.Context, entityType, entityID string) {
	if s == nil || s.repo == nil {
		return
	}
	et := strings.ToLower(strings.TrimSpace(entityType))
	eid := strings.TrimSpace(entityID)
	if et == "" || eid == "" {
		return
	}
	if _, err := s.repo.OrphanChecksByEntity(ctx, et, eid, s.clock().UTC()); err != nil {
		slog.Warn("failed to orphan checks for deleted entity", "entity_type", et, "entity_id", eid, "error", err)
	}
	if err := s.repo.DeleteIgnoredCheckSuggestionsByEntity(ctx, et, eid); err != nil {
		slog.Warn("failed to delete ignored check suggestions for deleted entity", "entity_type", et, "entity_id", eid, "error", err)
	}
}

// GetEntityHealth returns the derived Health, linked Checks (with drift hints), and on-demand
// suggested Checks for a single Entity. Health never cascades between Entities.
func (s *Service) GetEntityHealth(ctx context.Context, rawEntityType, rawEntityID string) (EntityHealthSummary, error) {
	entityType, entityID, err := validateEntityLink(rawEntityType, rawEntityID)
	if err != nil {
		return EntityHealthSummary{}, err
	}
	if entityType == "" || entityID == "" {
		return EntityHealthSummary{}, fmt.Errorf("%w: entity_type and entity_id are required", ErrInvalidInput)
	}

	records, err := s.repo.ListChecksByEntity(ctx, entityType, entityID)
	if err != nil {
		return EntityHealthSummary{}, err
	}
	allRecords, err := s.repo.ListAllChecks(ctx)
	if err != nil {
		return EntityHealthSummary{}, err
	}
	allSecrets, err := s.repo.ListAllCheckSecrets(ctx)
	if err != nil {
		return EntityHealthSummary{}, err
	}
	secretsByCheckID := make(map[string][]db.CheckSecretRecord)
	for _, sec := range allSecrets {
		secretsByCheckID[sec.CheckID] = append(secretsByCheckID[sec.CheckID], sec)
	}

	snap, err := s.loadInventorySnapshot(ctx)
	if err != nil {
		return EntityHealthSummary{}, err
	}

	now := s.clock().UTC()
	linked := make([]Check, 0, len(records))
	for _, rec := range records {
		rec, err = s.reconcileExpiredSnooze(ctx, rec, now)
		if err != nil {
			return EntityHealthSummary{}, err
		}
		chk, err := mapCheckRecordAt(rec, now)
		if err != nil {
			return EntityHealthSummary{}, err
		}
		chk.HTTPAuth = buildHTTPAuthStatus(chk.Type, secretsByCheckID[chk.ID])
		enrichCheck(&chk, snap)
		linked = append(linked, chk)
	}

	allChecks := make([]Check, 0, len(allRecords))
	for _, rec := range allRecords {
		chk, mapErr := mapCheckRecordAt(rec, now)
		if mapErr == nil {
			allChecks = append(allChecks, chk)
		}
	}

	ignoredRecs, err := s.repo.ListIgnoredCheckSuggestionsByEntity(ctx, entityType, entityID)
	if err != nil {
		return EntityHealthSummary{}, err
	}
	ignoredSet := buildIgnoredSuggestionSet(ignoredRecs)

	summary := EntityHealthSummary{
		EntityType:  entityType,
		EntityID:    entityID,
		Health:      deriveEntityHealth(linked),
		TotalChecks: len(linked),
		Checks:      linked,
		Suggestions: computeSuggestions(snap, allChecks, ignoredSet, false, entityType, entityID),
	}
	for _, chk := range linked {
		switch chk.Health {
		case HealthPaused:
			summary.PausedChecks++
		case HealthHealthy:
			summary.EnabledChecks++
			summary.HealthyChecks++
		case HealthUnhealthy:
			summary.EnabledChecks++
			summary.UnhealthyChecks++
		default:
			summary.EnabledChecks++
			summary.UnknownChecks++
		}
	}
	return summary, nil
}

// DashboardSummary aggregates Check Health counts and currently Unhealthy Checks for the Home Dashboard.
func (s *Service) DashboardSummary(ctx context.Context) (DashboardChecksSummary, error) {
	records, err := s.repo.ListAllChecks(ctx)
	if err != nil {
		return DashboardChecksSummary{}, err
	}

	now := s.clock().UTC()
	summary := DashboardChecksSummary{
		Total:           len(records),
		UnhealthyChecks: []DashboardUnhealthyCheck{},
	}

	needSnapshot := false
	unhealthyRecs := make([]Check, 0)
	for _, rec := range records {
		rec, err = s.reconcileExpiredSnooze(ctx, rec, now)
		if err != nil {
			return DashboardChecksSummary{}, err
		}
		chk, mapErr := mapCheckRecordAt(rec, now)
		if mapErr != nil {
			continue
		}
		switch chk.Health {
		case HealthHealthy:
			summary.Healthy++
		case HealthUnhealthy:
			summary.Unhealthy++
			if chk.EntityType != "" && chk.EntityID != "" {
				needSnapshot = true
			}
			unhealthyRecs = append(unhealthyRecs, chk)
		case HealthPaused:
			summary.Paused++
		default:
			summary.Unknown++
		}
	}

	var snap *inventorySnapshot
	if needSnapshot {
		if loaded, snapErr := s.loadInventorySnapshot(ctx); snapErr == nil {
			snap = loaded
		}
	}

	for _, chk := range unhealthyRecs {
		if snap != nil {
			enrichCheck(&chk, snap)
		}
		summary.UnhealthyChecks = append(summary.UnhealthyChecks, DashboardUnhealthyCheck{
			ID:            chk.ID,
			Name:          chk.Name,
			Type:          chk.Type,
			Target:        chk.Target,
			EntityType:    chk.EntityType,
			EntityID:      chk.EntityID,
			EntityLabel:   chk.EntityLabel,
			LastCheckedAt: chk.LastRunAt,
			LastError:     chk.LastError,
		})
	}

	sort.Slice(summary.UnhealthyChecks, func(i, j int) bool {
		li := strings.ToLower(summary.UnhealthyChecks[i].Name)
		lj := strings.ToLower(summary.UnhealthyChecks[j].Name)
		if li != lj {
			return li < lj
		}
		return summary.UnhealthyChecks[i].ID < summary.UnhealthyChecks[j].ID
	})

	return summary, nil
}

// EntityHealthMap computes derived Entity Health for each requested Entity ID of the given type.
// Entities with no linked Checks map to HealthUnknown. Health never cascades between Entities.
func (s *Service) EntityHealthMap(ctx context.Context, rawEntityType string, entityIDs []string) (map[string]HealthState, error) {
	result := make(map[string]HealthState, len(entityIDs))
	if len(entityIDs) == 0 {
		return result, nil
	}
	entityType := strings.ToLower(strings.TrimSpace(rawEntityType))
	wanted := make(map[string]struct{}, len(entityIDs))
	for _, id := range entityIDs {
		trimmed := strings.TrimSpace(id)
		if trimmed != "" {
			wanted[trimmed] = struct{}{}
			result[trimmed] = HealthUnknown
		}
	}
	if len(wanted) == 0 || entityType == "" {
		return result, nil
	}

	records, err := s.repo.ListAllChecks(ctx)
	if err != nil {
		return nil, err
	}

	now := s.clock().UTC()
	byEntity := make(map[string][]Check)
	for _, rec := range records {
		if strings.ToLower(strings.TrimSpace(rec.EntityType)) != entityType {
			continue
		}
		eid := strings.TrimSpace(rec.EntityID)
		if eid == "" {
			continue
		}
		if _, ok := wanted[eid]; !ok {
			continue
		}
		rec, err = s.reconcileExpiredSnooze(ctx, rec, now)
		if err != nil {
			return nil, err
		}
		chk, mapErr := mapCheckRecordAt(rec, now)
		if mapErr != nil {
			continue
		}
		byEntity[eid] = append(byEntity[eid], chk)
	}

	for eid, linked := range byEntity {
		result[eid] = deriveEntityHealth(linked)
	}
	return result, nil
}

// ListSuggestions computes on-demand suggested Checks across the inventory (or filtered to one Entity),
// omitting any suggestion whose target is already covered by an existing Check.
// When ignored is false, Ignored Suggestions are excluded; when true, only Ignored Suggestions are returned.
func (s *Service) ListSuggestions(ctx context.Context, rawEntityType, rawEntityID string, ignored bool) (CheckSuggestionListResult, error) {
	entityType := strings.ToLower(strings.TrimSpace(rawEntityType))
	entityID := strings.TrimSpace(rawEntityID)
	if entityType != "" {
		if _, ok := allowedLinkedEntityTypes[entityType]; !ok {
			return CheckSuggestionListResult{}, fmt.Errorf("%w: unsupported entity_type %q", ErrInvalidInput, rawEntityType)
		}
	}
	if entityID != "" && entityType == "" {
		return CheckSuggestionListResult{}, fmt.Errorf("%w: entity_type is required when entity_id is provided", ErrInvalidInput)
	}

	allRecords, err := s.repo.ListAllChecks(ctx)
	if err != nil {
		return CheckSuggestionListResult{}, err
	}
	snap, err := s.loadInventorySnapshot(ctx)
	if err != nil {
		return CheckSuggestionListResult{}, err
	}
	var ignoredRecs []db.IgnoredCheckSuggestionRecord
	if entityType != "" && entityID != "" {
		ignoredRecs, err = s.repo.ListIgnoredCheckSuggestionsByEntity(ctx, entityType, entityID)
	} else {
		ignoredRecs, err = s.repo.ListIgnoredCheckSuggestions(ctx)
	}
	if err != nil {
		return CheckSuggestionListResult{}, err
	}
	now := s.clock().UTC()
	allChecks := make([]Check, 0, len(allRecords))
	for _, rec := range allRecords {
		chk, mapErr := mapCheckRecordAt(rec, now)
		if mapErr == nil {
			allChecks = append(allChecks, chk)
		}
	}

	ignoredSet := buildIgnoredSuggestionSet(ignoredRecs)
	items := computeSuggestions(snap, allChecks, ignoredSet, ignored, entityType, entityID)
	return CheckSuggestionListResult{
		Items: items,
		Total: len(items),
	}, nil
}

// IgnoreSuggestion permanently marks a Suggestion as ignored until restored (idempotent).
func (s *Service) IgnoreSuggestion(ctx context.Context, input SuggestionKeyInput) error {
	key, err := normalizeSuggestionKey(input)
	if err != nil {
		return err
	}
	return s.repo.InsertIgnoredCheckSuggestion(ctx, db.IgnoredCheckSuggestionRecord{
		EntityType:    key.entityType,
		EntityID:      key.entityID,
		CheckType:     string(key.checkType),
		Target:        key.target,
		DNSRecordType: key.dnsRecordType,
		CreatedAt:     s.clock().UTC(),
	})
}

// RestoreSuggestion removes an Ignored Suggestion record so it can appear in active lists again (idempotent).
func (s *Service) RestoreSuggestion(ctx context.Context, input SuggestionKeyInput) error {
	key, err := normalizeSuggestionKey(input)
	if err != nil {
		return err
	}
	return s.repo.DeleteIgnoredCheckSuggestion(ctx, key.entityType, key.entityID, string(key.checkType), key.target, key.dnsRecordType)
}

type suggestionKey struct {
	entityType    string
	entityID      string
	checkType     CheckType
	target        string
	dnsRecordType string
}

func makeSuggestionKey(entityType, entityID string, checkType CheckType, target, dnsRecordType string) suggestionKey {
	rt := ""
	if checkType == CheckTypeDNS {
		rt = strings.ToUpper(strings.TrimSpace(dnsRecordType))
	}
	return suggestionKey{
		entityType:    strings.ToLower(strings.TrimSpace(entityType)),
		entityID:      strings.TrimSpace(entityID),
		checkType:     checkType,
		target:        normalizeCheckTarget(checkType, target),
		dnsRecordType: rt,
	}
}

func normalizeSuggestionKey(in SuggestionKeyInput) (suggestionKey, error) {
	entityType, entityID, err := validateEntityLink(in.EntityType, in.EntityID)
	if err != nil {
		return suggestionKey{}, err
	}
	if entityType == "" || entityID == "" {
		return suggestionKey{}, fmt.Errorf("%w: entity_type and entity_id are required", ErrInvalidInput)
	}
	checkType, err := validateCheckType(in.Type)
	if err != nil {
		return suggestionKey{}, err
	}
	key := makeSuggestionKey(entityType, entityID, checkType, in.Target, in.DNSRecordType)
	if key.target == "" {
		return suggestionKey{}, fmt.Errorf("%w: target is required", ErrInvalidInput)
	}
	return key, nil
}

func buildIgnoredSuggestionSet(recs []db.IgnoredCheckSuggestionRecord) map[suggestionKey]struct{} {
	set := make(map[suggestionKey]struct{}, len(recs))
	for _, rec := range recs {
		key := makeSuggestionKey(rec.EntityType, rec.EntityID, CheckType(rec.CheckType), rec.Target, rec.DNSRecordType)
		set[key] = struct{}{}
	}
	return set
}

// deriveEntityHealth computes an Entity's Health as the worst of its enabled (non-paused) linked Checks:
//   - No linked Checks -> Unknown
//   - All linked Checks paused -> Paused
//   - Any enabled Check Unhealthy -> Unhealthy
//   - Else any enabled Check Healthy -> Healthy
//   - Else (all enabled Checks Unknown / none has run) -> Unknown
func deriveEntityHealth(linked []Check) HealthState {
	if len(linked) == 0 {
		return HealthUnknown
	}
	enabledCount := 0
	hasHealthy := false
	for _, chk := range linked {
		if chk.Health == HealthPaused {
			continue
		}
		enabledCount++
		switch chk.Health {
		case HealthUnhealthy:
			return HealthUnhealthy
		case HealthHealthy:
			hasHealthy = true
		}
	}
	if enabledCount == 0 {
		return HealthPaused
	}
	if hasHealthy {
		return HealthHealthy
	}
	return HealthUnknown
}

func enrichCheck(chk *Check, snap *inventorySnapshot) {
	if chk == nil || snap == nil || chk.EntityType == "" || chk.EntityID == "" {
		return
	}
	label, detailURL := snap.entityLabelAndURL(chk.EntityType, chk.EntityID)
	chk.EntityLabel = label
	chk.EntityDetailURL = detailURL

	expected, reason := snap.expectedTargetForCheck(chk.EntityType, chk.EntityID, chk.Type)
	if expected == "" {
		return
	}
	if normalizeCheckTarget(chk.Type, expected) != normalizeCheckTarget(chk.Type, chk.Target) {
		chk.Drift = &CheckDrift{
			ExpectedTarget: expected,
			Reason:         reason,
		}
	}
}

func (snap *inventorySnapshot) entityLabelAndURL(entityType, entityID string) (string, string) {
	switch entityType {
	case "node":
		if n, ok := snap.nodeByID[entityID]; ok {
			return n.Name, "/nodes/" + n.ID
		}
	case "subnet":
		if sub, ok := snap.subnets[entityID]; ok {
			label := strings.TrimSpace(sub.Name)
			if label == "" {
				label = sub.CIDR
			}
			return label, "/networks/" + sub.ID
		}
	case "ip":
		if a, ok := snap.allocByID[entityID]; ok {
			return a.Address, "/ip-allocations/" + a.ID
		}
	case "service":
		if svc, ok := snap.serviceBy[entityID]; ok {
			return svc.Name, "/services/" + svc.ID
		}
	case "dns_zone":
		if z, ok := snap.zones[entityID]; ok {
			return z.Name, "/dns/" + z.ID
		}
	case "dns_record":
		if rec, ok := snap.dnsByID[entityID]; ok {
			fqdn := formatRecordFQDN(rec.Name, snap.zones[rec.ZoneID].Name)
			return fmt.Sprintf("%s %s", strings.ToUpper(rec.RecordType), fqdn), "/dns/" + rec.ZoneID
		}
	case "proxy_route":
		if r, ok := snap.routeByID[entityID]; ok {
			return r.Hostname, "/proxy-routes"
		}
	case "automation_target":
		if t, ok := snap.targets[entityID]; ok {
			return t.Name, "/automation"
		}
	}
	return "", ""
}

func (snap *inventorySnapshot) expectedTargetForCheck(entityType, entityID string, checkType CheckType) (string, string) {
	switch entityType {
	case "node":
		if checkType == CheckTypeICMP {
			if ip := snap.nodePrimaryIP[entityID]; ip != "" {
				return ip, "Linked Node's primary IP changed"
			}
		}
	case "ip":
		if checkType == CheckTypeICMP {
			if alloc, ok := snap.allocByID[entityID]; ok && strings.TrimSpace(alloc.Address) != "" {
				return strings.TrimSpace(alloc.Address), "Linked IP Allocation address changed"
			}
		}
	case "service":
		svc, ok := snap.serviceBy[entityID]
		if !ok {
			return "", ""
		}
		if checkType == CheckTypeHTTP {
			rawURL := strings.TrimSpace(svc.URL)
			if isHTTPURL(rawURL) {
				return rawURL, "Linked Service's URL changed"
			}
		}
		if checkType == CheckTypeTCP {
			if target := snap.serviceTCPTarget(svc); target != "" {
				return target, "Linked Service's address or port changed"
			}
		}
	case "dns_record":
		if checkType == CheckTypeDNS {
			if rec, ok := snap.dnsByID[entityID]; ok {
				fqdn := formatRecordFQDN(rec.Name, snap.zones[rec.ZoneID].Name)
				if fqdn != "" {
					return fqdn, "Linked DNS Record's name changed"
				}
			}
		}
	case "proxy_route":
		route, ok := snap.routeByID[entityID]
		if !ok {
			return "", ""
		}
		hostname := strings.TrimSpace(route.Hostname)
		if hostname == "" {
			return "", ""
		}
		if checkType == CheckTypeHTTP {
			return "https://" + hostname, "Linked Proxy Route's hostname changed"
		}
		if checkType == CheckTypeTLS {
			return net.JoinHostPort(hostname, "443"), "Linked Proxy Route's hostname changed"
		}
	}
	return "", ""
}

func (snap *inventorySnapshot) serviceTCPTarget(svc db.ServiceRecord) string {
	if svc.Port == nil || *svc.Port <= 0 {
		return ""
	}
	if strings.EqualFold(strings.TrimSpace(svc.Protocol), "udp") {
		return ""
	}
	ip := ""
	if svc.IPAllocationID != nil && strings.TrimSpace(*svc.IPAllocationID) != "" {
		if alloc, ok := snap.allocByID[*svc.IPAllocationID]; ok {
			ip = strings.TrimSpace(alloc.Address)
		}
	}
	if ip == "" {
		ip = snap.nodePrimaryIP[svc.NodeID]
	}
	if ip == "" {
		return ""
	}
	return net.JoinHostPort(ip, strconv.Itoa(*svc.Port))
}

func computeSuggestions(snap *inventorySnapshot, existing []Check, ignoredKeys map[suggestionKey]struct{}, onlyIgnored bool, filterEntityType, filterEntityID string) []CheckSuggestion {
	if snap == nil {
		return []CheckSuggestion{}
	}

	covered := make(map[string]struct{}, len(existing))
	for _, chk := range existing {
		key := coverageKey(chk.Type, chk.Target, chk.DNSRecordType)
		covered[key] = struct{}{}
	}

	out := make([]CheckSuggestion, 0)
	addIfUncovered := func(sug CheckSuggestion) {
		if filterEntityType != "" && sug.EntityType != filterEntityType {
			return
		}
		if filterEntityID != "" && sug.EntityID != filterEntityID {
			return
		}
		if _, exists := covered[coverageKey(sug.Type, sug.Target, sug.DNSRecordType)]; exists {
			return
		}
		_, isIgnored := ignoredKeys[makeSuggestionKey(sug.EntityType, sug.EntityID, sug.Type, sug.Target, sug.DNSRecordType)]
		if onlyIgnored != isIgnored {
			return
		}
		out = append(out, sug)
	}

	// 1. Node -> ICMP to primary IP.
	if filterEntityType == "" || filterEntityType == "node" {
		for _, node := range snap.nodes {
			if filterEntityID != "" && node.ID != filterEntityID {
				continue
			}
			ip := snap.nodePrimaryIP[node.ID]
			if ip == "" {
				continue
			}
			addIfUncovered(CheckSuggestion{
				EntityType:  "node",
				EntityID:    node.ID,
				EntityLabel: node.Name,
				Name:        fmt.Sprintf("%s ICMP", node.Name),
				Type:        CheckTypeICMP,
				Target:      ip,
				Conditions: []Condition{
					{Field: "reachable", Operator: "eq", Value: "true"},
				},
				Reason: "ICMP ping to Node primary IP",
			})
		}
	}

	// 2. Service -> HTTP 2xx if URL set; else TCP if TCP port + IP available.
	if filterEntityType == "" || filterEntityType == "service" {
		for _, svc := range snap.services {
			if filterEntityID != "" && svc.ID != filterEntityID {
				continue
			}
			rawURL := strings.TrimSpace(svc.URL)
			if isHTTPURL(rawURL) {
				addIfUncovered(CheckSuggestion{
					EntityType:  "service",
					EntityID:    svc.ID,
					EntityLabel: svc.Name,
					Name:        fmt.Sprintf("%s HTTP", svc.Name),
					Type:        CheckTypeHTTP,
					Target:      rawURL,
					HTTPMethod:  "GET",
					Conditions: []Condition{
						{Field: "status", Operator: "eq", Value: "2xx"},
					},
					Reason: "HTTP 2xx check for Service URL",
				})
				continue
			}
			if target := snap.serviceTCPTarget(svc); target != "" {
				addIfUncovered(CheckSuggestion{
					EntityType:  "service",
					EntityID:    svc.ID,
					EntityLabel: svc.Name,
					Name:        fmt.Sprintf("%s TCP", svc.Name),
					Type:        CheckTypeTCP,
					Target:      target,
					Conditions: []Condition{
						{Field: "connected", Operator: "eq", Value: "true"},
					},
					Reason: "TCP port check for Service",
				})
			}
		}
	}

	// 3. DNS Record (A, AAAA, CNAME) -> DNS query expecting its value.
	if filterEntityType == "" || filterEntityType == "dns_record" {
		for _, rec := range snap.dnsRecords {
			if filterEntityID != "" && rec.ID != filterEntityID {
				continue
			}
			recType := strings.ToUpper(strings.TrimSpace(rec.RecordType))
			if recType != "A" && recType != "AAAA" && recType != "CNAME" {
				continue
			}
			zone := snap.zones[rec.ZoneID]
			fqdn := formatRecordFQDN(rec.Name, zone.Name)
			expectedVal := strings.TrimSpace(rec.Value)
			if rec.IPAllocationID != nil && strings.TrimSpace(*rec.IPAllocationID) != "" {
				if alloc, ok := snap.allocByID[*rec.IPAllocationID]; ok && strings.TrimSpace(alloc.Address) != "" {
					expectedVal = strings.TrimSpace(alloc.Address)
				}
			}
			if fqdn == "" || expectedVal == "" {
				continue
			}
			addIfUncovered(CheckSuggestion{
				EntityType:    "dns_record",
				EntityID:      rec.ID,
				EntityLabel:   fmt.Sprintf("%s %s", recType, fqdn),
				Name:          fmt.Sprintf("%s (%s)", fqdn, recType),
				Type:          CheckTypeDNS,
				Target:        fqdn,
				DNSRecordType: recType,
				Conditions: []Condition{
					{Field: "answer", Operator: "eq", Value: expectedVal},
				},
				Reason: fmt.Sprintf("DNS %s query expecting %s", recType, expectedVal),
			})
		}
	}

	// 4. Proxy Route -> HTTPS 2xx + TLS certificate expiry >= 14 days.
	if filterEntityType == "" || filterEntityType == "proxy_route" {
		for _, route := range snap.routes {
			if filterEntityID != "" && route.ID != filterEntityID {
				continue
			}
			hostname := strings.TrimSpace(route.Hostname)
			if hostname == "" {
				continue
			}
			addIfUncovered(CheckSuggestion{
				EntityType:  "proxy_route",
				EntityID:    route.ID,
				EntityLabel: hostname,
				Name:        fmt.Sprintf("%s HTTPS", hostname),
				Type:        CheckTypeHTTP,
				Target:      "https://" + hostname,
				HTTPMethod:  "GET",
				Conditions: []Condition{
					{Field: "status", Operator: "eq", Value: "2xx"},
				},
				Reason: "HTTPS 2xx check for Proxy Route",
			})
			addIfUncovered(CheckSuggestion{
				EntityType:  "proxy_route",
				EntityID:    route.ID,
				EntityLabel: hostname,
				Name:        fmt.Sprintf("%s TLS", hostname),
				Type:        CheckTypeTLS,
				Target:      net.JoinHostPort(hostname, "443"),
				Conditions: []Condition{
					{Field: "cert_days_remaining", Operator: "gte", Value: "14"},
				},
				Reason: "TLS certificate expiry check (14 days)",
			})
		}
	}

	// 5. DNS Zone -> none (explicitly produces zero suggestions).

	sort.Slice(out, func(i, j int) bool {
		if out[i].EntityType != out[j].EntityType {
			return out[i].EntityType < out[j].EntityType
		}
		li, lj := strings.ToLower(out[i].EntityLabel), strings.ToLower(out[j].EntityLabel)
		if li != lj {
			return li < lj
		}
		if out[i].Type != out[j].Type {
			return out[i].Type < out[j].Type
		}
		return strings.ToLower(out[i].Target) < strings.ToLower(out[j].Target)
	})
	return out
}

func pickPrimaryIP(allocs []db.IPAllocationRecord) string {
	if len(allocs) == 0 {
		return ""
	}
	sorted := make([]db.IPAllocationRecord, len(allocs))
	copy(sorted, allocs)
	sort.Slice(sorted, func(i, j int) bool {
		pi, pj := ipStatusPriority(sorted[i].Status), ipStatusPriority(sorted[j].Status)
		if pi != pj {
			return pi < pj
		}
		v4i, v4j := !strings.Contains(sorted[i].Address, ":"), !strings.Contains(sorted[j].Address, ":")
		if v4i != v4j {
			return v4i
		}
		if sorted[i].AddressSort != sorted[j].AddressSort {
			return sorted[i].AddressSort < sorted[j].AddressSort
		}
		return sorted[i].Address < sorted[j].Address
	})
	return strings.TrimSpace(sorted[0].Address)
}

func ipStatusPriority(status string) int {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "allocated", "active":
		return 0
	case "reserved":
		return 1
	default:
		return 2
	}
}

func formatRecordFQDN(name, zoneName string) string {
	n := strings.TrimSpace(name)
	z := strings.TrimSpace(zoneName)
	if n == "" || n == "@" {
		return z
	}
	if z == "" {
		return n
	}
	return n + "." + z
}

func isHTTPURL(raw string) bool {
	if raw == "" {
		return false
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return false
	}
	scheme := strings.ToLower(parsed.Scheme)
	return scheme == "http" || scheme == "https"
}

func coverageKey(checkType CheckType, target, dnsRecordType string) string {
	normTarget := normalizeCheckTarget(checkType, target)
	if checkType == CheckTypeDNS {
		rt := strings.ToUpper(strings.TrimSpace(dnsRecordType))
		if rt == "" {
			rt = "A"
		}
		return fmt.Sprintf("%s|%s|%s", checkType, rt, normTarget)
	}
	return fmt.Sprintf("%s|%s", checkType, normTarget)
}

func normalizeCheckTarget(checkType CheckType, raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if checkType == CheckTypeHTTP {
		parsed, err := url.Parse(trimmed)
		if err == nil && parsed.Host != "" {
			parsed.Scheme = strings.ToLower(parsed.Scheme)
			parsed.Host = strings.ToLower(parsed.Host)
			if parsed.Path == "/" {
				parsed.Path = ""
			}
			return parsed.String()
		}
	}
	if checkType == CheckTypeDNS {
		return strings.ToLower(strings.TrimSuffix(trimmed, "."))
	}
	return strings.ToLower(trimmed)
}
