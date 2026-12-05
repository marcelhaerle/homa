package inventory

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"homa/internal/db"
)

// DNSRecordType enumerates supported DNS resource record types.
type DNSRecordType string

// Supported DNSRecordType values.
const (
	DNSRecordTypeA     DNSRecordType = "A"
	DNSRecordTypeAAAA  DNSRecordType = "AAAA"
	DNSRecordTypeCNAME DNSRecordType = "CNAME"
	DNSRecordTypeTXT   DNSRecordType = "TXT"
	DNSRecordTypeSRV   DNSRecordType = "SRV"
	DNSRecordTypeMX    DNSRecordType = "MX"
	DNSRecordTypePTR   DNSRecordType = "PTR"
	DNSRecordTypeCAA   DNSRecordType = "CAA"
	DNSRecordTypeNS    DNSRecordType = "NS"
)

const (
	defaultDNSZoneTTL = 300
	minDNSTTL         = 1
	maxDNSTTL         = 2147483647
)

var validDNSRecordTypes = map[DNSRecordType]struct{}{
	DNSRecordTypeA:     {},
	DNSRecordTypeAAAA:  {},
	DNSRecordTypeCNAME: {},
	DNSRecordTypeTXT:   {},
	DNSRecordTypeSRV:   {},
	DNSRecordTypeMX:    {},
	DNSRecordTypePTR:   {},
	DNSRecordTypeCAA:   {},
	DNSRecordTypeNS:    {},
}

// DNSZone represents an authoritative DNS zone managed in Homa's desired state.
type DNSZone struct {
	ID                  string    `json:"id" doc:"Unique DNS zone identifier"`
	Name                string    `json:"name" doc:"Normalized DNS zone name (e.g. homelab.local)"`
	DefaultTTL          int       `json:"default_ttl" doc:"Default TTL in seconds inherited by records without an explicit TTL"`
	TargetID            *string   `json:"target_id,omitempty" doc:"Optional assigned DNS automation target identifier"`
	RecordCount         int       `json:"record_count" doc:"Total number of DNS records in this zone"`
	ImpactedRecordCount int       `json:"impacted_record_count" doc:"Number of linked DNS records whose underlying IP changed"`
	Tags                []Tag     `json:"tags" doc:"Shared tags assigned to this DNS zone"`
	Notes               string    `json:"notes" doc:"Markdown documentation notes"`
	CreatedAt           time.Time `json:"created_at" doc:"UTC creation timestamp"`
	UpdatedAt           time.Time `json:"updated_at" doc:"UTC last-updated timestamp"`
}

// DNSZoneListResult holds a paginated page of DNS zones plus total counts.
type DNSZoneListResult struct {
	Items      []DNSZone `json:"items" doc:"DNS zones matching the active filters for the requested page"`
	Total      int       `json:"total" doc:"Total number of matching DNS zones across all pages"`
	Page       int       `json:"page" doc:"Current 1-indexed page number"`
	PageSize   int       `json:"page_size" doc:"Maximum items per page"`
	TotalPages int       `json:"total_pages" doc:"Total number of pages"`
}

// ListDNSZonesInput specifies filtering, sorting, and pagination parameters for DNS zones.
type ListDNSZonesInput struct {
	Search   string
	TargetID string
	TagID    string
	SortBy   string
	SortDir  string
	Page     int
	PageSize int
}

// CreateDNSZoneInput specifies fields for creating a DNS zone.
type CreateDNSZoneInput struct {
	Name       string
	DefaultTTL *int
	TargetID   *string
	TagIDs     []string
	Notes      string
}

// UpdateDNSZoneInput specifies partial fields for updating a DNS zone.
// Passing an empty string for TargetID clears the target assignment.
type UpdateDNSZoneInput struct {
	Name       *string
	DefaultTTL *int
	TargetID   *string
	TagIDs     *[]string
	Notes      *string
}

// DNSRecord represents a DNS record with optional dynamic resolution from an IP Allocation or Service.
type DNSRecord struct {
	ID                string        `json:"id" doc:"Unique DNS record identifier"`
	ZoneID            string        `json:"zone_id" doc:"Parent DNS zone identifier"`
	ZoneName          string        `json:"zone_name" doc:"Parent DNS zone name"`
	RecordType        DNSRecordType `json:"record_type" doc:"DNS resource record type (A, AAAA, CNAME, TXT, SRV, MX, PTR, CAA, NS)"`
	Name              string        `json:"name" doc:"Relative record name within the zone (@ for zone apex)"`
	FQDN              string        `json:"fqdn" doc:"Fully qualified domain name derived from record name and zone"`
	Value             string        `json:"value,omitempty" doc:"Static record value when not linked to an IP allocation or service"`
	ResolvedValue     string        `json:"resolved_value" doc:"Desired record value resolved dynamically from linked asset or static value"`
	LastResolvedValue string        `json:"last_resolved_value,omitempty" doc:"Previously acknowledged resolved value for linked records"`
	IPChanged         bool          `json:"ip_changed" doc:"True when a linked IP allocation or service changed IP since last acknowledgment"`
	ResolutionWarning string        `json:"resolution_warning,omitempty" doc:"Human-readable description of an IP change or broken dynamic link"`
	IPAllocationID    *string       `json:"ip_allocation_id,omitempty" doc:"Optional dynamically linked IP Allocation ID"`
	IPAddress         string        `json:"ip_address,omitempty" doc:"Current canonical IP address resolved from linked asset"`
	SubnetID          string        `json:"subnet_id,omitempty" doc:"Subnet ID of the resolved IP allocation, if any"`
	SubnetName        string        `json:"subnet_name,omitempty" doc:"Subnet name of the resolved IP allocation, if any"`
	ServiceID         *string       `json:"service_id,omitempty" doc:"Optional dynamically linked Service ID"`
	ServiceName       string        `json:"service_name,omitempty" doc:"Display name of the linked Service, if any"`
	TTL               *int          `json:"ttl,omitempty" doc:"Optional per-record TTL override in seconds"`
	EffectiveTTL      int           `json:"effective_ttl" doc:"Effective TTL in seconds (record TTL or parent zone default TTL)"`
	Managed           bool          `json:"managed" doc:"Whether Homa owns and reconciles this record against automation targets"`
	Notes             string        `json:"notes" doc:"Optional operational notes"`
	CreatedAt         time.Time     `json:"created_at" doc:"UTC creation timestamp"`
	UpdatedAt         time.Time     `json:"updated_at" doc:"UTC last-updated timestamp"`
}

// DNSLinkSource identifies how a DNS record is dynamically linked to an inventory entity.
type DNSLinkSource string

// Supported DNSLinkSource values.
const (
	DNSLinkSourceIPAllocation DNSLinkSource = "ip_allocation"
	DNSLinkSourceService      DNSLinkSource = "service"
)

