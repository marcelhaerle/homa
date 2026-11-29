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

// ServiceRecord represents a persisted homelab application/service running on a Node.
type ServiceRecord struct {
	ID             string
	Name           string
	NodeID         string
	IPAllocationID *string
	Port           *int
	Protocol       string
	URL            string
	AppType        string
	Status         string
	Notes          string
	Online         *bool
	LastSeenAt     *time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// ServiceListFilter specifies server-side filtering, sorting, and pagination for services queries.
type ServiceListFilter struct {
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

// ServicePageResult contains one page of services plus total count across all pages.
type ServicePageResult struct {
	Items []ServiceRecord
	Total int
}

// CreateService atomically inserts a service and its tag assignments.
func (r *SQLiteInventoryRepository) CreateService(ctx context.Context, svc ServiceRecord, tagIDs []string) (ServiceRecord, error) {
	tx, err := r.conn.BeginTx(ctx, nil)
	if err != nil {
		return ServiceRecord{}, fmt.Errorf("begin create service tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	qtx := r.queries.WithTx(tx)
	row, err := qtx.CreateService(ctx, sqlc.CreateServiceParams{
		ID:             svc.ID,
		Name:           svc.Name,
		NodeID:         svc.NodeID,
		IpAllocationID: nullableStringPtr(svc.IPAllocationID),
		Port:           nullableIntPtr(svc.Port),
		Protocol:       svc.Protocol,
		Url:            svc.URL,
		AppType:        svc.AppType,
		Status:         svc.Status,
		Notes:          svc.Notes,
		CreatedAt:      svc.CreatedAt.UTC().Format(time.RFC3339Nano),
		UpdatedAt:      svc.UpdatedAt.UTC().Format(time.RFC3339Nano),
	})
	if err != nil {
		return ServiceRecord{}, fmt.Errorf("create service: %w", err)
	}

	if err := insertEntityTags(ctx, qtx, serviceEntityType, row.ID, tagIDs); err != nil {
		return ServiceRecord{}, err
	}

	if err := tx.Commit(); err != nil {
		return ServiceRecord{}, fmt.Errorf("commit create service tx: %w", err)
	}
	return mapServiceRow(row)
}

// GetServiceByID loads a service by ID.
func (r *SQLiteInventoryRepository) GetServiceByID(ctx context.Context, id string) (ServiceRecord, error) {
	row, err := r.queries.GetServiceByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ServiceRecord{}, ErrNotFound
		}
		return ServiceRecord{}, fmt.Errorf("get service: %w", err)
	}
	return mapServiceRow(row)
}

// ListAllServices returns every cataloged service ordered by name.
func (r *SQLiteInventoryRepository) ListAllServices(ctx context.Context) ([]ServiceRecord, error) {
	rows, err := r.queries.ListAllServices(ctx)
	if err != nil {
		return nil, fmt.Errorf("list all services: %w", err)
	}
	return mapServiceRows(rows)
}

// ListServicesByNode returns all services hosted on nodeID ordered by name.
func (r *SQLiteInventoryRepository) ListServicesByNode(ctx context.Context, nodeID string) ([]ServiceRecord, error) {
	rows, err := r.queries.ListServicesByNode(ctx, nodeID)
	if err != nil {
		return nil, fmt.Errorf("list services by node: %w", err)
	}
	return mapServiceRows(rows)
}

// ListServicesByIPAllocation returns all services linked to ipAllocationID.
func (r *SQLiteInventoryRepository) ListServicesByIPAllocation(ctx context.Context, ipAllocationID string) ([]ServiceRecord, error) {
	rows, err := r.queries.ListServicesByIPAllocation(ctx, sql.NullString{String: ipAllocationID, Valid: true})
	if err != nil {
		return nil, fmt.Errorf("list services by ip allocation: %w", err)
	}
	return mapServiceRows(rows)
}

// ListDistinctServiceAppTypes returns sorted unique non-empty application types across services.
func (r *SQLiteInventoryRepository) ListDistinctServiceAppTypes(ctx context.Context) ([]string, error) {
	rows, err := r.queries.ListDistinctServiceAppTypes(ctx)
	if err != nil {
		return nil, fmt.Errorf("list distinct service app types: %w", err)
	}
	if rows == nil {
		return []string{}, nil
	}
	return rows, nil
}

// ListServicesPage queries a filtered, sorted, paginated slice of services.
func (r *SQLiteInventoryRepository) ListServicesPage(ctx context.Context, filter ServiceListFilter) (ServicePageResult, error) {
	var where []string
	var args []any

	if filter.Search != "" {
		pattern := "%" + strings.ToLower(filter.Search) + "%"
		where = append(where, "(LOWER(s.name) LIKE ? OR LOWER(s.url) LIKE ? OR LOWER(s.app_type) LIKE ? OR LOWER(s.notes) LIKE ? OR CAST(COALESCE(s.port, '') AS TEXT) LIKE ? OR LOWER(n.name) LIKE ? OR LOWER(COALESCE(a.address, '')) LIKE ?)")
		args = append(args, pattern, pattern, pattern, pattern, pattern, pattern, pattern)
	}
	if filter.NodeID != "" {
		where = append(where, "s.node_id = ?")
		args = append(args, filter.NodeID)
	}
	if filter.Status != "" {
		where = append(where, "s.status = ?")
		args = append(args, filter.Status)
	}
	if filter.Protocol != "" {
		where = append(where, "s.protocol = ?")
		args = append(args, filter.Protocol)
	}
	if filter.AppType != "" {
		where = append(where, "LOWER(s.app_type) = LOWER(?)")
		args = append(args, filter.AppType)
	}
	if filter.TagID != "" {
		where = append(where, "EXISTS (SELECT 1 FROM entity_tags et WHERE et.entity_type = ? AND et.entity_id = s.id AND et.tag_id = ?)")
		args = append(args, serviceEntityType, filter.TagID)
	}

	whereClause := ""
	if len(where) > 0 {
		whereClause = "WHERE " + strings.Join(where, " AND ")
	}

	fromJoin := "FROM services s JOIN nodes n ON n.id = s.node_id LEFT JOIN ip_allocations a ON a.id = s.ip_allocation_id"

	var total int
	countSQL := "SELECT COUNT(*) " + fromJoin + " " + whereClause
	if err := r.conn.QueryRowContext(ctx, countSQL, args...).Scan(&total); err != nil {
		return ServicePageResult{}, fmt.Errorf("count filtered services: %w", err)
	}

	orderExpr := serviceSortColumn(filter.SortBy)
	orderDir := "ASC"
	if strings.EqualFold(filter.SortDir, "desc") {
		orderDir = "DESC"
	}

	offset := (filter.Page - 1) * filter.PageSize
	pageArgs := append(append([]any{}, args...), filter.PageSize, offset)
	querySQL := fmt.Sprintf(
		"SELECT s.id, s.name, s.node_id, s.ip_allocation_id, s.port, s.protocol, s.url, s.app_type, s.status, s.notes, s.created_at, s.updated_at, s.online, s.last_seen_at %s %s ORDER BY %s %s, s.id ASC LIMIT ? OFFSET ?",
		fromJoin,
		whereClause,
		orderExpr,
		orderDir,
	)

	rows, err := r.conn.QueryContext(ctx, querySQL, pageArgs...)
	if err != nil {
		return ServicePageResult{}, fmt.Errorf("query services page: %w", err)
	}
	defer func() {
		_ = rows.Close()
	}()

	items := make([]ServiceRecord, 0, filter.PageSize)
	for rows.Next() {
		var raw sqlc.Service
		if scanErr := rows.Scan(
			&raw.ID,
			&raw.Name,
			&raw.NodeID,
			&raw.IpAllocationID,
			&raw.Port,
			&raw.Protocol,
			&raw.Url,
			&raw.AppType,
			&raw.Status,
			&raw.Notes,
			&raw.CreatedAt,
			&raw.UpdatedAt,
			&raw.Online,
			&raw.LastSeenAt,
		); scanErr != nil {
			return ServicePageResult{}, fmt.Errorf("scan service row: %w", scanErr)
		}
		rec, mapErr := mapServiceRow(raw)
		if mapErr != nil {
			return ServicePageResult{}, mapErr
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return ServicePageResult{}, fmt.Errorf("iterate service rows: %w", err)
	}

	return ServicePageResult{Items: items, Total: total}, nil
}

// UpdateService atomically updates a service and optionally replaces its assigned tags.
func (r *SQLiteInventoryRepository) UpdateService(ctx context.Context, svc ServiceRecord, tagIDs []string, replaceTags bool) (ServiceRecord, error) {
	tx, err := r.conn.BeginTx(ctx, nil)
	if err != nil {
		return ServiceRecord{}, fmt.Errorf("begin update service tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	qtx := r.queries.WithTx(tx)
	row, err := qtx.UpdateService(ctx, sqlc.UpdateServiceParams{
		Name:           svc.Name,
		NodeID:         svc.NodeID,
		IpAllocationID: nullableStringPtr(svc.IPAllocationID),
		Port:           nullableIntPtr(svc.Port),
		Protocol:       svc.Protocol,
		Url:            svc.URL,
		AppType:        svc.AppType,
		Status:         svc.Status,
		Notes:          svc.Notes,
		UpdatedAt:      svc.UpdatedAt.UTC().Format(time.RFC3339Nano),
		ID:             svc.ID,
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ServiceRecord{}, ErrNotFound
		}
		return ServiceRecord{}, fmt.Errorf("update service: %w", err)
	}

	if replaceTags {
		if err := qtx.DeleteEntityTags(ctx, sqlc.DeleteEntityTagsParams{
			EntityType: serviceEntityType,
			EntityID:   svc.ID,
		}); err != nil {
			return ServiceRecord{}, fmt.Errorf("clear service tags: %w", err)
		}
		if err := insertEntityTags(ctx, qtx, serviceEntityType, svc.ID, tagIDs); err != nil {
			return ServiceRecord{}, err
		}
	}

	if err := tx.Commit(); err != nil {
		return ServiceRecord{}, fmt.Errorf("commit update service tx: %w", err)
	}
	return mapServiceRow(row)
}

// UpdateServiceTelemetry records scan-observed online state and last_seen_at without mutating operator fields.
func (r *SQLiteInventoryRepository) UpdateServiceTelemetry(ctx context.Context, id string, online bool, lastSeenAt *time.Time) error {
	if err := r.queries.UpdateServiceTelemetry(ctx, sqlc.UpdateServiceTelemetryParams{
		Online:     sql.NullInt64{Int64: boolToInt64(online), Valid: true},
		LastSeenAt: nullableTimePtr(lastSeenAt),
		ID:         id,
	}); err != nil {
		return fmt.Errorf("update service telemetry: %w", err)
	}
	return nil
}

// DeleteService removes a service and its polymorphic entity_tags rows atomically.
func (r *SQLiteInventoryRepository) DeleteService(ctx context.Context, id string) (bool, error) {
	tx, err := r.conn.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("begin delete service tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	qtx := r.queries.WithTx(tx)
	if err := qtx.DeleteEntityTags(ctx, sqlc.DeleteEntityTagsParams{
		EntityType: serviceEntityType,
		EntityID:   id,
	}); err != nil {
		return false, fmt.Errorf("delete service entity tags: %w", err)
	}

	affected, err := qtx.DeleteService(ctx, id)
	if err != nil {
		return false, fmt.Errorf("delete service: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("commit delete service tx: %w", err)
	}
	return affected > 0, nil
}

func serviceSortColumn(sortBy string) string {
	switch sortBy {
	case "node_name":
		return "LOWER(n.name)"
	case "port":
		return "COALESCE(s.port, 999999)"
	case "protocol":
		return "s.protocol"
	case "app_type":
		return "LOWER(s.app_type)"
	case "status":
		return "s.status"
	case "updated_at":
		return "s.updated_at"
	default:
		return "LOWER(s.name)"
	}
}

func mapServiceRow(row sqlc.Service) (ServiceRecord, error) {
	createdAt, err := parseTimestamp(row.CreatedAt)
	if err != nil {
		return ServiceRecord{}, fmt.Errorf("parse service created_at: %w", err)
	}
	updatedAt, err := parseTimestamp(row.UpdatedAt)
	if err != nil {
		return ServiceRecord{}, fmt.Errorf("parse service updated_at: %w", err)
	}
	var ipAllocID *string
	if row.IpAllocationID.Valid && row.IpAllocationID.String != "" {
		v := row.IpAllocationID.String
		ipAllocID = &v
	}
	var port *int
	if row.Port.Valid {
		v := int(row.Port.Int64)
		port = &v
	}
	lastSeenAt, err := parseOptionalTime(row.LastSeenAt)
	if err != nil {
		return ServiceRecord{}, fmt.Errorf("parse service last_seen_at: %w", err)
	}
	return ServiceRecord{
		ID:             row.ID,
		Name:           row.Name,
		NodeID:         row.NodeID,
		IPAllocationID: ipAllocID,
		Port:           port,
		Protocol:       row.Protocol,
		URL:            row.Url,
		AppType:        row.AppType,
		Status:         row.Status,
		Notes:          row.Notes,
		Online:         nullInt64ToBoolPtr(row.Online),
		LastSeenAt:     lastSeenAt,
		CreatedAt:      createdAt,
		UpdatedAt:      updatedAt,
	}, nil
}

func mapServiceRows(rows []sqlc.Service) ([]ServiceRecord, error) {
	out := make([]ServiceRecord, 0, len(rows))
	for _, row := range rows {
		rec, err := mapServiceRow(row)
		if err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, nil
}
