package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"homa/internal/db/sqlc"
)

// DiscoveryInboxItemRecord represents a persisted Discovery Inbox staging row.
type DiscoveryInboxItemRecord struct {
	ID                     string
	DedupeKey              string
	ItemType               string
	Status                 string
	ProviderType           string
	ProfileID              *string
	LastScanRunID          *string
	SubnetID               *string
	IPAddress              string
	MACAddress             string
	Hostname               string
	HostnamesJSON          string
	Port                   *int
	Protocol               string
	URL                    string
	AppType                string
	AppName                string
	TLSSANsJSON            string
	OpenPortsJSON          string
	FingerprintSummary     string
	MatchedNodeID          *string
	MatchedIPAllocationID  *string
	ResolvedNodeID         *string
	ResolvedIPAllocationID *string
	ResolvedServiceID      *string
	ResolutionNote         string
	SeenCount              int
	FirstSeenAt            time.Time
	LastSeenAt             time.Time
	ResolvedAt             *time.Time
	CreatedAt              time.Time
	UpdatedAt              time.Time
}

// CreateInboxItem inserts a new deduplicated Discovery Inbox row.
func (r *SQLiteDiscoveryRepository) CreateInboxItem(ctx context.Context, item DiscoveryInboxItemRecord) (DiscoveryInboxItemRecord, error) {
	row, err := r.queries.CreateDiscoveryInboxItem(ctx, sqlc.CreateDiscoveryInboxItemParams{
		ID:                     item.ID,
		DedupeKey:              item.DedupeKey,
		ItemType:               item.ItemType,
		Status:                 item.Status,
		ProviderType:           item.ProviderType,
		ProfileID:              nullableStringPtr(item.ProfileID),
		LastScanRunID:          nullableStringPtr(item.LastScanRunID),
		SubnetID:               nullableStringPtr(item.SubnetID),
		IpAddress:              item.IPAddress,
		MacAddress:             item.MACAddress,
		Hostname:               item.Hostname,
		HostnamesJson:          item.HostnamesJSON,
		Port:                   nullableIntPtr(item.Port),
		Protocol:               item.Protocol,
		Url:                    item.URL,
		AppType:                item.AppType,
		AppName:                item.AppName,
		TlsSansJson:            item.TLSSANsJSON,
		OpenPortsJson:          item.OpenPortsJSON,
		FingerprintSummary:     item.FingerprintSummary,
		MatchedNodeID:          nullableStringPtr(item.MatchedNodeID),
		MatchedIpAllocationID:  nullableStringPtr(item.MatchedIPAllocationID),
		ResolvedNodeID:         nullableStringPtr(item.ResolvedNodeID),
		ResolvedIpAllocationID: nullableStringPtr(item.ResolvedIPAllocationID),
		ResolvedServiceID:      nullableStringPtr(item.ResolvedServiceID),
		ResolutionNote:         item.ResolutionNote,
		SeenCount:              int64(item.SeenCount),
		FirstSeenAt:            item.FirstSeenAt.UTC().Format(time.RFC3339Nano),
		LastSeenAt:             item.LastSeenAt.UTC().Format(time.RFC3339Nano),
		ResolvedAt:             nullableTimePtr(item.ResolvedAt),
		CreatedAt:              item.CreatedAt.UTC().Format(time.RFC3339Nano),
		UpdatedAt:              item.UpdatedAt.UTC().Format(time.RFC3339Nano),
	})
	if err != nil {
		if isUniqueConstraintErr(err) {
			return DiscoveryInboxItemRecord{}, ErrConflict
		}
		return DiscoveryInboxItemRecord{}, fmt.Errorf("create discovery inbox item: %w", err)
	}
	return mapInboxItemRow(row)
}

// GetInboxItemByID fetches a Discovery Inbox item by ID.
func (r *SQLiteDiscoveryRepository) GetInboxItemByID(ctx context.Context, id string) (DiscoveryInboxItemRecord, error) {
	row, err := r.queries.GetDiscoveryInboxItemByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return DiscoveryInboxItemRecord{}, sql.ErrNoRows
		}
		return DiscoveryInboxItemRecord{}, fmt.Errorf("get discovery inbox item by id: %w", err)
	}
	return mapInboxItemRow(row)
}

