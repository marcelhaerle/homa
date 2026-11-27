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

// ReverseProxyRouteRecord represents a persisted reverse proxy route.
type ReverseProxyRouteRecord struct {
	ID               string
	Hostname         string
	ServiceID        *string
	UpstreamURL      string
	TargetID         *string
	TLSMode          string
	CustomDirectives string
	Enabled          bool
	Notes            string
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// ReverseProxyRouteListFilter specifies server-side filtering, sorting, and pagination for proxy routes.
type ReverseProxyRouteListFilter struct {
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

// ReverseProxyRoutePageResult contains one page of proxy routes plus total count across all pages.
type ReverseProxyRoutePageResult struct {
	Items []ReverseProxyRouteRecord
	Total int
}

// CreateReverseProxyRoute atomically inserts a reverse proxy route and its shared tag assignments.
func (r *SQLiteInventoryRepository) CreateReverseProxyRoute(ctx context.Context, route ReverseProxyRouteRecord, tagIDs []string) (ReverseProxyRouteRecord, error) {
	tx, err := r.conn.BeginTx(ctx, nil)
	if err != nil {
		return ReverseProxyRouteRecord{}, fmt.Errorf("begin create proxy route tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	qtx := r.queries.WithTx(tx)
	row, err := qtx.CreateReverseProxyRoute(ctx, sqlc.CreateReverseProxyRouteParams{
		ID:               route.ID,
		Hostname:         route.Hostname,
		ServiceID:        nullableStringPtr(route.ServiceID),
		UpstreamUrl:      route.UpstreamURL,
		TargetID:         nullableStringPtr(route.TargetID),
		TlsMode:          route.TLSMode,
		CustomDirectives: route.CustomDirectives,
		Enabled:          boolToInt64(route.Enabled),
		Notes:            route.Notes,
		CreatedAt:        route.CreatedAt.UTC().Format(time.RFC3339Nano),
		UpdatedAt:        route.UpdatedAt.UTC().Format(time.RFC3339Nano),
	})
	if err != nil {
		if isUniqueConstraintErr(err) {
			return ReverseProxyRouteRecord{}, ErrConflict
		}
		return ReverseProxyRouteRecord{}, fmt.Errorf("create proxy route: %w", err)
	}

	if err := insertEntityTags(ctx, qtx, proxyRouteEntityType, row.ID, tagIDs); err != nil {
		return ReverseProxyRouteRecord{}, err
	}

	if err := tx.Commit(); err != nil {
		return ReverseProxyRouteRecord{}, fmt.Errorf("commit create proxy route tx: %w", err)
	}
	return mapReverseProxyRouteRow(row)
}

// GetReverseProxyRouteByID loads a reverse proxy route by ID.
func (r *SQLiteInventoryRepository) GetReverseProxyRouteByID(ctx context.Context, id string) (ReverseProxyRouteRecord, error) {
	row, err := r.queries.GetReverseProxyRouteByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ReverseProxyRouteRecord{}, ErrNotFound
		}
		return ReverseProxyRouteRecord{}, fmt.Errorf("get proxy route: %w", err)
	}
	return mapReverseProxyRouteRow(row)
}

// ListAllReverseProxyRoutes returns all reverse proxy routes ordered by hostname.
func (r *SQLiteInventoryRepository) ListAllReverseProxyRoutes(ctx context.Context) ([]ReverseProxyRouteRecord, error) {
	rows, err := r.queries.ListAllReverseProxyRoutes(ctx)
	if err != nil {
		return nil, fmt.Errorf("list all proxy routes: %w", err)
	}
	return mapReverseProxyRouteRows(rows)
}

// ListReverseProxyRoutesByService returns all reverse proxy routes linked to serviceID.
func (r *SQLiteInventoryRepository) ListReverseProxyRoutesByService(ctx context.Context, serviceID string) ([]ReverseProxyRouteRecord, error) {
	rows, err := r.queries.ListReverseProxyRoutesByService(ctx, sql.NullString{String: serviceID, Valid: true})
	if err != nil {
		return nil, fmt.Errorf("list proxy routes by service: %w", err)
	}
	return mapReverseProxyRouteRows(rows)
}

// ListReverseProxyRoutesPage queries a filtered, sorted, paginated slice of reverse proxy routes.
func (r *SQLiteInventoryRepository) ListReverseProxyRoutesPage(ctx context.Context, filter ReverseProxyRouteListFilter) (ReverseProxyRoutePageResult, error) {
	var where []string
	var args []any

	if filter.Search != "" {
		pattern := "%" + strings.ToLower(filter.Search) + "%"
		where = append(where, "(LOWER(p.hostname) LIKE ? OR LOWER(p.upstream_url) LIKE ? OR LOWER(COALESCE(p.target_id, '')) LIKE ? OR LOWER(p.tls_mode) LIKE ? OR LOWER(p.custom_directives) LIKE ? OR LOWER(p.notes) LIKE ? OR LOWER(COALESCE(s.name, '')) LIKE ? OR LOWER(COALESCE(a.address, '')) LIKE ?)")
		args = append(args, pattern, pattern, pattern, pattern, pattern, pattern, pattern, pattern)
	}
	if filter.TargetID != "" {
		where = append(where, "LOWER(COALESCE(p.target_id, '')) = LOWER(?)")
		args = append(args, filter.TargetID)
	}
	if filter.ServiceID != "" {
		where = append(where, "p.service_id = ?")
		args = append(args, filter.ServiceID)
	}
	if filter.TLSMode != "" {
		where = append(where, "p.tls_mode = ?")
		args = append(args, filter.TLSMode)
	}
	if filter.Enabled != nil {
		where = append(where, "p.enabled = ?")
		args = append(args, boolToInt64(*filter.Enabled))
	}
	if filter.TagID != "" {
		where = append(where, "EXISTS (SELECT 1 FROM entity_tags et WHERE et.entity_type = ? AND et.entity_id = p.id AND et.tag_id = ?)")
		args = append(args, proxyRouteEntityType, filter.TagID)
	}

	whereClause := ""
	if len(where) > 0 {
		whereClause = "WHERE " + strings.Join(where, " AND ")
	}

	fromJoin := "FROM reverse_proxy_routes p LEFT JOIN services s ON s.id = p.service_id LEFT JOIN ip_allocations a ON a.id = s.ip_allocation_id"

	var total int
	countSQL := "SELECT COUNT(*) " + fromJoin + " " + whereClause
	if err := r.conn.QueryRowContext(ctx, countSQL, args...).Scan(&total); err != nil {
		return ReverseProxyRoutePageResult{}, fmt.Errorf("count filtered proxy routes: %w", err)
	}

	orderExpr := proxyRouteSortColumn(filter.SortBy)
	orderDir := "ASC"
	if strings.EqualFold(filter.SortDir, "desc") {
		orderDir = "DESC"
	}

	offset := (filter.Page - 1) * filter.PageSize
	pageArgs := append(append([]any{}, args...), filter.PageSize, offset)
	querySQL := fmt.Sprintf(
		"SELECT p.id, p.hostname, p.service_id, p.upstream_url, p.target_id, p.tls_mode, p.custom_directives, p.enabled, p.notes, p.created_at, p.updated_at %s %s ORDER BY %s %s, p.id ASC LIMIT ? OFFSET ?",
		fromJoin,
		whereClause,
		orderExpr,
		orderDir,
	)

	rows, err := r.conn.QueryContext(ctx, querySQL, pageArgs...)
	if err != nil {
		return ReverseProxyRoutePageResult{}, fmt.Errorf("query proxy routes page: %w", err)
	}
	defer func() {
		_ = rows.Close()
	}()

	items := make([]ReverseProxyRouteRecord, 0, filter.PageSize)
	for rows.Next() {
		var raw sqlc.ReverseProxyRoute
		if scanErr := rows.Scan(
			&raw.ID,
			&raw.Hostname,
			&raw.ServiceID,
			&raw.UpstreamUrl,
			&raw.TargetID,
			&raw.TlsMode,
			&raw.CustomDirectives,
			&raw.Enabled,
			&raw.Notes,
			&raw.CreatedAt,
			&raw.UpdatedAt,
		); scanErr != nil {
			return ReverseProxyRoutePageResult{}, fmt.Errorf("scan proxy route row: %w", scanErr)
		}
		rec, mapErr := mapReverseProxyRouteRow(raw)
		if mapErr != nil {
			return ReverseProxyRoutePageResult{}, mapErr
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return ReverseProxyRoutePageResult{}, fmt.Errorf("iterate proxy route rows: %w", err)
	}

	return ReverseProxyRoutePageResult{Items: items, Total: total}, nil
}

// UpdateReverseProxyRoute atomically updates a reverse proxy route and optionally replaces its assigned tags.
func (r *SQLiteInventoryRepository) UpdateReverseProxyRoute(ctx context.Context, route ReverseProxyRouteRecord, tagIDs []string, replaceTags bool) (ReverseProxyRouteRecord, error) {
	tx, err := r.conn.BeginTx(ctx, nil)
	if err != nil {
		return ReverseProxyRouteRecord{}, fmt.Errorf("begin update proxy route tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	qtx := r.queries.WithTx(tx)
	row, err := qtx.UpdateReverseProxyRoute(ctx, sqlc.UpdateReverseProxyRouteParams{
		Hostname:         route.Hostname,
		ServiceID:        nullableStringPtr(route.ServiceID),
		UpstreamUrl:      route.UpstreamURL,
		TargetID:         nullableStringPtr(route.TargetID),
		TlsMode:          route.TLSMode,
		CustomDirectives: route.CustomDirectives,
		Enabled:          boolToInt64(route.Enabled),
		Notes:            route.Notes,
		UpdatedAt:        route.UpdatedAt.UTC().Format(time.RFC3339Nano),
		ID:               route.ID,
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ReverseProxyRouteRecord{}, ErrNotFound
		}
		if isUniqueConstraintErr(err) {
			return ReverseProxyRouteRecord{}, ErrConflict
		}
		return ReverseProxyRouteRecord{}, fmt.Errorf("update proxy route: %w", err)
	}

	if replaceTags {
		if err := qtx.DeleteEntityTags(ctx, sqlc.DeleteEntityTagsParams{
			EntityType: proxyRouteEntityType,
			EntityID:   route.ID,
		}); err != nil {
			return ReverseProxyRouteRecord{}, fmt.Errorf("clear proxy route tags: %w", err)
		}
		if err := insertEntityTags(ctx, qtx, proxyRouteEntityType, route.ID, tagIDs); err != nil {
			return ReverseProxyRouteRecord{}, err
		}
	}

	if err := tx.Commit(); err != nil {
		return ReverseProxyRouteRecord{}, fmt.Errorf("commit update proxy route tx: %w", err)
	}
	return mapReverseProxyRouteRow(row)
}

// DeleteReverseProxyRoute removes a reverse proxy route and its polymorphic entity_tags rows atomically.
func (r *SQLiteInventoryRepository) DeleteReverseProxyRoute(ctx context.Context, id string) (bool, error) {
	tx, err := r.conn.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("begin delete proxy route tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	qtx := r.queries.WithTx(tx)
	if err := qtx.DeleteEntityTags(ctx, sqlc.DeleteEntityTagsParams{
		EntityType: proxyRouteEntityType,
		EntityID:   id,
	}); err != nil {
		return false, fmt.Errorf("delete proxy route entity tags: %w", err)
	}

	affected, err := qtx.DeleteReverseProxyRoute(ctx, id)
	if err != nil {
		return false, fmt.Errorf("delete proxy route: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("commit delete proxy route tx: %w", err)
	}
	return affected > 0, nil
}

func proxyRouteSortColumn(sortBy string) string {
	switch sortBy {
	case "target_id":
		return "LOWER(COALESCE(p.target_id, ''))"
	case "tls_mode":
		return "p.tls_mode"
	case "enabled":
		return "p.enabled"
	case "service_name":
		return "LOWER(COALESCE(s.name, ''))"
	case "updated_at":
		return "p.updated_at"
	default:
		return "LOWER(p.hostname)"
	}
}

func mapReverseProxyRouteRow(row sqlc.ReverseProxyRoute) (ReverseProxyRouteRecord, error) {
	createdAt, err := parseTimestamp(row.CreatedAt)
	if err != nil {
		return ReverseProxyRouteRecord{}, fmt.Errorf("parse proxy route created_at: %w", err)
	}
	updatedAt, err := parseTimestamp(row.UpdatedAt)
	if err != nil {
		return ReverseProxyRouteRecord{}, fmt.Errorf("parse proxy route updated_at: %w", err)
	}
	var serviceID *string
	if row.ServiceID.Valid && row.ServiceID.String != "" {
		v := row.ServiceID.String
		serviceID = &v
	}
	var targetID *string
	if row.TargetID.Valid && row.TargetID.String != "" {
		v := row.TargetID.String
		targetID = &v
	}
	return ReverseProxyRouteRecord{
		ID:               row.ID,
		Hostname:         row.Hostname,
		ServiceID:        serviceID,
		UpstreamURL:      row.UpstreamUrl,
		TargetID:         targetID,
		TLSMode:          row.TlsMode,
		CustomDirectives: row.CustomDirectives,
		Enabled:          row.Enabled != 0,
		Notes:            row.Notes,
		CreatedAt:        createdAt,
		UpdatedAt:        updatedAt,
	}, nil
}

func mapReverseProxyRouteRows(rows []sqlc.ReverseProxyRoute) ([]ReverseProxyRouteRecord, error) {
	out := make([]ReverseProxyRouteRecord, 0, len(rows))
	for _, row := range rows {
		rec, err := mapReverseProxyRouteRow(row)
		if err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, nil
}