// LinkedDNSRecord is a compact summary of a DNS record displayed on IP Allocation and Service detail pages.
type LinkedDNSRecord struct {
	ID                string        `json:"id" doc:"Unique DNS record identifier"`
	ZoneID            string        `json:"zone_id" doc:"Parent DNS zone identifier"`
	ZoneName          string        `json:"zone_name" doc:"Parent DNS zone name"`
	RecordType        DNSRecordType `json:"record_type" doc:"DNS record type"`
	Name              string        `json:"name" doc:"Relative record name"`
	FQDN              string        `json:"fqdn" doc:"Fully qualified domain name"`
	ResolvedValue     string        `json:"resolved_value" doc:"Current dynamically resolved desired value"`
	LastResolvedValue string        `json:"last_resolved_value,omitempty" doc:"Last acknowledged value"`
	IPChanged         bool          `json:"ip_changed" doc:"Whether the underlying IP changed since acknowledgment"`
	ResolutionWarning string        `json:"resolution_warning,omitempty" doc:"Warning details if impacted or unresolved"`
	LinkSource        DNSLinkSource `json:"link_source" doc:"How this record links to the parent entity (ip_allocation or service)"`
	Managed           bool          `json:"managed" doc:"Managed ownership flag"`
}

// DNSRecordListResult holds a paginated page of DNS records plus total counts.
type DNSRecordListResult struct {
	Items      []DNSRecord `json:"items" doc:"DNS records matching the active filters for the requested page"`
	Total      int         `json:"total" doc:"Total number of matching DNS records across all pages"`
	Page       int         `json:"page" doc:"Current 1-indexed page number"`
	PageSize   int         `json:"page_size" doc:"Maximum items per page"`
	TotalPages int         `json:"total_pages" doc:"Total number of pages"`
}

// ListDNSRecordsInput specifies filtering, sorting, and pagination parameters for DNS records.
type ListDNSRecordsInput struct {
	ZoneID         string
	RecordType     string
	IPAllocationID string
	ServiceID      string
	Managed        *bool
	IPChanged      *bool
	Search         string
	SortBy         string
	SortDir        string
	Page           int
	PageSize       int
}

// CreateDNSRecordInput specifies fields for creating a DNS record.
type CreateDNSRecordInput struct {
	ZoneID         string
	RecordType     string
	Name           string
	Value          string
	IPAllocationID *string
	ServiceID      *string
	TTL            *int
	Managed        *bool
	Notes          string
}

// UpdateDNSRecordInput specifies partial fields for updating a DNS record.
// Setting TTL to 0 clears the override (inherits zone default). Empty string on IPAllocationID/ServiceID clears that link.
type UpdateDNSRecordInput struct {
	RecordType     *string
	Name           *string
	Value          *string
	IPAllocationID *string
	ServiceID      *string
	TTL            *int
	Managed        *bool
	Notes          *string
}

// CreateDNSZone validates and persists a new DNS zone.
func (s *Service) CreateDNSZone(ctx context.Context, input CreateDNSZoneInput) (DNSZone, error) {
	name, err := normalizeZoneName(input.Name)
	if err != nil {
		return DNSZone{}, err
	}

	defaultTTL := defaultDNSZoneTTL
	if input.DefaultTTL != nil {
		validatedTTL, ttlErr := validateDNSTTL(*input.DefaultTTL, "default_ttl")
		if ttlErr != nil {
			return DNSZone{}, ttlErr
		}
		defaultTTL = validatedTTL
	}

	targetID, err := normalizeOptionalTargetID(input.TargetID)
	if err != nil {
		return DNSZone{}, err
	}

	tagIDs, err := s.validateTagIDs(ctx, input.TagIDs)
	if err != nil {
		return DNSZone{}, err
	}

	now := s.now()
	created, err := s.repo.CreateDNSZone(ctx, db.DNSZoneRecord{
		ID:         uuid.NewString(),
		Name:       name,
		DefaultTTL: defaultTTL,
		TargetID:   targetID,
		Notes:      input.Notes,
		CreatedAt:  now,
		UpdatedAt:  now,
	}, tagIDs)
	if err != nil {
		if errors.Is(err, db.ErrConflict) {
			return DNSZone{}, fmt.Errorf("%w: DNS zone %q already exists", ErrConflict, name)
		}
		return DNSZone{}, err
	}

	return s.GetDNSZone(ctx, created.ID)
}

// GetDNSZone returns a single DNS zone with live record counts, impacted record count, and tags.
func (s *Service) GetDNSZone(ctx context.Context, id string) (DNSZone, error) {
	rec, err := s.repo.GetDNSZoneByID(ctx, id)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return DNSZone{}, ErrNotFound
		}
		return DNSZone{}, err
	}

	tags, err := s.repo.ListTagsForEntity(ctx, entityTypeDNSZone, rec.ID)
	if err != nil {
		return DNSZone{}, err
	}

	records, err := s.repo.ListDNSRecordsByZone(ctx, rec.ID)
	if err != nil {
		return DNSZone{}, err
	}

	resolveCtx, err := s.loadDNSResolutionContext(ctx)
	if err != nil {
		return DNSZone{}, err
	}

	impacted := 0
	for _, r := range records {
		resolved := resolveDNSRecord(r, rec, resolveCtx)
		if resolved.IPChanged {
			impacted++
		}
	}

	return buildDNSZone(rec, len(records), impacted, toTags(tags)), nil
}

// ListDNSZones returns filtered, sorted, paginated DNS zones enriched with record counts and tags.
func (s *Service) ListDNSZones(ctx context.Context, input ListDNSZonesInput) (DNSZoneListResult, error) {
	page, pageSize := normalizePagination(input.Page, input.PageSize)
	sortBy := strings.TrimSpace(strings.ToLower(input.SortBy))
	if sortBy == "" {
		sortBy = "name"
	}
	sortDir := normalizeSortDir(input.SortDir)

	pageRes, err := s.repo.ListDNSZonesPage(ctx, db.DNSZoneListFilter{
		Search:   strings.TrimSpace(input.Search),
		TargetID: strings.TrimSpace(input.TargetID),
		TagID:    strings.TrimSpace(input.TagID),
		SortBy:   sortBy,
		SortDir:  sortDir,
		Page:     page,
		PageSize: pageSize,
	})
	if err != nil {
		return DNSZoneListResult{}, err
	}

	allRecords, err := s.repo.ListAllDNSRecords(ctx)
	if err != nil {
		return DNSZoneListResult{}, err
	}
	resolveCtx, err := s.loadDNSResolutionContext(ctx)
	if err != nil {
		return DNSZoneListResult{}, err
	}
	tagsByZone, err := s.repo.ListEntityTagsByType(ctx, entityTypeDNSZone)
	if err != nil {
		return DNSZoneListResult{}, err
	}

	zoneByID := make(map[string]db.DNSZoneRecord, len(pageRes.Items))
	for _, z := range pageRes.Items {
		zoneByID[z.ID] = z
	}
	recordCounts := make(map[string]int, len(pageRes.Items))
	impactedCounts := make(map[string]int, len(pageRes.Items))
	for _, r := range allRecords {
		z, ok := zoneByID[r.ZoneID]
		if !ok {
			continue
		}
		recordCounts[r.ZoneID]++
		if resolveDNSRecord(r, z, resolveCtx).IPChanged {
			impactedCounts[r.ZoneID]++
		}
	}

	items := make([]DNSZone, 0, len(pageRes.Items))
	for _, rec := range pageRes.Items {
		items = append(items, buildDNSZone(rec, recordCounts[rec.ID], impactedCounts[rec.ID], toTags(tagsByZone[rec.ID])))
	}

	return DNSZoneListResult{
		Items:      items,
		Total:      pageRes.Total,
		Page:       page,
		PageSize:   pageSize,
		TotalPages: computeTotalPages(pageRes.Total, pageSize),
	}, nil
}

