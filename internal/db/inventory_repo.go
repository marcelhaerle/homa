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

// ErrConflict indicates a uniqueness constraint violation (e.g. duplicate slug).
var ErrConflict = errors.New("record already exists")

const (
	nodeEntityType       = "node"
	subnetEntityType     = "subnet"
	serviceEntityType    = "service"
	dnsZoneEntityType    = "dns_zone"
	proxyRouteEntityType = "proxy_route"
)

// TagRecord represents a persisted shared tag.
type TagRecord struct {
	ID        string
	Name      string
	Slug      string
	Color     string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// NodeRecord represents a persisted inventory node.
type NodeRecord struct {
	ID           string
	Name         string
	NodeType     string
	Status       string
	ParentNodeID *string
	Notes        string
	Online       *bool
	LastSeenAt   *time.Time
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// NodeListFilter specifies server-side filtering, sorting, and pagination for node queries.
type NodeListFilter struct {
	Search   string
	NodeType string
	Status   string
	TagID    string
	ParentID string // "" = any, "root" = top-level only, otherwise parent node UUID
	SortBy   string
	SortDir  string
	Page     int
	PageSize int
}

// NodePageResult contains one page of nodes plus total count across all pages.
type NodePageResult struct {
	Items []NodeRecord
	Total int
}

// InventoryRepository abstracts persistence for nodes, shared tags, and entity tag assignments.
type InventoryRepository interface {
	CreateTag(ctx context.Context, tag TagRecord) (TagRecord, error)
	ListTags(ctx context.Context) ([]TagRecord, error)
	GetTagByID(ctx context.Context, id string) (TagRecord, error)
	UpdateTag(ctx context.Context, tag TagRecord) (TagRecord, error)
	DeleteTag(ctx context.Context, id string) (bool, error)

	CreateNode(ctx context.Context, node NodeRecord, tagIDs []string) (NodeRecord, error)
	GetNodeByID(ctx context.Context, id string) (NodeRecord, error)
	ListAllNodes(ctx context.Context) ([]NodeRecord, error)
	ListChildNodes(ctx context.Context, parentID string) ([]NodeRecord, error)
	ListNodesPage(ctx context.Context, filter NodeListFilter) (NodePageResult, error)
	UpdateNode(ctx context.Context, node NodeRecord, tagIDs []string, replaceTags bool) (NodeRecord, error)
	UpdateNodeTelemetry(ctx context.Context, id string, online bool, lastSeenAt *time.Time) error
	DeleteNode(ctx context.Context, id string) (bool, error)

	ListTagsForEntity(ctx context.Context, entityType, entityID string) ([]TagRecord, error)
	ListEntityTagsByType(ctx context.Context, entityType string) (map[string][]TagRecord, error)

	CreateSubnet(ctx context.Context, subnet SubnetRecord, tagIDs []string) (SubnetRecord, error)
	GetSubnetByID(ctx context.Context, id string) (SubnetRecord, error)
	ListAllSubnets(ctx context.Context) ([]SubnetRecord, error)
	ListSubnetsPage(ctx context.Context, filter SubnetListFilter) (SubnetPageResult, error)
	UpdateSubnet(ctx context.Context, subnet SubnetRecord, tagIDs []string, replaceTags bool) (SubnetRecord, error)
	DeleteSubnet(ctx context.Context, id string) (bool, error)

	CreateIPAllocation(ctx context.Context, alloc IPAllocationRecord) (IPAllocationRecord, error)
	GetIPAllocationByID(ctx context.Context, id string) (IPAllocationRecord, error)
	ListIPAllocationsBySubnet(ctx context.Context, subnetID string) ([]IPAllocationRecord, error)
	ListIPAllocationsByNode(ctx context.Context, nodeID string) ([]IPAllocationRecord, error)
	ListAllIPAllocations(ctx context.Context) ([]IPAllocationRecord, error)
	ListIPAllocationsPage(ctx context.Context, filter IPAllocationListFilter) (IPAllocationPageResult, error)
	UpdateIPAllocation(ctx context.Context, alloc IPAllocationRecord) (IPAllocationRecord, error)
	UpdateIPAllocationTelemetry(ctx context.Context, id string, online bool, lastSeenAt *time.Time) error
	DeleteIPAllocation(ctx context.Context, id string) (bool, error)

	CreateService(ctx context.Context, svc ServiceRecord, tagIDs []string) (ServiceRecord, error)
	GetServiceByID(ctx context.Context, id string) (ServiceRecord, error)
	ListAllServices(ctx context.Context) ([]ServiceRecord, error)
	ListServicesByNode(ctx context.Context, nodeID string) ([]ServiceRecord, error)
	ListServicesByIPAllocation(ctx context.Context, ipAllocationID string) ([]ServiceRecord, error)
	ListDistinctServiceAppTypes(ctx context.Context) ([]string, error)
	ListServicesPage(ctx context.Context, filter ServiceListFilter) (ServicePageResult, error)
	UpdateService(ctx context.Context, svc ServiceRecord, tagIDs []string, replaceTags bool) (ServiceRecord, error)
	UpdateServiceTelemetry(ctx context.Context, id string, online bool, lastSeenAt *time.Time) error
	DeleteService(ctx context.Context, id string) (bool, error)

	CreateDNSZone(ctx context.Context, zone DNSZoneRecord, tagIDs []string) (DNSZoneRecord, error)
	GetDNSZoneByID(ctx context.Context, id string) (DNSZoneRecord, error)
	ListAllDNSZones(ctx context.Context) ([]DNSZoneRecord, error)
	ListDNSZonesPage(ctx context.Context, filter DNSZoneListFilter) (DNSZonePageResult, error)
	UpdateDNSZone(ctx context.Context, zone DNSZoneRecord, tagIDs []string, replaceTags bool) (DNSZoneRecord, error)
	DeleteDNSZone(ctx context.Context, id string) (bool, error)

	CreateDNSRecord(ctx context.Context, rec DNSRecordRow) (DNSRecordRow, error)
	GetDNSRecordByID(ctx context.Context, id string) (DNSRecordRow, error)
	ListAllDNSRecords(ctx context.Context) ([]DNSRecordRow, error)
	ListDNSRecordsByZone(ctx context.Context, zoneID string) ([]DNSRecordRow, error)
	ListDNSRecordsByIPAllocation(ctx context.Context, ipAllocationID string) ([]DNSRecordRow, error)
	ListDNSRecordsByService(ctx context.Context, serviceID string) ([]DNSRecordRow, error)
	ListDNSRecordsPage(ctx context.Context, filter DNSRecordListFilter) (DNSRecordPageResult, error)
	UpdateDNSRecord(ctx context.Context, rec DNSRecordRow) (DNSRecordRow, error)
	DeleteDNSRecord(ctx context.Context, id string) (bool, error)

	CreateReverseProxyRoute(ctx context.Context, route ReverseProxyRouteRecord, tagIDs []string) (ReverseProxyRouteRecord, error)
	GetReverseProxyRouteByID(ctx context.Context, id string) (ReverseProxyRouteRecord, error)
	ListAllReverseProxyRoutes(ctx context.Context) ([]ReverseProxyRouteRecord, error)
	ListReverseProxyRoutesByService(ctx context.Context, serviceID string) ([]ReverseProxyRouteRecord, error)
	ListReverseProxyRoutesPage(ctx context.Context, filter ReverseProxyRouteListFilter) (ReverseProxyRoutePageResult, error)
	UpdateReverseProxyRoute(ctx context.Context, route ReverseProxyRouteRecord, tagIDs []string, replaceTags bool) (ReverseProxyRouteRecord, error)
	DeleteReverseProxyRoute(ctx context.Context, id string) (bool, error)
}

// SQLiteInventoryRepository implements InventoryRepository against SQLite.
type SQLiteInventoryRepository struct {
	conn    *sql.DB
	queries *sqlc.Queries
}

// NewSQLiteInventoryRepository constructs a SQLite-backed InventoryRepository.
func NewSQLiteInventoryRepository(conn *sql.DB) *SQLiteInventoryRepository {
	return &SQLiteInventoryRepository{
		conn:    conn,
		queries: sqlc.New(conn),
	}
}

// CreateTag persists a new shared tag.
func (r *SQLiteInventoryRepository) CreateTag(ctx context.Context, tag TagRecord) (TagRecord, error) {
	row, err := r.queries.CreateTag(ctx, sqlc.CreateTagParams{
		ID:        tag.ID,
		Name:      tag.Name,
		Slug:      tag.Slug,
		Color:     tag.Color,
		CreatedAt: tag.CreatedAt.UTC().Format(time.RFC3339Nano),
		UpdatedAt: tag.UpdatedAt.UTC().Format(time.RFC3339Nano),
	})
	if err != nil {
		if isUniqueConstraintErr(err) {
			return TagRecord{}, ErrConflict
		}
		return TagRecord{}, fmt.Errorf("create tag: %w", err)
	}
	return mapTagRow(row)
}

// ListTags returns all shared tags ordered by name.
func (r *SQLiteInventoryRepository) ListTags(ctx context.Context) ([]TagRecord, error) {
	rows, err := r.queries.ListTags(ctx)
	if err != nil {
		return nil, fmt.Errorf("list tags: %w", err)
	}
	return mapTagRows(rows)
}

// GetTagByID loads a tag by ID.
func (r *SQLiteInventoryRepository) GetTagByID(ctx context.Context, id string) (TagRecord, error) {
	row, err := r.queries.GetTagByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return TagRecord{}, ErrNotFound
		}
		return TagRecord{}, fmt.Errorf("get tag: %w", err)
	}
	return mapTagRow(row)
}