// GetInboxItemByDedupeKey fetches a Discovery Inbox item by its canonical dedupe key.
func (r *SQLiteDiscoveryRepository) GetInboxItemByDedupeKey(ctx context.Context, dedupeKey string) (DiscoveryInboxItemRecord, error) {
	row, err := r.queries.GetDiscoveryInboxItemByDedupeKey(ctx, dedupeKey)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return DiscoveryInboxItemRecord{}, sql.ErrNoRows
		}
		return DiscoveryInboxItemRecord{}, fmt.Errorf("get discovery inbox item by dedupe key: %w", err)
	}
	return mapInboxItemRow(row)
}

// FindHostInboxItemByIP returns the most recently updated host inbox entry for an IP address.
func (r *SQLiteDiscoveryRepository) FindHostInboxItemByIP(ctx context.Context, ipAddress string) (DiscoveryInboxItemRecord, error) {
	row, err := r.queries.FindHostInboxItemByIP(ctx, ipAddress)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return DiscoveryInboxItemRecord{}, sql.ErrNoRows
		}
		return DiscoveryInboxItemRecord{}, fmt.Errorf("find host inbox item by ip: %w", err)
	}
	return mapInboxItemRow(row)
}

// ListAllInboxItems returns all Discovery Inbox entries ordered by most recently seen first.
func (r *SQLiteDiscoveryRepository) ListAllInboxItems(ctx context.Context) ([]DiscoveryInboxItemRecord, error) {
	rows, err := r.queries.ListAllDiscoveryInboxItems(ctx)
	if err != nil {
		return nil, fmt.Errorf("list discovery inbox items: %w", err)
	}
	out := make([]DiscoveryInboxItemRecord, 0, len(rows))
	for _, row := range rows {
		rec, mapErr := mapInboxItemRow(row)
		if mapErr != nil {
			return nil, mapErr
		}
		out = append(out, rec)
	}
	return out, nil
}

// UpdateInboxItemObservation refreshes observed telemetry/fingerprints on an existing inbox entry.
func (r *SQLiteDiscoveryRepository) UpdateInboxItemObservation(ctx context.Context, item DiscoveryInboxItemRecord) (DiscoveryInboxItemRecord, error) {
	row, err := r.queries.UpdateDiscoveryInboxItemObservation(ctx, sqlc.UpdateDiscoveryInboxItemObservationParams{
		DedupeKey:             item.DedupeKey,
		Status:                item.Status,
		ProviderType:          item.ProviderType,
		ProfileID:             nullableStringPtr(item.ProfileID),
		LastScanRunID:         nullableStringPtr(item.LastScanRunID),
		SubnetID:              nullableStringPtr(item.SubnetID),
		IpAddress:             item.IPAddress,
		MacAddress:            item.MACAddress,
		Hostname:              item.Hostname,
		HostnamesJson:         item.HostnamesJSON,
		Port:                  nullableIntPtr(item.Port),
		Protocol:              item.Protocol,
		Url:                   item.URL,
		AppType:               item.AppType,
		AppName:               item.AppName,
		TlsSansJson:           item.TLSSANsJSON,
		OpenPortsJson:         item.OpenPortsJSON,
		FingerprintSummary:    item.FingerprintSummary,
		MatchedNodeID:         nullableStringPtr(item.MatchedNodeID),
		MatchedIpAllocationID: nullableStringPtr(item.MatchedIPAllocationID),
		SeenCount:             int64(item.SeenCount),
		LastSeenAt:            item.LastSeenAt.UTC().Format(time.RFC3339Nano),
		UpdatedAt:             item.UpdatedAt.UTC().Format(time.RFC3339Nano),
		ID:                    item.ID,
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return DiscoveryInboxItemRecord{}, sql.ErrNoRows
		}
		if isUniqueConstraintErr(err) {
			return DiscoveryInboxItemRecord{}, ErrConflict
		}
		return DiscoveryInboxItemRecord{}, fmt.Errorf("update discovery inbox observation: %w", err)
	}
	return mapInboxItemRow(row)
}