// UpdateDNSZone validates partial updates to a DNS zone and persists them.
func (s *Service) UpdateDNSZone(ctx context.Context, id string, input UpdateDNSZoneInput) (DNSZone, error) {
	existing, err := s.repo.GetDNSZoneByID(ctx, id)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return DNSZone{}, ErrNotFound
		}
		return DNSZone{}, err
	}

	next := existing
	if input.Name != nil {
		name, nameErr := normalizeZoneName(*input.Name)
		if nameErr != nil {
			return DNSZone{}, nameErr
		}
		next.Name = name
	}
	if input.DefaultTTL != nil {
		ttl, ttlErr := validateDNSTTL(*input.DefaultTTL, "default_ttl")
		if ttlErr != nil {
			return DNSZone{}, ttlErr
		}
		next.DefaultTTL = ttl
	}
	if input.TargetID != nil {
		targetID, targetErr := normalizeOptionalTargetID(input.TargetID)
		if targetErr != nil {
			return DNSZone{}, targetErr
		}
		next.TargetID = targetID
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
			return DNSZone{}, err
		}
	}

	next.UpdatedAt = s.now()
	if _, err := s.repo.UpdateDNSZone(ctx, next, tagIDs, replaceTags); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return DNSZone{}, ErrNotFound
		}
		if errors.Is(err, db.ErrConflict) {
			return DNSZone{}, fmt.Errorf("%w: DNS zone %q already exists", ErrConflict, next.Name)
		}
		return DNSZone{}, err
	}

	if existing.TargetID != nil && !equalOptionalString(next.TargetID, existing.TargetID) {
		s.notifyDNSChange(ctx, existing.TargetID, fmt.Sprintf("DNS zone %s unassigned from target", existing.Name))
	}
	if next.TargetID != nil && (next.Name != existing.Name || next.DefaultTTL != existing.DefaultTTL || !equalOptionalString(next.TargetID, existing.TargetID)) {
		s.notifyDNSChange(ctx, next.TargetID, fmt.Sprintf("DNS zone %s updated", next.Name))
	}

	return s.GetDNSZone(ctx, existing.ID)
}

// DeleteDNSZone removes a DNS zone, its cascaded DNS records, and its tag assignments.
func (s *Service) DeleteDNSZone(ctx context.Context, id string) error {
	existing, getErr := s.repo.GetDNSZoneByID(ctx, id)
	var cascadedRecords []db.DNSRecordRow
	if s.entityDeleteHook != nil {
		cascadedRecords, _ = s.repo.ListDNSRecordsByZone(ctx, id)
	}
	deleted, err := s.repo.DeleteDNSZone(ctx, id)
	if err != nil {
		return err
	}
	if !deleted {
		return ErrNotFound
	}
	if getErr == nil && existing.TargetID != nil {
		s.notifyDNSChange(ctx, existing.TargetID, fmt.Sprintf("Deleted DNS zone %s", existing.Name))
	}
	s.notifyEntityDeleted(ctx, EntityTypeDNSZone, id)
	for _, rec := range cascadedRecords {
		s.notifyEntityDeleted(ctx, EntityTypeDNSRecord, rec.ID)
	}
	return nil
}

// CreateDNSRecord validates record syntax or dynamic asset link integrity and persists a DNS record.
func (s *Service) CreateDNSRecord(ctx context.Context, input CreateDNSRecordInput) (DNSRecord, error) {
	zoneID := strings.TrimSpace(input.ZoneID)
	if zoneID == "" {
		return DNSRecord{}, fmt.Errorf("%w: zone_id is required", ErrValidation)
	}
	zone, err := s.repo.GetDNSZoneByID(ctx, zoneID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return DNSRecord{}, fmt.Errorf("%w: DNS zone not found", ErrValidation)
		}
		return DNSRecord{}, err
	}

	recordType, err := parseDNSRecordType(input.RecordType)
	if err != nil {
		return DNSRecord{}, err
	}

	name, err := normalizeDNSRecordName(input.Name, zone.Name)
	if err != nil {
		return DNSRecord{}, err
	}

	ipAllocID := cleanOptionalID(input.IPAllocationID)
	serviceID := cleanOptionalID(input.ServiceID)

	staticValue, lastResolved, effectiveValue, err := s.validateDNSRecordTarget(ctx, recordType, input.Value, ipAllocID, serviceID)
	if err != nil {
		return DNSRecord{}, err
	}

	var ttl *int
	if input.TTL != nil {
		v, ttlErr := validateDNSTTL(*input.TTL, "ttl")
		if ttlErr != nil {
			return DNSRecord{}, ttlErr
		}
		ttl = &v
	}

	managed := true
	if input.Managed != nil {
		managed = *input.Managed
	}

	if err := s.checkDuplicateDNSRecord(ctx, "", zone, recordType, name, effectiveValue); err != nil {
		return DNSRecord{}, err
	}

	now := s.now()
	created, err := s.repo.CreateDNSRecord(ctx, db.DNSRecordRow{
		ID:                uuid.NewString(),
		ZoneID:            zone.ID,
		RecordType:        string(recordType),
		Name:              name,
		Value:             staticValue,
		IPAllocationID:    ipAllocID,
		ServiceID:         serviceID,
		LastResolvedValue: lastResolved,
		TTL:               ttl,
		Managed:           managed,
		Notes:             input.Notes,
		CreatedAt:         now,
		UpdatedAt:         now,
	})
	if err != nil {
		return DNSRecord{}, err
	}

	createdView, err := s.GetDNSRecord(ctx, created.ID)
	if err != nil {
		return DNSRecord{}, err
	}
	if created.Managed && zone.TargetID != nil {
		s.notifyDNSChange(ctx, zone.TargetID, fmt.Sprintf("Created managed %s record %s", createdView.RecordType, createdView.FQDN))
	}
	return createdView, nil
}

// GetDNSRecord fetches a single DNS record with live dynamic IP resolution and IP-change detection.
func (s *Service) GetDNSRecord(ctx context.Context, id string) (DNSRecord, error) {
	rec, err := s.repo.GetDNSRecordByID(ctx, id)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return DNSRecord{}, ErrNotFound
		}
		return DNSRecord{}, err
	}

	zone, err := s.repo.GetDNSZoneByID(ctx, rec.ZoneID)
	if err != nil {
		return DNSRecord{}, err
	}

	resolveCtx, err := s.loadDNSResolutionContext(ctx)
	if err != nil {
		return DNSRecord{}, err
	}

	return resolveDNSRecord(rec, zone, resolveCtx), nil
}