// UpdateTag updates a shared tag's name, slug, and color.
func (r *SQLiteInventoryRepository) UpdateTag(ctx context.Context, tag TagRecord) (TagRecord, error) {
	row, err := r.queries.UpdateTag(ctx, sqlc.UpdateTagParams{
		Name:      tag.Name,
		Slug:      tag.Slug,
		Color:     tag.Color,
		UpdatedAt: tag.UpdatedAt.UTC().Format(time.RFC3339Nano),
		ID:        tag.ID,
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return TagRecord{}, ErrNotFound
		}
		if isUniqueConstraintErr(err) {
			return TagRecord{}, ErrConflict
		}
		return TagRecord{}, fmt.Errorf("update tag: %w", err)
	}
	return mapTagRow(row)
}

// DeleteTag removes a shared tag (and cascades removal from entity_tags).
func (r *SQLiteInventoryRepository) DeleteTag(ctx context.Context, id string) (bool, error) {
	affected, err := r.queries.DeleteTag(ctx, id)
	if err != nil {
		return false, fmt.Errorf("delete tag: %w", err)
	}
	return affected > 0, nil
}

// CreateNode atomically inserts a node and its tag assignments.
func (r *SQLiteInventoryRepository) CreateNode(ctx context.Context, node NodeRecord, tagIDs []string) (NodeRecord, error) {
	tx, err := r.conn.BeginTx(ctx, nil)
	if err != nil {
		return NodeRecord{}, fmt.Errorf("begin create node tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	qtx := r.queries.WithTx(tx)
	row, err := qtx.CreateNode(ctx, sqlc.CreateNodeParams{
		ID:           node.ID,
		Name:         node.Name,
		NodeType:     node.NodeType,
		Status:       node.Status,
		ParentNodeID: nullableStringPtr(node.ParentNodeID),
		Notes:        node.Notes,
		CreatedAt:    node.CreatedAt.UTC().Format(time.RFC3339Nano),
		UpdatedAt:    node.UpdatedAt.UTC().Format(time.RFC3339Nano),
	})
	if err != nil {
		return NodeRecord{}, fmt.Errorf("create node: %w", err)
	}

	if err := insertEntityTags(ctx, qtx, nodeEntityType, row.ID, tagIDs); err != nil {
		return NodeRecord{}, err
	}

	if err := tx.Commit(); err != nil {
		return NodeRecord{}, fmt.Errorf("commit create node tx: %w", err)
	}
	return mapNodeRow(row)
}

// GetNodeByID loads a node by ID.
func (r *SQLiteInventoryRepository) GetNodeByID(ctx context.Context, id string) (NodeRecord, error) {
	row, err := r.queries.GetNodeByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return NodeRecord{}, ErrNotFound
		}
		return NodeRecord{}, fmt.Errorf("get node: %w", err)
	}
	return mapNodeRow(row)
}

