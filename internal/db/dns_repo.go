package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"homa/internal/db/sqlc"
)

// DNSZoneRecord represents a persisted DNS zone.
type DNSZoneRecord struct {
	ID         string
	Name       string
	DefaultTTL int
	TargetID   *string
	Notes      string
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// DNSZoneListFilter specifies server-side filtering, sorting, and pagination for DNS zones.
type DNSZoneListFilter struct {
	Search   string
	TargetID string
	TagID    string
	SortBy   string
	SortDir  string
	Page     int
	PageSize int
}

// DNSZonePageResult contains one page of DNS zones plus total count across all pages.
type DNSZonePageResult struct {
	Items []DNSZoneRecord
	Total int
}

// DNSRecordRow represents a persisted DNS record.
type DNSRecordRow struct {
	ID                string
	ZoneID            string
	RecordType        string
	Name              string
	Value             string
	IPAllocationID    *string
	ServiceID         *string
	LastResolvedValue string
	TTL               *int
	Managed           bool
	Notes             string
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// DNSRecordListFilter specifies server-side filtering, sorting, and pagination for DNS records.
type DNSRecordListFilter struct {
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

// DNSRecordPageResult contains one page of DNS records plus total count across all pages.
type DNSRecordPageResult struct {
	Items []DNSRecordRow
	Total int
}

// CreateDNSZone atomically inserts a DNS zone and its shared tag assignments.
func (r *SQLiteInventoryRepository) CreateDNSZone(ctx context.Context, zone DNSZoneRecord, tagIDs []string) (DNSZoneRecord, error) {
	tx, err := r.conn.BeginTx(ctx, nil)
	if err != nil {
		return DNSZoneRecord{}, fmt.Errorf("begin create dns zone tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	qtx := r.queries.WithTx(tx)
	row, err := qtx.CreateDNSZone(ctx, sqlc.CreateDNSZoneParams{
		ID:         zone.ID,
		Name:       zone.Name,
		DefaultTtl: int64(zone.DefaultTTL),
		TargetID:   nullableStringPtr(zone.TargetID),
		Notes:      zone.Notes,
		CreatedAt:  zone.CreatedAt.UTC().Format(time.RFC3339Nano),
		UpdatedAt:  zone.UpdatedAt.UTC().Format(time.RFC3339Nano),
	})
	if err != nil {
		if isUniqueConstraintErr(err) {
			return DNSZoneRecord{}, ErrConflict
		}
		return DNSZoneRecord{}, fmt.Errorf("create dns zone: %w", err)
	}

	if err := insertEntityTags(ctx, qtx, dnsZoneEntityType, row.ID, tagIDs); err != nil {
		return DNSZoneRecord{}, err
	}

	if err := tx.Commit(); err != nil {
		return DNSZoneRecord{}, fmt.Errorf("commit create dns zone tx: %w", err)
	}
	return mapDNSZoneRow(row)
}

// GetDNSZoneByID loads a DNS zone by ID.
func (r *SQLiteInventoryRepository) GetDNSZoneByID(ctx context.Context, id string) (DNSZoneRecord, error) {
	row, err := r.queries.GetDNSZoneByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return DNSZoneRecord{}, ErrNotFound
		}
		return DNSZoneRecord{}, fmt.Errorf("get dns zone: %w", err)
	}
	return mapDNSZoneRow(row)
}

// ListAllDNSZones returns all DNS zones ordered by name.
func (r *SQLiteInventoryRepository) ListAllDNSZones(ctx context.Context) ([]DNSZoneRecord, error) {
	rows, err := r.queries.ListAllDNSZones(ctx)
	if err != nil {
		return nil, fmt.Errorf("list all dns zones: %w", err)
	}
	return mapDNSZoneRows(rows)
}

// ListDNSZonesPage queries a filtered, sorted, paginated slice of DNS zones.
func (r *SQLiteInventoryRepository) ListDNSZonesPage(ctx context.Context, filter DNSZoneListFilter) (DNSZonePageResult, error) {
	var where []string
	var args []any

	if filter.Search != "" {
		pattern := "%" + strings.ToLower(filter.Search) + "%"
		where = append(where, "(LOWER(z.name) LIKE ? OR LOWER(COALESCE(z.target_id, '')) LIKE ? OR LOWER(z.notes) LIKE ?)")
		args = append(args, pattern, pattern, pattern)
	}
	if filter.TargetID != "" {
		where = append(where, "LOWER(COALESCE(z.target_id, '')) = LOWER(?)")
		args = append(args, filter.TargetID)
	}
	if filter.TagID != "" {
		where = append(where, "EXISTS (SELECT 1 FROM entity_tags et WHERE et.entity_type = ? AND et.entity_id = z.id AND et.tag_id = ?)")
		args = append(args, dnsZoneEntityType, filter.TagID)
	}

	whereClause := ""
	if len(where) > 0 {
		whereClause = "WHERE " + strings.Join(where, " AND ")
	}

	var total int
	countSQL := "SELECT COUNT(*) FROM dns_zones z " + whereClause
	if err := r.conn.QueryRowContext(ctx, countSQL, args...).Scan(&total); err != nil {
		return DNSZonePageResult{}, fmt.Errorf("count filtered dns zones: %w", err)
	}

	orderExpr := dnsZoneSortColumn(filter.SortBy)
	orderDir := "ASC"
	if strings.EqualFold(filter.SortDir, "desc") {
		orderDir = "DESC"
	}

	offset := (filter.Page - 1) * filter.PageSize
	pageArgs := append(append([]any{}, args...), filter.PageSize, offset)
	querySQL := fmt.Sprintf(
		"SELECT z.id, z.name, z.default_ttl, z.target_id, z.notes, z.created_at, z.updated_at FROM dns_zones z %s ORDER BY %s %s, z.id ASC LIMIT ? OFFSET ?",
		whereClause,
		orderExpr,
		orderDir,
	)

	rows, err := r.conn.QueryContext(ctx, querySQL, pageArgs...)
	if err != nil {
		return DNSZonePageResult{}, fmt.Errorf("query dns zones page: %w", err)
	}
	defer func() {
		_ = rows.Close()
	}()

	items := make([]DNSZoneRecord, 0, filter.PageSize)
	for rows.Next() {
		var raw sqlc.DnsZone
		if scanErr := rows.Scan(
			&raw.ID,
			&raw.Name,
			&raw.DefaultTtl,
			&raw.TargetID,
			&raw.Notes,
			&raw.CreatedAt,
			&raw.UpdatedAt,
		); scanErr != nil {
			return DNSZonePageResult{}, fmt.Errorf("scan dns zone row: %w", scanErr)
		}
		rec, mapErr := mapDNSZoneRow(raw)
		if mapErr != nil {
			return DNSZonePageResult{}, mapErr
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return DNSZonePageResult{}, fmt.Errorf("iterate dns zone rows: %w", err)
	}

	return DNSZonePageResult{Items: items, Total: total}, nil
}

// UpdateDNSZone atomically updates a DNS zone and optionally replaces its assigned tags.
func (r *SQLiteInventoryRepository) UpdateDNSZone(ctx context.Context, zone DNSZoneRecord, tagIDs []string, replaceTags bool) (DNSZoneRecord, error) {
	tx, err := r.conn.BeginTx(ctx, nil)
	if err != nil {
		return DNSZoneRecord{}, fmt.Errorf("begin update dns zone tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	qtx := r.queries.WithTx(tx)
	row, err := qtx.UpdateDNSZone(ctx, sqlc.UpdateDNSZoneParams{
		Name:       zone.Name,
		DefaultTtl: int64(zone.DefaultTTL),
		TargetID:   nullableStringPtr(zone.TargetID),
		Notes:      zone.Notes,
		UpdatedAt:  zone.UpdatedAt.UTC().Format(time.RFC3339Nano),
		ID:         zone.ID,
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return DNSZoneRecord{}, ErrNotFound
		}
		if isUniqueConstraintErr(err) {
			return DNSZoneRecord{}, ErrConflict
		}
		return DNSZoneRecord{}, fmt.Errorf("update dns zone: %w", err)
	}

	if replaceTags {
		if err := qtx.DeleteEntityTags(ctx, sqlc.DeleteEntityTagsParams{
			EntityType: dnsZoneEntityType,
			EntityID:   zone.ID,
		}); err != nil {
			return DNSZoneRecord{}, fmt.Errorf("clear dns zone tags: %w", err)
		}
		if err := insertEntityTags(ctx, qtx, dnsZoneEntityType, zone.ID, tagIDs); err != nil {
			return DNSZoneRecord{}, err
		}
	}

	if err := tx.Commit(); err != nil {
		return DNSZoneRecord{}, fmt.Errorf("commit update dns zone tx: %w", err)
	}
	return mapDNSZoneRow(row)
}

// DeleteDNSZone removes a DNS zone (cascading its DNS records) and its tag assignments atomically.
func (r *SQLiteInventoryRepository) DeleteDNSZone(ctx context.Context, id string) (bool, error) {
	tx, err := r.conn.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("begin delete dns zone tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	qtx := r.queries.WithTx(tx)
	if err := qtx.DeleteEntityTags(ctx, sqlc.DeleteEntityTagsParams{
		EntityType: dnsZoneEntityType,
		EntityID:   id,
	}); err != nil {
		return false, fmt.Errorf("delete dns zone entity tags: %w", err)
	}

	affected, err := qtx.DeleteDNSZone(ctx, id)
	if err != nil {
		return false, fmt.Errorf("delete dns zone: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("commit delete dns zone tx: %w", err)
	}
	return affected > 0, nil
}

// CreateDNSRecord persists a new DNS record.
func (r *SQLiteInventoryRepository) CreateDNSRecord(ctx context.Context, rec DNSRecordRow) (DNSRecordRow, error) {
	row, err := r.queries.CreateDNSRecord(ctx, sqlc.CreateDNSRecordParams{
		ID:                rec.ID,
		ZoneID:            rec.ZoneID,
		RecordType:        rec.RecordType,
		Name:              rec.Name,
		Value:             rec.Value,
		IpAllocationID:    nullableStringPtr(rec.IPAllocationID),
		ServiceID:         nullableStringPtr(rec.ServiceID),
		LastResolvedValue: rec.LastResolvedValue,
		Ttl:               nullableIntPtr(rec.TTL),
		Managed:           boolToInt64(rec.Managed),
		Notes:             rec.Notes,
		CreatedAt:         rec.CreatedAt.UTC().Format(time.RFC3339Nano),
		UpdatedAt:         rec.UpdatedAt.UTC().Format(time.RFC3339Nano),
	})
	if err != nil {
		return DNSRecordRow{}, fmt.Errorf("create dns record: %w", err)
	}
	return mapDNSRecordRow(row)
}

// GetDNSRecordByID loads a DNS record by ID.
func (r *SQLiteInventoryRepository) GetDNSRecordByID(ctx context.Context, id string) (DNSRecordRow, error) {
	row, err := r.queries.GetDNSRecordByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return DNSRecordRow{}, ErrNotFound
		}
		return DNSRecordRow{}, fmt.Errorf("get dns record: %w", err)
	}
	return mapDNSRecordRow(row)
}

// ListAllDNSRecords returns all DNS records across all zones.
func (r *SQLiteInventoryRepository) ListAllDNSRecords(ctx context.Context) ([]DNSRecordRow, error) {
	rows, err := r.queries.ListAllDNSRecords(ctx)
	if err != nil {
		return nil, fmt.Errorf("list all dns records: %w", err)
	}
	return mapDNSRecordRows(rows)
}

// ListDNSRecordsByZone returns all DNS records in a specific zone.
func (r *SQLiteInventoryRepository) ListDNSRecordsByZone(ctx context.Context, zoneID string) ([]DNSRecordRow, error) {
	rows, err := r.queries.ListDNSRecordsByZone(ctx, zoneID)
	if err != nil {
		return nil, fmt.Errorf("list dns records by zone: %w", err)
	}
	return mapDNSRecordRows(rows)
}

// ListDNSRecordsByIPAllocation returns all DNS records directly linked to an IP allocation.
func (r *SQLiteInventoryRepository) ListDNSRecordsByIPAllocation(ctx context.Context, ipAllocationID string) ([]DNSRecordRow, error) {
	rows, err := r.queries.ListDNSRecordsByIPAllocation(ctx, sql.NullString{String: ipAllocationID, Valid: true})
	if err != nil {
		return nil, fmt.Errorf("list dns records by ip allocation: %w", err)
	}
	return mapDNSRecordRows(rows)
}

// ListDNSRecordsByService returns all DNS records linked to a service.
func (r *SQLiteInventoryRepository) ListDNSRecordsByService(ctx context.Context, serviceID string) ([]DNSRecordRow, error) {
	rows, err := r.queries.ListDNSRecordsByService(ctx, sql.NullString{String: serviceID, Valid: true})
	if err != nil {
		return nil, fmt.Errorf("list dns records by service: %w", err)
	}
	return mapDNSRecordRows(rows)
}

// ListDNSRecordsPage queries a filtered, sorted, paginated slice of DNS records with dynamic resolution expressions.
func (r *SQLiteInventoryRepository) ListDNSRecordsPage(ctx context.Context, filter DNSRecordListFilter) (DNSRecordPageResult, error) {
	resolvedExpr := "CASE WHEN r.ip_allocation_id IS NOT NULL THEN COALESCE(ia.address, '') WHEN r.service_id IS NOT NULL THEN COALESCE(sia.address, '') ELSE r.value END"
	fqdnExpr := "CASE WHEN r.name = '@' THEN z.name ELSE r.name || '.' || z.name END"
	ipChangedExpr := "( (r.ip_allocation_id IS NOT NULL AND COALESCE(ia.address, '') != r.last_resolved_value) OR (r.service_id IS NOT NULL AND COALESCE(sia.address, '') != r.last_resolved_value) OR (r.ip_allocation_id IS NULL AND r.service_id IS NULL AND r.value = '' AND r.last_resolved_value != '') )"

	var where []string
	var args []any

	if filter.ZoneID != "" {
		where = append(where, "r.zone_id = ?")
		args = append(args, filter.ZoneID)
	}
	if filter.RecordType != "" {
		where = append(where, "r.record_type = ?")
		args = append(args, filter.RecordType)
	}
	if filter.IPAllocationID != "" {
		where = append(where, "(r.ip_allocation_id = ? OR s.ip_allocation_id = ?)")
		args = append(args, filter.IPAllocationID, filter.IPAllocationID)
	}
	if filter.ServiceID != "" {
		where = append(where, "r.service_id = ?")
		args = append(args, filter.ServiceID)
	}
	if filter.Managed != nil {
		where = append(where, "r.managed = ?")
		args = append(args, boolToInt64(*filter.Managed))
	}
	if filter.IPChanged != nil {
		if *filter.IPChanged {
			where = append(where, ipChangedExpr)
		} else {
			where = append(where, "NOT "+ipChangedExpr)
		}
	}
	if filter.Search != "" {
		pattern := "%" + strings.ToLower(filter.Search) + "%"
		where = append(where, fmt.Sprintf(
			"(LOWER(r.name) LIKE ? OR LOWER(%s) LIKE ? OR LOWER(z.name) LIKE ? OR LOWER(r.record_type) LIKE ? OR LOWER(r.value) LIKE ? OR LOWER(%s) LIKE ? OR LOWER(COALESCE(s.name, '')) LIKE ? OR LOWER(r.notes) LIKE ?)",
			fqdnExpr,
			resolvedExpr,
		))
		args = append(args, pattern, pattern, pattern, pattern, pattern, pattern, pattern, pattern)
	}

	whereClause := ""
	if len(where) > 0 {
		whereClause = "WHERE " + strings.Join(where, " AND ")
	}

	fromJoin := "FROM dns_records r JOIN dns_zones z ON z.id = r.zone_id LEFT JOIN ip_allocations ia ON ia.id = r.ip_allocation_id LEFT JOIN services s ON s.id = r.service_id LEFT JOIN ip_allocations sia ON sia.id = s.ip_allocation_id"

	var total int
	countSQL := "SELECT COUNT(*) " + fromJoin + " " + whereClause
	if err := r.conn.QueryRowContext(ctx, countSQL, args...).Scan(&total); err != nil {
		return DNSRecordPageResult{}, fmt.Errorf("count filtered dns records: %w", err)
	}

	orderExpr := dnsRecordSortColumn(filter.SortBy, fqdnExpr, resolvedExpr)
	orderDir := "ASC"
	if strings.EqualFold(filter.SortDir, "desc") {
		orderDir = "DESC"
	}

	offset := (filter.Page - 1) * filter.PageSize
	pageArgs := append(append([]any{}, args...), filter.PageSize, offset)
	querySQL := fmt.Sprintf(
		"SELECT r.id, r.zone_id, r.record_type, r.name, r.value, r.ip_allocation_id, r.service_id, r.last_resolved_value, r.ttl, r.managed, r.notes, r.created_at, r.updated_at %s %s ORDER BY %s %s, r.id ASC LIMIT ? OFFSET ?",
		fromJoin,
		whereClause,
		orderExpr,
		orderDir,
	)

	rows, err := r.conn.QueryContext(ctx, querySQL, pageArgs...)
	if err != nil {
		return DNSRecordPageResult{}, fmt.Errorf("query dns records page: %w", err)
	}
	defer func() {
		_ = rows.Close()
	}()

	items := make([]DNSRecordRow, 0, filter.PageSize)
	for rows.Next() {
		var raw sqlc.DnsRecord
		if scanErr := rows.Scan(
			&raw.ID,
			&raw.ZoneID,
			&raw.RecordType,
			&raw.Name,
			&raw.Value,
			&raw.IpAllocationID,
			&raw.ServiceID,
			&raw.LastResolvedValue,
			&raw.Ttl,
			&raw.Managed,
			&raw.Notes,
			&raw.CreatedAt,
			&raw.UpdatedAt,
		); scanErr != nil {
			return DNSRecordPageResult{}, fmt.Errorf("scan dns record row: %w", scanErr)
		}
		rec, mapErr := mapDNSRecordRow(raw)
		if mapErr != nil {
			return DNSRecordPageResult{}, mapErr
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return DNSRecordPageResult{}, fmt.Errorf("iterate dns record rows: %w", err)
	}

	return DNSRecordPageResult{Items: items, Total: total}, nil
}

// UpdateDNSRecord updates an existing DNS record.
func (r *SQLiteInventoryRepository) UpdateDNSRecord(ctx context.Context, rec DNSRecordRow) (DNSRecordRow, error) {
	row, err := r.queries.UpdateDNSRecord(ctx, sqlc.UpdateDNSRecordParams{
		ZoneID:            rec.ZoneID,
		RecordType:        rec.RecordType,
		Name:              rec.Name,
		Value:             rec.Value,
		IpAllocationID:    nullableStringPtr(rec.IPAllocationID),
		ServiceID:         nullableStringPtr(rec.ServiceID),
		LastResolvedValue: rec.LastResolvedValue,
		Ttl:               nullableIntPtr(rec.TTL),
		Managed:           boolToInt64(rec.Managed),
		Notes:             rec.Notes,
		UpdatedAt:         rec.UpdatedAt.UTC().Format(time.RFC3339Nano),
		ID:                rec.ID,
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return DNSRecordRow{}, ErrNotFound
		}
		return DNSRecordRow{}, fmt.Errorf("update dns record: %w", err)
	}
	return mapDNSRecordRow(row)
}

// DeleteDNSRecord removes a DNS record by ID.
func (r *SQLiteInventoryRepository) DeleteDNSRecord(ctx context.Context, id string) (bool, error) {
	affected, err := r.queries.DeleteDNSRecord(ctx, id)
	if err != nil {
		return false, fmt.Errorf("delete dns record: %w", err)
	}
	return affected > 0, nil
}

func dnsZoneSortColumn(sortBy string) string {
	switch sortBy {
	case "default_ttl":
		return "z.default_ttl"
	case "target_id":
		return "LOWER(COALESCE(z.target_id, ''))"
	case "updated_at":
		return "z.updated_at"
	default:
		return "LOWER(z.name)"
	}
}

func dnsRecordSortColumn(sortBy, fqdnExpr, resolvedExpr string) string {
	switch sortBy {
	case "zone_name":
		return "LOWER(z.name)"
	case "record_type":
		return "r.record_type"
	case "fqdn":
		return "LOWER(" + fqdnExpr + ")"
	case "resolved_value":
		return "LOWER(" + resolvedExpr + ")"
	case "ttl":
		return "COALESCE(r.ttl, z.default_ttl)"
	case "managed":
		return "r.managed"
	case "updated_at":
		return "r.updated_at"
	default:
		return "LOWER(r.name)"
	}
}

func boolToInt64(v bool) int64 {
	if v {
		return 1
	}
	return 0
}

func mapDNSZoneRow(row sqlc.DnsZone) (DNSZoneRecord, error) {
	createdAt, err := parseTimestamp(row.CreatedAt)
	if err != nil {
		return DNSZoneRecord{}, fmt.Errorf("parse dns zone created_at: %w", err)
	}
	updatedAt, err := parseTimestamp(row.UpdatedAt)
	if err != nil {
		return DNSZoneRecord{}, fmt.Errorf("parse dns zone updated_at: %w", err)
	}
	var targetID *string
	if row.TargetID.Valid && row.TargetID.String != "" {
		v := row.TargetID.String
		targetID = &v
	}
	return DNSZoneRecord{
		ID:         row.ID,
		Name:       row.Name,
		DefaultTTL: int(row.DefaultTtl),
		TargetID:   targetID,
		Notes:      row.Notes,
		CreatedAt:  createdAt,
		UpdatedAt:  updatedAt,
	}, nil
}

func mapDNSZoneRows(rows []sqlc.DnsZone) ([]DNSZoneRecord, error) {
	out := make([]DNSZoneRecord, 0, len(rows))
	for _, row := range rows {
		rec, err := mapDNSZoneRow(row)
		if err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, nil
}

func mapDNSRecordRow(row sqlc.DnsRecord) (DNSRecordRow, error) {
	createdAt, err := parseTimestamp(row.CreatedAt)
	if err != nil {
		return DNSRecordRow{}, fmt.Errorf("parse dns record created_at: %w", err)
	}
	updatedAt, err := parseTimestamp(row.UpdatedAt)
	if err != nil {
		return DNSRecordRow{}, fmt.Errorf("parse dns record updated_at: %w", err)
	}
	var ipAllocID *string
	if row.IpAllocationID.Valid && row.IpAllocationID.String != "" {
		v := row.IpAllocationID.String
		ipAllocID = &v
	}
	var serviceID *string
	if row.ServiceID.Valid && row.ServiceID.String != "" {
		v := row.ServiceID.String
		serviceID = &v
	}
	var ttl *int
	if row.Ttl.Valid {
		v := int(row.Ttl.Int64)
		ttl = &v
	}
	return DNSRecordRow{
		ID:                row.ID,
		ZoneID:            row.ZoneID,
		RecordType:        row.RecordType,
		Name:              row.Name,
		Value:             row.Value,
		IPAllocationID:    ipAllocID,
		ServiceID:         serviceID,
		LastResolvedValue: row.LastResolvedValue,
		TTL:               ttl,
		Managed:           row.Managed != 0,
		Notes:             row.Notes,
		CreatedAt:         createdAt,
		UpdatedAt:         updatedAt,
	}, nil
}

func mapDNSRecordRows(rows []sqlc.DnsRecord) ([]DNSRecordRow, error) {
	out := make([]DNSRecordRow, 0, len(rows))
	for _, row := range rows {
		rec, err := mapDNSRecordRow(row)
		if err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, nil
}