// ListDNSRecords queries filtered, sorted, paginated DNS records with dynamic resolution.
func (s *Service) ListDNSRecords(ctx context.Context, input ListDNSRecordsInput) (DNSRecordListResult, error) {
	recordType := ""
	if strings.TrimSpace(input.RecordType) != "" {
		parsed, err := parseDNSRecordType(input.RecordType)
		if err != nil {
			return DNSRecordListResult{}, err
		}
		recordType = string(parsed)
	}

	page, pageSize := normalizePagination(input.Page, input.PageSize)
	sortBy := strings.TrimSpace(strings.ToLower(input.SortBy))
	if sortBy == "" {
		sortBy = "name"
	}
	sortDir := normalizeSortDir(input.SortDir)

	pageRes, err := s.repo.ListDNSRecordsPage(ctx, db.DNSRecordListFilter{
		ZoneID:         strings.TrimSpace(input.ZoneID),
		RecordType:     recordType,
		IPAllocationID: strings.TrimSpace(input.IPAllocationID),
		ServiceID:      strings.TrimSpace(input.ServiceID),
		Managed:        input.Managed,
		IPChanged:      input.IPChanged,
		Search:         strings.TrimSpace(input.Search),
		SortBy:         sortBy,
		SortDir:        sortDir,
		Page:           page,
		PageSize:       pageSize,
	})
	if err != nil {
		return DNSRecordListResult{}, err
	}

	allZones, err := s.repo.ListAllDNSZones(ctx)
	if err != nil {
		return DNSRecordListResult{}, err
	}
	zoneByID := make(map[string]db.DNSZoneRecord, len(allZones))
	for _, z := range allZones {
		zoneByID[z.ID] = z
	}

	resolveCtx, err := s.loadDNSResolutionContext(ctx)
	if err != nil {
		return DNSRecordListResult{}, err
	}

	items := make([]DNSRecord, 0, len(pageRes.Items))
	for _, rec := range pageRes.Items {
		items = append(items, resolveDNSRecord(rec, zoneByID[rec.ZoneID], resolveCtx))
	}

	return DNSRecordListResult{
		Items:      items,
		Total:      pageRes.Total,
		Page:       page,
		PageSize:   pageSize,
		TotalPages: computeTotalPages(pageRes.Total, pageSize),
	}, nil
}

// UpdateDNSRecord validates partial updates to a DNS record and persists them.
func (s *Service) UpdateDNSRecord(ctx context.Context, id string, input UpdateDNSRecordInput) (DNSRecord, error) {
	existing, err := s.repo.GetDNSRecordByID(ctx, id)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return DNSRecord{}, ErrNotFound
		}
		return DNSRecord{}, err
	}

	zone, err := s.repo.GetDNSZoneByID(ctx, existing.ZoneID)
	if err != nil {
		return DNSRecord{}, err
	}

	next := existing
	recordType := DNSRecordType(existing.RecordType)
	if input.RecordType != nil {
		parsed, rtErr := parseDNSRecordType(*input.RecordType)
		if rtErr != nil {
			return DNSRecord{}, rtErr
		}
		recordType = parsed
		next.RecordType = string(parsed)
	}

	if input.Name != nil {
		name, nameErr := normalizeDNSRecordName(*input.Name, zone.Name)
		if nameErr != nil {
			return DNSRecord{}, nameErr
		}
		next.Name = name
	}

	targetTouched := input.RecordType != nil || input.Value != nil || input.IPAllocationID != nil || input.ServiceID != nil
	if input.IPAllocationID != nil {
		next.IPAllocationID = cleanOptionalID(input.IPAllocationID)
	}
	if input.ServiceID != nil {
		next.ServiceID = cleanOptionalID(input.ServiceID)
	}
	candidateValue := next.Value
	if input.Value != nil {
		candidateValue = *input.Value
	}

	linkChanged := string(recordType) != existing.RecordType ||
		!equalOptionalString(next.IPAllocationID, existing.IPAllocationID) ||
		!equalOptionalString(next.ServiceID, existing.ServiceID)

	var effectiveValue string
	if targetTouched {
		staticValue, lastResolved, eff, valErr := s.validateDNSRecordTarget(ctx, recordType, candidateValue, next.IPAllocationID, next.ServiceID)
		if valErr != nil {
			return DNSRecord{}, valErr
		}
		next.Value = staticValue
		// Preserve existing last_resolved_value when the linked asset and record type are unchanged
		// so editing notes/TTL/managed on an impacted record does not silently clear ip_changed.
		if linkChanged || (next.IPAllocationID == nil && next.ServiceID == nil) {
			next.LastResolvedValue = lastResolved
		}
		effectiveValue = eff
	} else {
		resolveCtx, ctxErr := s.loadDNSResolutionContext(ctx)
		if ctxErr != nil {
			return DNSRecord{}, ctxErr
		}
		effectiveValue = resolveDNSRecord(existing, zone, resolveCtx).ResolvedValue
	}

	if input.TTL != nil {
		if *input.TTL == 0 {
			next.TTL = nil
		} else {
			v, ttlErr := validateDNSTTL(*input.TTL, "ttl")
			if ttlErr != nil {
				return DNSRecord{}, ttlErr
			}
			next.TTL = &v
		}
	}

	if input.Managed != nil {
		next.Managed = *input.Managed
	}

	if input.Notes != nil {
		next.Notes = *input.Notes
	}

	if err := s.checkDuplicateDNSRecord(ctx, existing.ID, zone, recordType, next.Name, effectiveValue); err != nil {
		return DNSRecord{}, err
	}

	next.UpdatedAt = s.now()
	if _, err := s.repo.UpdateDNSRecord(ctx, next); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return DNSRecord{}, ErrNotFound
		}
		return DNSRecord{}, err
	}

	updatedView, err := s.GetDNSRecord(ctx, existing.ID)
	if err != nil {
		return DNSRecord{}, err
	}
	if (existing.Managed || next.Managed) && zone.TargetID != nil {
		s.notifyDNSChange(ctx, zone.TargetID, fmt.Sprintf("Updated managed %s record %s", updatedView.RecordType, updatedView.FQDN))
	}
	return updatedView, nil
}