// UpdateInboxItemResolution updates the triage status and linked inventory IDs for an inbox item.
func (r *SQLiteDiscoveryRepository) UpdateInboxItemResolution(ctx context.Context, item DiscoveryInboxItemRecord) (DiscoveryInboxItemRecord, error) {
	row, err := r.queries.UpdateDiscoveryInboxItemResolution(ctx, sqlc.UpdateDiscoveryInboxItemResolutionParams{
		Status:                 item.Status,
		ResolvedNodeID:         nullableStringPtr(item.ResolvedNodeID),
		ResolvedIpAllocationID: nullableStringPtr(item.ResolvedIPAllocationID),
		ResolvedServiceID:      nullableStringPtr(item.ResolvedServiceID),
		ResolutionNote:         item.ResolutionNote,
		ResolvedAt:             nullableTimePtr(item.ResolvedAt),
		UpdatedAt:              item.UpdatedAt.UTC().Format(time.RFC3339Nano),
		ID:                     item.ID,
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return DiscoveryInboxItemRecord{}, sql.ErrNoRows
		}
		return DiscoveryInboxItemRecord{}, fmt.Errorf("update discovery inbox resolution: %w", err)
	}
	return mapInboxItemRow(row)
}

func mapInboxItemRow(row sqlc.DiscoveryInboxItem) (DiscoveryInboxItemRecord, error) {
	firstSeenAt, err := time.Parse(time.RFC3339Nano, row.FirstSeenAt)
	if err != nil {
		return DiscoveryInboxItemRecord{}, fmt.Errorf("parse inbox first_seen_at: %w", err)
	}
	lastSeenAt, err := time.Parse(time.RFC3339Nano, row.LastSeenAt)
	if err != nil {
		return DiscoveryInboxItemRecord{}, fmt.Errorf("parse inbox last_seen_at: %w", err)
	}
	createdAt, err := time.Parse(time.RFC3339Nano, row.CreatedAt)
	if err != nil {
		return DiscoveryInboxItemRecord{}, fmt.Errorf("parse inbox created_at: %w", err)
	}
	updatedAt, err := time.Parse(time.RFC3339Nano, row.UpdatedAt)
	if err != nil {
		return DiscoveryInboxItemRecord{}, fmt.Errorf("parse inbox updated_at: %w", err)
	}
	resolvedAt, err := parseOptionalTime(row.ResolvedAt)
	if err != nil {
		return DiscoveryInboxItemRecord{}, fmt.Errorf("parse inbox resolved_at: %w", err)
	}
	var port *int
	if row.Port.Valid {
		v := int(row.Port.Int64)
		port = &v
	}
	return DiscoveryInboxItemRecord{
		ID:                     row.ID,
		DedupeKey:              row.DedupeKey,
		ItemType:               row.ItemType,
		Status:                 row.Status,
		ProviderType:           row.ProviderType,
		ProfileID:              nullStringToPtr(row.ProfileID),
		LastScanRunID:          nullStringToPtr(row.LastScanRunID),
		SubnetID:               nullStringToPtr(row.SubnetID),
		IPAddress:              row.IpAddress,
		MACAddress:             row.MacAddress,
		Hostname:               row.Hostname,
		HostnamesJSON:          row.HostnamesJson,
		Port:                   port,
		Protocol:               row.Protocol,
		URL:                    row.Url,
		AppType:                row.AppType,
		AppName:                row.AppName,
		TLSSANsJSON:            row.TlsSansJson,
		OpenPortsJSON:          row.OpenPortsJson,
		FingerprintSummary:     row.FingerprintSummary,
		MatchedNodeID:          nullStringToPtr(row.MatchedNodeID),
		MatchedIPAllocationID:  nullStringToPtr(row.MatchedIpAllocationID),
		ResolvedNodeID:         nullStringToPtr(row.ResolvedNodeID),
		ResolvedIPAllocationID: nullStringToPtr(row.ResolvedIpAllocationID),
		ResolvedServiceID:      nullStringToPtr(row.ResolvedServiceID),
		ResolutionNote:         row.ResolutionNote,
		SeenCount:              int(row.SeenCount),
		FirstSeenAt:            firstSeenAt,
		LastSeenAt:             lastSeenAt,
		ResolvedAt:             resolvedAt,
		CreatedAt:              createdAt,
		UpdatedAt:              updatedAt,
	}, nil
}