// ListAllNodes returns every node ordered by name.
func (r *SQLiteInventoryRepository) ListAllNodes(ctx context.Context) ([]NodeRecord, error) {
	rows, err := r.queries.ListAllNodes(ctx)
	if err != nil {
		return nil, fmt.Errorf("list all nodes: %w", err)
	}
	return mapNodeRows(rows)
}

// ListChildNodes returns direct children of parentID ordered by name.
func (r *SQLiteInventoryRepository) ListChildNodes(ctx context.Context, parentID string) ([]NodeRecord, error) {
	rows, err := r.queries.ListChildNodes(ctx, sql.NullString{String: parentID, Valid: true})
	if err != nil {
		return nil, fmt.Errorf("list child nodes: %w", err)
	}
	return mapNodeRows(rows)
}

// ListNodesPage queries a filtered, sorted, paginated slice of nodes.
func (r *SQLiteInventoryRepository) ListNodesPage(ctx context.Context, filter NodeListFilter) (NodePageResult, error) {
	var where []string
	var args []any

	if filter.Search != "" {
		pattern := "%" + strings.ToLower(filter.Search) + "%"
		where = append(where, "(LOWER(n.name) LIKE ? OR LOWER(n.notes) LIKE ?)")
		args = append(args, pattern, pattern)
	}
	if filter.NodeType != "" {
		where = append(where, "n.node_type = ?")
		args = append(args, filter.NodeType)
	}
	if filter.Status != "" {
		where = append(where, "n.status = ?")
		args = append(args, filter.Status)
	}
	if filter.TagID != "" {
		where = append(where, "EXISTS (SELECT 1 FROM entity_tags et WHERE et.entity_type = ? AND et.entity_id = n.id AND et.tag_id = ?)")
		args = append(args, nodeEntityType, filter.TagID)
	}
	switch filter.ParentID {
	case "":
		// Any parent.
	case "root":
		where = append(where, "n.parent_node_id IS NULL")
	default:
		where = append(where, "n.parent_node_id = ?")
		args = append(args, filter.ParentID)
	}

	whereClause := ""
	if len(where) > 0 {
		whereClause = "WHERE " + strings.Join(where, " AND ")
	}

	var total int
	countSQL := "SELECT COUNT(*) FROM nodes n " + whereClause
	if err := r.conn.QueryRowContext(ctx, countSQL, args...).Scan(&total); err != nil {
		return NodePageResult{}, fmt.Errorf("count filtered nodes: %w", err)
	}

	orderExpr := nodeSortColumn(filter.SortBy)
	orderDir := "ASC"
	if strings.EqualFold(filter.SortDir, "desc") {
		orderDir = "DESC"
	}

	offset := (filter.Page - 1) * filter.PageSize
	pageArgs := append(append([]any{}, args...), filter.PageSize, offset)
	querySQL := fmt.Sprintf(
		"SELECT n.id, n.name, n.node_type, n.status, n.parent_node_id, n.notes, n.created_at, n.updated_at, n.online, n.last_seen_at FROM nodes n %s ORDER BY %s %s, n.id ASC LIMIT ? OFFSET ?",
		whereClause,
		orderExpr,
		orderDir,
	)

	rows, err := r.conn.QueryContext(ctx, querySQL, pageArgs...)
	if err != nil {
		return NodePageResult{}, fmt.Errorf("query nodes page: %w", err)
	}
	defer func() {
		_ = rows.Close()
	}()

	items := make([]NodeRecord, 0, filter.PageSize)
	for rows.Next() {
		var raw sqlc.Node
		if scanErr := rows.Scan(
			&raw.ID,
			&raw.Name,
			&raw.NodeType,
			&raw.Status,
			&raw.ParentNodeID,
			&raw.Notes,
			&raw.CreatedAt,
			&raw.UpdatedAt,
			&raw.Online,
			&raw.LastSeenAt,
		); scanErr != nil {
			return NodePageResult{}, fmt.Errorf("scan node row: %w", scanErr)
		}
		rec, mapErr := mapNodeRow(raw)
		if mapErr != nil {
			return NodePageResult{}, mapErr
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return NodePageResult{}, fmt.Errorf("iterate node rows: %w", err)
	}

	return NodePageResult{Items: items, Total: total}, nil
}

// UpdateNode atomically updates a node and optionally replaces its assigned tags.
func (r *SQLiteInventoryRepository) UpdateNode(ctx context.Context, node NodeRecord, tagIDs []string, replaceTags bool) (NodeRecord, error) {
	tx, err := r.conn.BeginTx(ctx, nil)
	if err != nil {
		return NodeRecord{}, fmt.Errorf("begin update node tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	qtx := r.queries.WithTx(tx)
	row, err := qtx.UpdateNode(ctx, sqlc.UpdateNodeParams{
		Name:         node.Name,
		NodeType:     node.NodeType,
		Status:       node.Status,
		ParentNodeID: nullableStringPtr(node.ParentNodeID),
		Notes:        node.Notes,
		UpdatedAt:    node.UpdatedAt.UTC().Format(time.RFC3339Nano),
		ID:           node.ID,
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return NodeRecord{}, ErrNotFound
		}
		return NodeRecord{}, fmt.Errorf("update node: %w", err)
	}

	if replaceTags {
		if err := qtx.DeleteEntityTags(ctx, sqlc.DeleteEntityTagsParams{
			EntityType: nodeEntityType,
			EntityID:   node.ID,
		}); err != nil {
			return NodeRecord{}, fmt.Errorf("clear node tags: %w", err)
		}
		if err := insertEntityTags(ctx, qtx, nodeEntityType, node.ID, tagIDs); err != nil {
			return NodeRecord{}, err
		}
	}

	if err := tx.Commit(); err != nil {
		return NodeRecord{}, fmt.Errorf("commit update node tx: %w", err)
	}
	return mapNodeRow(row)
}

// UpdateNodeTelemetry records scan-observed online state and last_seen_at without mutating operator fields.
func (r *SQLiteInventoryRepository) UpdateNodeTelemetry(ctx context.Context, id string, online bool, lastSeenAt *time.Time) error {
	if err := r.queries.UpdateNodeTelemetry(ctx, sqlc.UpdateNodeTelemetryParams{
		Online:     sql.NullInt64{Int64: boolToInt64(online), Valid: true},
		LastSeenAt: nullableTimePtr(lastSeenAt),
		ID:         id,
	}); err != nil {
		return fmt.Errorf("update node telemetry: %w", err)
	}
	return nil
}

// DeleteNode removes a node and its polymorphic entity_tags rows atomically.
func (r *SQLiteInventoryRepository) DeleteNode(ctx context.Context, id string) (bool, error) {
	tx, err := r.conn.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("begin delete node tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	qtx := r.queries.WithTx(tx)
	nodeServices, err := qtx.ListServicesByNode(ctx, id)
	if err != nil {
		return false, fmt.Errorf("list services for node delete: %w", err)
	}
	for _, svc := range nodeServices {
		if err := qtx.DeleteEntityTags(ctx, sqlc.DeleteEntityTagsParams{
			EntityType: serviceEntityType,
			EntityID:   svc.ID,
		}); err != nil {
			return false, fmt.Errorf("delete cascaded service entity tags: %w", err)
		}
	}

	if err := qtx.DeleteEntityTags(ctx, sqlc.DeleteEntityTagsParams{
		EntityType: nodeEntityType,
		EntityID:   id,
	}); err != nil {
		return false, fmt.Errorf("delete node entity tags: %w", err)
	}

	affected, err := qtx.DeleteNode(ctx, id)
	if err != nil {
		return false, fmt.Errorf("delete node: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("commit delete node tx: %w", err)
	}
	return affected > 0, nil
}

// ListTagsForEntity returns all tags attached to a specific entity.
func (r *SQLiteInventoryRepository) ListTagsForEntity(ctx context.Context, entityType, entityID string) ([]TagRecord, error) {
	rows, err := r.queries.ListTagsForEntity(ctx, sqlc.ListTagsForEntityParams{
		EntityType: entityType,
		EntityID:   entityID,
	})
	if err != nil {
		return nil, fmt.Errorf("list entity tags: %w", err)
	}
	return mapTagRows(rows)
}

// ListEntityTagsByType loads all tag assignments for an entity type keyed by entity ID.
func (r *SQLiteInventoryRepository) ListEntityTagsByType(ctx context.Context, entityType string) (map[string][]TagRecord, error) {
	rows, err := r.queries.ListAllEntityTagsByType(ctx, entityType)
	if err != nil {
		return nil, fmt.Errorf("list all entity tags: %w", err)
	}
	grouped := make(map[string][]TagRecord)
	for _, row := range rows {
		rec, mapErr := mapTagRow(sqlc.Tag{
			ID:        row.ID,
			Name:      row.Name,
			Slug:      row.Slug,
			Color:     row.Color,
			CreatedAt: row.CreatedAt,
			UpdatedAt: row.UpdatedAt,
		})
		if mapErr != nil {
			return nil, mapErr
		}
		grouped[row.EntityID] = append(grouped[row.EntityID], rec)
	}
	return grouped, nil
}

func nodeSortColumn(sortBy string) string {
	switch sortBy {
	case "node_type":
		return "n.node_type"
	case "status":
		return "n.status"
	case "created_at":
		return "n.created_at"
	case "updated_at":
		return "n.updated_at"
	default:
		return "LOWER(n.name)"
	}
}

func insertEntityTags(ctx context.Context, qtx *sqlc.Queries, entityType, entityID string, tagIDs []string) error {
	for _, tagID := range tagIDs {
		if err := qtx.InsertEntityTag(ctx, sqlc.InsertEntityTagParams{
			EntityType: entityType,
			EntityID:   entityID,
			TagID:      tagID,
		}); err != nil {
			return fmt.Errorf("assign tag %q to %s: %w", tagID, entityType, err)
		}
	}
	return nil
}

func mapTagRows(rows []sqlc.Tag) ([]TagRecord, error) {
	tags := make([]TagRecord, 0, len(rows))
	for _, row := range rows {
		rec, err := mapTagRow(row)
		if err != nil {
			return nil, err
		}
		tags = append(tags, rec)
	}
	return tags, nil
}

func mapTagRow(row sqlc.Tag) (TagRecord, error) {
	createdAt, err := parseTimestamp(row.CreatedAt)
	if err != nil {
		return TagRecord{}, fmt.Errorf("parse tag created_at: %w", err)
	}
	updatedAt, err := parseTimestamp(row.UpdatedAt)
	if err != nil {
		return TagRecord{}, fmt.Errorf("parse tag updated_at: %w", err)
	}
	return TagRecord{
		ID:        row.ID,
		Name:      row.Name,
		Slug:      row.Slug,
		Color:     row.Color,
		CreatedAt: createdAt,
		UpdatedAt: updatedAt,
	}, nil
}

func mapNodeRow(row sqlc.Node) (NodeRecord, error) {
	createdAt, err := parseTimestamp(row.CreatedAt)
	if err != nil {
		return NodeRecord{}, fmt.Errorf("parse node created_at: %w", err)
	}
	updatedAt, err := parseTimestamp(row.UpdatedAt)
	if err != nil {
		return NodeRecord{}, fmt.Errorf("parse node updated_at: %w", err)
	}
	var parentID *string
	if row.ParentNodeID.Valid && row.ParentNodeID.String != "" {
		v := row.ParentNodeID.String
		parentID = &v
	}
	lastSeenAt, err := parseOptionalTime(row.LastSeenAt)
	if err != nil {
		return NodeRecord{}, fmt.Errorf("parse node last_seen_at: %w", err)
	}
	return NodeRecord{
		ID:           row.ID,
		Name:         row.Name,
		NodeType:     row.NodeType,
		Status:       row.Status,
		ParentNodeID: parentID,
		Notes:        row.Notes,
		Online:       nullInt64ToBoolPtr(row.Online),
		LastSeenAt:   lastSeenAt,
		CreatedAt:    createdAt,
		UpdatedAt:    updatedAt,
	}, nil
}

func nullInt64ToBoolPtr(v sql.NullInt64) *bool {
	if !v.Valid {
		return nil
	}
	b := v.Int64 != 0
	return &b
}

func mapNodeRows(rows []sqlc.Node) ([]NodeRecord, error) {
	out := make([]NodeRecord, 0, len(rows))
	for _, row := range rows {
		rec, err := mapNodeRow(row)
		if err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, nil
}

func nullableStringPtr(s *string) sql.NullString {
	if s == nil || *s == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: *s, Valid: true}
}