// AcknowledgeDNSRecord syncs last_resolved_value to the record's current dynamically resolved IP, clearing ip_changed.
func (s *Service) AcknowledgeDNSRecord(ctx context.Context, id string) (DNSRecord, error) {
	existing, err := s.repo.GetDNSRecordByID(ctx, id)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return DNSRecord{}, ErrNotFound
		}
		return DNSRecord{}, err
	}

	zone, err := s.repo.GetDNSZoneByID(ctx, existing.ZoneID)
	if err != nil {
		return DNSRecord{}, err
	}

	resolveCtx, err := s.loadDNSResolutionContext(ctx)
	if err != nil {
		return DNSRecord{}, err
	}

	resolved := resolveDNSRecord(existing, zone, resolveCtx)
	if resolved.ResolvedValue == "" {
		return DNSRecord{}, fmt.Errorf("%w: cannot acknowledge DNS record because its linked asset has no resolvable IP", ErrValidation)
	}
	if _, err := validateDNSRecordValue(DNSRecordType(existing.RecordType), resolved.ResolvedValue); err != nil {
		return DNSRecord{}, fmt.Errorf("%w: cannot acknowledge DNS record with incompatible resolved IP %q", ErrValidation, resolved.ResolvedValue)
	}

	existing.LastResolvedValue = resolved.ResolvedValue
	existing.UpdatedAt = s.now()
	if _, err := s.repo.UpdateDNSRecord(ctx, existing); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return DNSRecord{}, ErrNotFound
		}
		return DNSRecord{}, err
	}

	return s.GetDNSRecord(ctx, existing.ID)
}

// DeleteDNSRecord deletes a DNS record by ID.
func (s *Service) DeleteDNSRecord(ctx context.Context, id string) error {
	existing, getErr := s.repo.GetDNSRecordByID(ctx, id)
	var zone db.DNSZoneRecord
	hasZone := false
	if getErr == nil {
		if z, zErr := s.repo.GetDNSZoneByID(ctx, existing.ZoneID); zErr == nil {
			zone = z
			hasZone = true
		}
	}

	deleted, err := s.repo.DeleteDNSRecord(ctx, id)
	if err != nil {
		return err
	}
	if !deleted {
		return ErrNotFound
	}
	if getErr == nil && hasZone && existing.Managed && zone.TargetID != nil {
		fqdn := formatDNSFQDN(existing.Name, zone.Name)
		s.notifyDNSChange(ctx, zone.TargetID, fmt.Sprintf("Deleted managed %s record %s", existing.RecordType, fqdn))
	}
	s.notifyEntityDeleted(ctx, EntityTypeDNSRecord, id)
	return nil
}

// TargetDNSState bundles all DNS zones assigned to an Automation Target and their dynamically resolved records.
type TargetDNSState struct {
	Zones   []DNSZone
	Records []DNSRecord
}

// ListDNSStateForTarget returns all DNS zones assigned to targetID (or legacy targetName) along with
// all DNS records inside those zones using dynamically resolved values and effective TTLs.
func (s *Service) ListDNSStateForTarget(ctx context.Context, targetID, targetName string) (TargetDNSState, error) {
	allZones, err := s.repo.ListAllDNSZones(ctx)
	if err != nil {
		return TargetDNSState{}, err
	}

	matchedZones := make([]db.DNSZoneRecord, 0)
	zoneByID := make(map[string]db.DNSZoneRecord)
	for _, z := range allZones {
		if z.TargetID == nil {
			continue
		}
		tid := strings.TrimSpace(*z.TargetID)
		if tid == "" {
			continue
		}
		if tid == targetID || (targetName != "" && strings.EqualFold(tid, targetName)) {
			matchedZones = append(matchedZones, z)
			zoneByID[z.ID] = z
		}
	}

	if len(matchedZones) == 0 {
		return TargetDNSState{Zones: []DNSZone{}, Records: []DNSRecord{}}, nil
	}

	resolveCtx, err := s.loadDNSResolutionContext(ctx)
	if err != nil {
		return TargetDNSState{}, err
	}

	zonesOut := make([]DNSZone, 0, len(matchedZones))
	recordsOut := make([]DNSRecord, 0)
	for _, z := range matchedZones {
		zoneRecs, recErr := s.repo.ListDNSRecordsByZone(ctx, z.ID)
		if recErr != nil {
			return TargetDNSState{}, recErr
		}
		impacted := 0
		for _, r := range zoneRecs {
			resolved := resolveDNSRecord(r, z, resolveCtx)
			if resolved.IPChanged {
				impacted++
			}
			recordsOut = append(recordsOut, resolved)
		}
		zonesOut = append(zonesOut, buildDNSZone(z, len(zoneRecs), impacted, nil))
	}

	return TargetDNSState{
		Zones:   zonesOut,
		Records: recordsOut,
	}, nil
}

type dnsResolutionContext struct {
	allocByID   map[string]db.IPAllocationRecord
	subnetByID  map[string]db.SubnetRecord
	serviceByID map[string]db.ServiceRecord
}

func (s *Service) loadDNSResolutionContext(ctx context.Context) (dnsResolutionContext, error) {
	allAllocs, err := s.repo.ListAllIPAllocations(ctx)
	if err != nil {
		return dnsResolutionContext{}, err
	}
	allSubnets, err := s.repo.ListAllSubnets(ctx)
	if err != nil {
		return dnsResolutionContext{}, err
	}
	allServices, err := s.repo.ListAllServices(ctx)
	if err != nil {
		return dnsResolutionContext{}, err
	}

	allocByID := make(map[string]db.IPAllocationRecord, len(allAllocs))
	for _, a := range allAllocs {
		allocByID[a.ID] = a
	}
	subnetByID := make(map[string]db.SubnetRecord, len(allSubnets))
	for _, sub := range allSubnets {
		subnetByID[sub.ID] = sub
	}
	serviceByID := make(map[string]db.ServiceRecord, len(allServices))
	for _, svc := range allServices {
		serviceByID[svc.ID] = svc
	}

	return dnsResolutionContext{
		allocByID:   allocByID,
		subnetByID:  subnetByID,
		serviceByID: serviceByID,
	}, nil
}

func resolveDNSRecord(rec db.DNSRecordRow, zone db.DNSZoneRecord, ctx dnsResolutionContext) DNSRecord {
	fqdn := formatDNSFQDN(rec.Name, zone.Name)
	effectiveTTL := zone.DefaultTTL
	if rec.TTL != nil {
		effectiveTTL = *rec.TTL
	}

	resolvedValue := rec.Value
	ipAddress := ""
	subnetID := ""
	subnetName := ""
	serviceName := ""
	ipChanged := false
	resolutionWarning := ""

	switch {
	case rec.IPAllocationID != nil:
		if alloc, ok := ctx.allocByID[*rec.IPAllocationID]; ok {
			resolvedValue = alloc.Address
			ipAddress = alloc.Address
			subnetID = alloc.SubnetID
			if sub, subOK := ctx.subnetByID[alloc.SubnetID]; subOK {
				subnetName = sub.Name
			}
			if rec.LastResolvedValue != "" && resolvedValue != rec.LastResolvedValue {
				ipChanged = true
				resolutionWarning = fmt.Sprintf("Linked IP changed from %s to %s", rec.LastResolvedValue, resolvedValue)
			}
		} else {
			resolvedValue = ""
			ipChanged = true
			resolutionWarning = "Linked IP allocation no longer exists"
		}
	case rec.ServiceID != nil:
		if svc, ok := ctx.serviceByID[*rec.ServiceID]; ok {
			serviceName = svc.Name
			if svc.IPAllocationID != nil {
				if alloc, allocOK := ctx.allocByID[*svc.IPAllocationID]; allocOK {
					resolvedValue = alloc.Address
					ipAddress = alloc.Address
					subnetID = alloc.SubnetID
					if sub, subOK := ctx.subnetByID[alloc.SubnetID]; subOK {
						subnetName = sub.Name
					}
					if err := checkAddressFamilyMatch(DNSRecordType(rec.RecordType), alloc.Address); err != nil {
						ipChanged = true
						resolutionWarning = fmt.Sprintf("Service %q now uses %s which does not match %s record", svc.Name, alloc.Address, rec.RecordType)
					} else if rec.LastResolvedValue != "" && resolvedValue != rec.LastResolvedValue {
						ipChanged = true
						resolutionWarning = fmt.Sprintf("Service %q IP changed from %s to %s", svc.Name, rec.LastResolvedValue, resolvedValue)
					}
				} else {
					resolvedValue = ""
					ipChanged = true
					resolutionWarning = fmt.Sprintf("Service %q IP allocation no longer exists", svc.Name)
				}
			} else {
				resolvedValue = ""
				ipChanged = true
				resolutionWarning = fmt.Sprintf("Linked service %q has no IP allocation", svc.Name)
			}
		} else {
			resolvedValue = ""
			ipChanged = true
			resolutionWarning = "Linked service no longer exists"
		}
	default:
		// If a linked asset was deleted (ON DELETE SET NULL), static value is empty while last_resolved_value remains.
		if rec.Value == "" && rec.LastResolvedValue != "" {
			ipChanged = true
			resolutionWarning = fmt.Sprintf("Linked asset was removed (last resolved: %s)", rec.LastResolvedValue)
		}
	}

	return DNSRecord{
		ID:                rec.ID,
		ZoneID:            rec.ZoneID,
		ZoneName:          zone.Name,
		RecordType:        DNSRecordType(rec.RecordType),
		Name:              rec.Name,
		FQDN:              fqdn,
		Value:             rec.Value,
		ResolvedValue:     resolvedValue,
		LastResolvedValue: rec.LastResolvedValue,
		IPChanged:         ipChanged,
		ResolutionWarning: resolutionWarning,
		IPAllocationID:    rec.IPAllocationID,
		IPAddress:         ipAddress,
		SubnetID:          subnetID,
		SubnetName:        subnetName,
		ServiceID:         rec.ServiceID,
		ServiceName:       serviceName,
		TTL:               rec.TTL,
		EffectiveTTL:      effectiveTTL,
		Managed:           rec.Managed,
		Notes:             rec.Notes,
		CreatedAt:         rec.CreatedAt,
		UpdatedAt:         rec.UpdatedAt,
	}
}

func (s *Service) listLinkedDNSRecordsForIP(ctx context.Context, ipAllocationID string) ([]LinkedDNSRecord, error) {
	allZones, err := s.repo.ListAllDNSZones(ctx)
	if err != nil {
		return nil, err
	}
	zoneByID := make(map[string]db.DNSZoneRecord, len(allZones))
	for _, z := range allZones {
		zoneByID[z.ID] = z
	}
	resolveCtx, err := s.loadDNSResolutionContext(ctx)
	if err != nil {
		return nil, err
	}

	directRecords, err := s.repo.ListDNSRecordsByIPAllocation(ctx, ipAllocationID)
	if err != nil {
		return nil, err
	}
	servicesOnIP, err := s.repo.ListServicesByIPAllocation(ctx, ipAllocationID)
	if err != nil {
		return nil, err
	}

	seen := make(map[string]struct{}, len(directRecords))
	out := make([]LinkedDNSRecord, 0, len(directRecords))
	for _, rec := range directRecords {
		seen[rec.ID] = struct{}{}
		resolved := resolveDNSRecord(rec, zoneByID[rec.ZoneID], resolveCtx)
		out = append(out, toLinkedDNSRecord(resolved, DNSLinkSourceIPAllocation))
	}
	for _, svc := range servicesOnIP {
		svcRecords, svcErr := s.repo.ListDNSRecordsByService(ctx, svc.ID)
		if svcErr != nil {
			return nil, svcErr
		}
		for _, rec := range svcRecords {
			if _, exists := seen[rec.ID]; exists {
				continue
			}
			seen[rec.ID] = struct{}{}
			resolved := resolveDNSRecord(rec, zoneByID[rec.ZoneID], resolveCtx)
			out = append(out, toLinkedDNSRecord(resolved, DNSLinkSourceService))
		}
	}
	return out, nil
}

func (s *Service) listLinkedDNSRecordsForService(ctx context.Context, serviceID string, ipAllocationID *string) ([]LinkedDNSRecord, error) {
	allZones, err := s.repo.ListAllDNSZones(ctx)
	if err != nil {
		return nil, err
	}
	zoneByID := make(map[string]db.DNSZoneRecord, len(allZones))
	for _, z := range allZones {
		zoneByID[z.ID] = z
	}
	resolveCtx, err := s.loadDNSResolutionContext(ctx)
	if err != nil {
		return nil, err
	}

	svcRecords, err := s.repo.ListDNSRecordsByService(ctx, serviceID)
	if err != nil {
		return nil, err
	}

	seen := make(map[string]struct{}, len(svcRecords))
	out := make([]LinkedDNSRecord, 0, len(svcRecords))
	for _, rec := range svcRecords {
		seen[rec.ID] = struct{}{}
		resolved := resolveDNSRecord(rec, zoneByID[rec.ZoneID], resolveCtx)
		out = append(out, toLinkedDNSRecord(resolved, DNSLinkSourceService))
	}
	if ipAllocationID != nil {
		ipRecords, ipErr := s.repo.ListDNSRecordsByIPAllocation(ctx, *ipAllocationID)
		if ipErr != nil {
			return nil, ipErr
		}
		for _, rec := range ipRecords {
			if _, exists := seen[rec.ID]; exists {
				continue
			}
			seen[rec.ID] = struct{}{}
			resolved := resolveDNSRecord(rec, zoneByID[rec.ZoneID], resolveCtx)
			out = append(out, toLinkedDNSRecord(resolved, DNSLinkSourceIPAllocation))
		}
	}
	return out, nil
}

func toLinkedDNSRecord(rec DNSRecord, source DNSLinkSource) LinkedDNSRecord {
	return LinkedDNSRecord{
		ID:                rec.ID,
		ZoneID:            rec.ZoneID,
		ZoneName:          rec.ZoneName,
		RecordType:        rec.RecordType,
		Name:              rec.Name,
		FQDN:              rec.FQDN,
		ResolvedValue:     rec.ResolvedValue,
		LastResolvedValue: rec.LastResolvedValue,
		IPChanged:         rec.IPChanged,
		ResolutionWarning: rec.ResolutionWarning,
		LinkSource:        source,
		Managed:           rec.Managed,
	}
}

func (s *Service) validateDNSRecordTarget(
	ctx context.Context,
	recordType DNSRecordType,
	rawValue string,
	ipAllocID, serviceID *string,
) (staticValue, lastResolved, effectiveValue string, err error) {
	if ipAllocID != nil && serviceID != nil {
		return "", "", "", fmt.Errorf("%w: DNS record cannot link to both an IP allocation and a service", ErrValidation)
	}

	if ipAllocID != nil {
		if recordType != DNSRecordTypeA && recordType != DNSRecordTypeAAAA {
			return "", "", "", fmt.Errorf("%w: only A and AAAA records can link dynamically to an IP allocation", ErrValidation)
		}
		alloc, allocErr := s.repo.GetIPAllocationByID(ctx, *ipAllocID)
		if allocErr != nil {
			if errors.Is(allocErr, db.ErrNotFound) {
				return "", "", "", fmt.Errorf("%w: linked IP allocation not found", ErrValidation)
			}
			return "", "", "", allocErr
		}
		if err := checkAddressFamilyMatch(recordType, alloc.Address); err != nil {
			return "", "", "", err
		}
		return "", alloc.Address, alloc.Address, nil
	}

	if serviceID != nil {
		if recordType != DNSRecordTypeA && recordType != DNSRecordTypeAAAA {
			return "", "", "", fmt.Errorf("%w: only A and AAAA records can link dynamically to a service", ErrValidation)
		}
		svc, svcErr := s.repo.GetServiceByID(ctx, *serviceID)
		if svcErr != nil {
			if errors.Is(svcErr, db.ErrNotFound) {
				return "", "", "", fmt.Errorf("%w: linked service not found", ErrValidation)
			}
			return "", "", "", svcErr
		}
		if svc.IPAllocationID == nil {
			return "", "", "", fmt.Errorf("%w: linked service %q has no IP allocation to resolve an %s record", ErrValidation, svc.Name, recordType)
		}
		alloc, allocErr := s.repo.GetIPAllocationByID(ctx, *svc.IPAllocationID)
		if allocErr != nil {
			if errors.Is(allocErr, db.ErrNotFound) {
				return "", "", "", fmt.Errorf("%w: linked service %q IP allocation not found", ErrValidation, svc.Name)
			}
			return "", "", "", allocErr
		}
		if err := checkAddressFamilyMatch(recordType, alloc.Address); err != nil {
			return "", "", "", err
		}
		return "", alloc.Address, alloc.Address, nil
	}

	validated, valErr := validateDNSRecordValue(recordType, rawValue)
	if valErr != nil {
		return "", "", "", valErr
	}
	return validated, "", validated, nil
}

func (s *Service) checkDuplicateDNSRecord(
	ctx context.Context,
	excludeID string,
	zone db.DNSZoneRecord,
	recordType DNSRecordType,
	name string,
	effectiveValue string,
) error {
	existing, err := s.repo.ListDNSRecordsByZone(ctx, zone.ID)
	if err != nil {
		return err
	}
	resolveCtx, err := s.loadDNSResolutionContext(ctx)
	if err != nil {
		return err
	}

	for _, rec := range existing {
		if rec.ID == excludeID {
			continue
		}
		if !strings.EqualFold(rec.Name, name) {
			continue
		}
		// In DNS, a CNAME cannot coexist with another record at the same owner name.
		if recordType == DNSRecordTypeCNAME || DNSRecordType(rec.RecordType) == DNSRecordTypeCNAME {
			return fmt.Errorf("%w: CNAME record at %q conflicts with existing %s record in zone %s", ErrConflict, name, rec.RecordType, zone.Name)
		}
		if DNSRecordType(rec.RecordType) != recordType {
			continue
		}
		resolved := resolveDNSRecord(rec, zone, resolveCtx)
		if strings.EqualFold(resolved.ResolvedValue, effectiveValue) {
			return fmt.Errorf("%w: duplicate %s record %q -> %q already exists in zone %s", ErrConflict, recordType, name, effectiveValue, zone.Name)
		}
	}
	return nil
}

func checkAddressFamilyMatch(recordType DNSRecordType, address string) error {
	addr, err := netip.ParseAddr(address)
	if err != nil {
		return fmt.Errorf("%w: invalid IP address %q", ErrValidation, address)
	}
	if recordType == DNSRecordTypeA && (!addr.Is4() || addr.Is4In6()) {
		return fmt.Errorf("%w: A record requires an IPv4 address, got %s", ErrValidation, address)
	}
	if recordType == DNSRecordTypeAAAA && (!addr.Is6() || addr.Is4In6()) {
		return fmt.Errorf("%w: AAAA record requires an IPv6 address, got %s", ErrValidation, address)
	}
	return nil
}

func parseDNSRecordType(raw string) (DNSRecordType, error) {
	rt := DNSRecordType(strings.ToUpper(strings.TrimSpace(raw)))
	if _, ok := validDNSRecordTypes[rt]; !ok {
		return "", fmt.Errorf("%w: unsupported DNS record type %q", ErrValidation, raw)
	}
	return rt, nil
}

func validateDNSTTL(ttl int, field string) (int, error) {
	if ttl < minDNSTTL || ttl > maxDNSTTL {
		return 0, fmt.Errorf("%w: %s must be between %d and %d seconds", ErrValidation, field, minDNSTTL, maxDNSTTL)
	}
	return ttl, nil
}

func normalizeOptionalTargetID(raw *string) (*string, error) {
	if raw == nil {
		return nil, nil
	}
	trimmed := strings.TrimSpace(*raw)
	if trimmed == "" {
		return nil, nil
	}
	if len(trimmed) > 120 {
		return nil, fmt.Errorf("%w: target_id must be 120 characters or fewer", ErrValidation)
	}
	return &trimmed, nil
}

func normalizeZoneName(raw string) (string, error) {
	trimmed := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(raw), "."))
	if trimmed == "" || len(trimmed) > 253 {
		return "", fmt.Errorf("%w: zone name must be a valid DNS domain (1-253 characters)", ErrValidation)
	}
	if !isValidDomainName(trimmed, false) {
		return "", fmt.Errorf("%w: invalid DNS zone name %q", ErrValidation, raw)
	}
	return trimmed, nil
}

func normalizeDNSRecordName(raw, zoneName string) (string, error) {
	trimmed := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(raw), "."))
	if trimmed == "" {
		return "", fmt.Errorf("%w: record name is required (use '@' for zone apex)", ErrValidation)
	}
	if trimmed == "@" || trimmed == zoneName {
		return "@", nil
	}
	suffix := "." + zoneName
	trimmed = strings.TrimSuffix(trimmed, suffix)
	if trimmed == "" {
		return "@", nil
	}
	if trimmed == "*" {
		return "*", nil
	}
	labels := strings.Split(trimmed, ".")
	for idx, label := range labels {
		if label == "" || len(label) > 63 {
			return "", fmt.Errorf("%w: invalid DNS record name %q", ErrValidation, raw)
		}
		if label == "*" {
			if idx != 0 {
				return "", fmt.Errorf("%w: wildcard '*' is only valid as the leftmost DNS label", ErrValidation)
			}
			continue
		}
		if !isValidDNSRecordLabel(label) {
			return "", fmt.Errorf("%w: invalid DNS record label %q in %q", ErrValidation, label, raw)
		}
	}
	fqdn := formatDNSFQDN(trimmed, zoneName)
	if len(fqdn) > 253 {
		return "", fmt.Errorf("%w: resulting FQDN %q exceeds 253 characters", ErrValidation, fqdn)
	}
	return trimmed, nil
}

func validateDNSRecordValue(recordType DNSRecordType, raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("%w: record value is required for unlinked %s records", ErrValidation, recordType)
	}

	switch recordType {
	case DNSRecordTypeA:
		addr, err := netip.ParseAddr(trimmed)
		if err != nil || !addr.Is4() || addr.Is4In6() {
			return "", fmt.Errorf("%w: A record value %q must be a valid IPv4 address", ErrValidation, trimmed)
		}
		return addr.String(), nil
	case DNSRecordTypeAAAA:
		addr, err := netip.ParseAddr(trimmed)
		if err != nil || !addr.Is6() || addr.Is4In6() {
			return "", fmt.Errorf("%w: AAAA record value %q must be a valid IPv6 address", ErrValidation, trimmed)
		}
		return addr.String(), nil
	case DNSRecordTypeCNAME, DNSRecordTypePTR, DNSRecordTypeNS:
		host := strings.ToLower(strings.TrimSuffix(trimmed, "."))
		if !isValidDomainName(host, false) {
			return "", fmt.Errorf("%w: %s record value %q must be a valid domain name", ErrValidation, recordType, trimmed)
		}
		return host, nil
	case DNSRecordTypeTXT:
		if len(trimmed) > 4096 {
			return "", fmt.Errorf("%w: TXT record value must be 4096 characters or fewer", ErrValidation)
		}
		return trimmed, nil
	case DNSRecordTypeMX:
		fields := strings.Fields(trimmed)
		if len(fields) != 2 {
			return "", fmt.Errorf("%w: MX record value must follow '<priority> <target>' (e.g. '10 mail.homelab.local')", ErrValidation)
		}
		prio, err := strconv.Atoi(fields[0])
		if err != nil || prio < 0 || prio > 65535 {
			return "", fmt.Errorf("%w: MX priority must be an integer between 0 and 65535", ErrValidation)
		}
		target := strings.ToLower(strings.TrimSuffix(fields[1], "."))
		if target != "" && !isValidDomainName(target, false) {
			return "", fmt.Errorf("%w: invalid MX target domain %q", ErrValidation, fields[1])
		}
		if fields[1] == "." {
			return fmt.Sprintf("%d .", prio), nil
		}
		return fmt.Sprintf("%d %s", prio, target), nil
	case DNSRecordTypeSRV:
		fields := strings.Fields(trimmed)
		if len(fields) != 4 {
			return "", fmt.Errorf("%w: SRV record value must follow '<priority> <weight> <port> <target>'", ErrValidation)
		}
		nums := make([]int, 3)
		for i := range 3 {
			v, err := strconv.Atoi(fields[i])
			if err != nil || v < 0 || v > 65535 {
				return "", fmt.Errorf("%w: SRV numeric fields must be integers between 0 and 65535", ErrValidation)
			}
			nums[i] = v
		}
		if fields[3] == "." {
			return fmt.Sprintf("%d %d %d .", nums[0], nums[1], nums[2]), nil
		}
		target := strings.ToLower(strings.TrimSuffix(fields[3], "."))
		if !isValidDomainName(target, false) {
			return "", fmt.Errorf("%w: invalid SRV target domain %q", ErrValidation, fields[3])
		}
		return fmt.Sprintf("%d %d %d %s", nums[0], nums[1], nums[2], target), nil
	case DNSRecordTypeCAA:
		fields := strings.Fields(trimmed)
		if len(fields) < 3 {
			return "", fmt.Errorf("%w: CAA record value must follow '<flags> <tag> <value>' (e.g. '0 issue letsencrypt.org')", ErrValidation)
		}
		flags, err := strconv.Atoi(fields[0])
		if err != nil || flags < 0 || flags > 255 {
			return "", fmt.Errorf("%w: CAA flags must be between 0 and 255", ErrValidation)
		}
		tag := strings.ToLower(fields[1])
		if tag != "issue" && tag != "issuewild" && tag != "iodef" {
			return "", fmt.Errorf("%w: CAA tag must be issue, issuewild, or iodef", ErrValidation)
		}
		val := strings.Join(fields[2:], " ")
		if len(val) > 512 {
			return "", fmt.Errorf("%w: CAA value is too long", ErrValidation)
		}
		return fmt.Sprintf("%d %s %s", flags, tag, val), nil
	default:
		return "", fmt.Errorf("%w: unsupported DNS record type %q", ErrValidation, recordType)
	}
}

func isValidDomainName(host string, allowWildcard bool) bool {
	if host == "" || len(host) > 253 {
		return false
	}
	labels := strings.Split(host, ".")
	for idx, label := range labels {
		if label == "" || len(label) > 63 {
			return false
		}
		if allowWildcard && idx == 0 && label == "*" {
			if len(labels) < 2 {
				return false
			}
			continue
		}
		if label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for i := 0; i < len(label); i++ {
			ch := label[i]
			isAlpha := ch >= 'a' && ch <= 'z'
			isDigit := ch >= '0' && ch <= '9'
			if !isAlpha && !isDigit && ch != '-' {
				return false
			}
		}
	}
	return true
}

func isValidDNSRecordLabel(label string) bool {
	if label == "" || len(label) > 63 {
		return false
	}
	if label[0] == '-' || label[len(label)-1] == '-' {
		return false
	}
	for i := 0; i < len(label); i++ {
		ch := label[i]
		isAlpha := ch >= 'a' && ch <= 'z'
		isDigit := ch >= '0' && ch <= '9'
		if !isAlpha && !isDigit && ch != '-' && ch != '_' {
			return false
		}
	}
	return true
}

func equalOptionalString(a, b *string) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

func formatDNSFQDN(name, zoneName string) string {
	if name == "" || name == "@" {
		return zoneName
	}
	if zoneName == "" {
		return name
	}
	return name + "." + zoneName
}

func buildDNSZone(rec db.DNSZoneRecord, recordCount, impactedCount int, tags []Tag) DNSZone {
	return DNSZone{
		ID:                  rec.ID,
		Name:                rec.Name,
		DefaultTTL:          rec.DefaultTTL,
		TargetID:            rec.TargetID,
		RecordCount:         recordCount,
		ImpactedRecordCount: impactedCount,
		Tags:                tags,
		Notes:               rec.Notes,
		CreatedAt:           rec.CreatedAt,
		UpdatedAt:           rec.UpdatedAt,
	}
}
