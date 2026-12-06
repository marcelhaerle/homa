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

// SubnetRecord represents a persisted network/VLAN CIDR subnet.
type SubnetRecord struct {
	ID            string
	Name          string
	VLANID        *int
	CIDR          string
	IPVersion     int
	Gateway       string
	DHCPStart     string
	DHCPEnd       string
	CountDHCPPool bool
	Description   string
	Notes         string
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// SubnetListFilter specifies server-side filtering, sorting, and pagination for subnet queries.
type SubnetListFilter struct {
	Search    string
	IPVersion int
	VLANID    *int
	TagID     string
	SortBy    string
	SortDir   string
	Page      int
	PageSize  int
}

// SubnetPageResult contains one page of subnets plus total count across all pages.
type SubnetPageResult struct {
	Items []SubnetRecord
	Total int
}

// IPAllocationRecord represents a persisted IP address allocation within a subnet.
type IPAllocationRecord struct {
	ID             string
	SubnetID       string
	Address        string
	AddressSort    string
	MACAddress     string
	AllocationType string
	Status         string
	NodeID         *string
	Notes          string
	Online         *bool
	LastSeenAt     *time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// IPAllocationListFilter specifies server-side filtering, sorting, and pagination for IPAM queries.
type IPAllocationListFilter struct {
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

// IPAllocationPageResult contains one page of IP allocations plus total count across all pages.
type IPAllocationPageResult struct {
	Items []IPAllocationRecord
	Total int
}

// CreateSubnet atomically inserts a subnet and its tag assignments.
func (r *SQLiteInventoryRepository) CreateSubnet(ctx context.Context, subnet SubnetRecord, tagIDs []string) (SubnetRecord, error) {
	tx, err := r.conn.BeginTx(ctx, nil)
	if err != nil {
		return SubnetRecord{}, fmt.Errorf("begin create subnet tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	qtx := r.queries.WithTx(tx)
	row, err := qtx.CreateSubnet(ctx, sqlc.CreateSubnetParams{
		ID:            subnet.ID,
		Name:          subnet.Name,
		VlanID:        nullableIntPtr(subnet.VLANID),
		Cidr:          subnet.CIDR,
		IpVersion:     int64(subnet.IPVersion),
		Gateway:       subnet.Gateway,
		DhcpStart:     subnet.DHCPStart,
		DhcpEnd:       subnet.DHCPEnd,
		CountDhcpPool: boolToInt64(subnet.CountDHCPPool),
		Description:   subnet.Description,
		Notes:         subnet.Notes,
		CreatedAt:     subnet.CreatedAt.UTC().Format(time.RFC3339Nano),
		UpdatedAt:     subnet.UpdatedAt.UTC().Format(time.RFC3339Nano),
	})
	if err != nil {
		return SubnetRecord{}, fmt.Errorf("create subnet: %w", err)
	}

	if err := insertEntityTags(ctx, qtx, subnetEntityType, row.ID, tagIDs); err != nil {
		return SubnetRecord{}, err
	}

	if err := tx.Commit(); err != nil {
		return SubnetRecord{}, fmt.Errorf("commit create subnet tx: %w", err)
	}
	return mapSubnetRow(row)
}

// GetSubnetByID loads a subnet by ID.
func (r *SQLiteInventoryRepository) GetSubnetByID(ctx context.Context, id string) (SubnetRecord, error) {
	row, err := r.queries.GetSubnetByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return SubnetRecord{}, ErrNotFound
		}
		return SubnetRecord{}, fmt.Errorf("get subnet: %w", err)
	}
	return mapSubnetRow(row)
}

// ListAllSubnets returns every subnet ordered by name.
func (r *SQLiteInventoryRepository) ListAllSubnets(ctx context.Context) ([]SubnetRecord, error) {
	rows, err := r.queries.ListAllSubnets(ctx)
	if err != nil {
		return nil, fmt.Errorf("list all subnets: %w", err)
	}
	return mapSubnetRows(rows)
}

// ListSubnetsPage queries a filtered, sorted, paginated slice of subnets.
func (r *SQLiteInventoryRepository) ListSubnetsPage(ctx context.Context, filter SubnetListFilter) (SubnetPageResult, error) {
	var where []string
	var args []any

	if filter.Search != "" {
		pattern := "%" + strings.ToLower(filter.Search) + "%"
		where = append(where, "(LOWER(s.name) LIKE ? OR LOWER(s.cidr) LIKE ? OR LOWER(s.gateway) LIKE ? OR LOWER(s.description) LIKE ? OR LOWER(s.notes) LIKE ?)")
		args = append(args, pattern, pattern, pattern, pattern, pattern)
	}
	if filter.IPVersion == 4 || filter.IPVersion == 6 {
		where = append(where, "s.ip_version = ?")
		args = append(args, filter.IPVersion)
	}
	if filter.VLANID != nil {
		where = append(where, "s.vlan_id = ?")
		args = append(args, *filter.VLANID)
	}
	if filter.TagID != "" {
		where = append(where, "EXISTS (SELECT 1 FROM entity_tags et WHERE et.entity_type = ? AND et.entity_id = s.id AND et.tag_id = ?)")
		args = append(args, subnetEntityType, filter.TagID)
	}

	whereClause := ""
	if len(where) > 0 {
		whereClause = "WHERE " + strings.Join(where, " AND ")
	}

	var total int
	countSQL := "SELECT COUNT(*) FROM subnets s " + whereClause
	if err := r.conn.QueryRowContext(ctx, countSQL, args...).Scan(&total); err != nil {
		return SubnetPageResult{}, fmt.Errorf("count filtered subnets: %w", err)
	}

	orderExpr := subnetSortColumn(filter.SortBy)
	orderDir := "ASC"
	if strings.EqualFold(filter.SortDir, "desc") {
		orderDir = "DESC"
	}

	offset := (filter.Page - 1) * filter.PageSize
	pageArgs := append(append([]any{}, args...), filter.PageSize, offset)
	querySQL := fmt.Sprintf(
		"SELECT s.id, s.name, s.vlan_id, s.cidr, s.ip_version, s.gateway, s.dhcp_start, s.dhcp_end, s.count_dhcp_pool, s.description, s.notes, s.created_at, s.updated_at FROM subnets s %s ORDER BY %s %s, s.id ASC LIMIT ? OFFSET ?",
		whereClause,
		orderExpr,
		orderDir,
	)

	rows, err := r.conn.QueryContext(ctx, querySQL, pageArgs...)
	if err != nil {
		return SubnetPageResult{}, fmt.Errorf("query subnets page: %w", err)
	}
	defer func() {
		_ = rows.Close()
	}()

	items := make([]SubnetRecord, 0, filter.PageSize)
	for rows.Next() {
		var raw sqlc.Subnet
		if scanErr := rows.Scan(
			&raw.ID,
			&raw.Name,
			&raw.VlanID,
			&raw.Cidr,
			&raw.IpVersion,
			&raw.Gateway,
			&raw.DhcpStart,
			&raw.DhcpEnd,
			&raw.CountDhcpPool,
			&raw.Description,
			&raw.Notes,
			&raw.CreatedAt,
			&raw.UpdatedAt,
		); scanErr != nil {
			return SubnetPageResult{}, fmt.Errorf("scan subnet row: %w", scanErr)
		}
		rec, mapErr := mapSubnetRow(raw)
		if mapErr != nil {
			return SubnetPageResult{}, mapErr
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return SubnetPageResult{}, fmt.Errorf("iterate subnet rows: %w", err)
	}

	return SubnetPageResult{Items: items, Total: total}, nil
}

// UpdateSubnet atomically updates a subnet and optionally replaces its assigned tags.
func (r *SQLiteInventoryRepository) UpdateSubnet(ctx context.Context, subnet SubnetRecord, tagIDs []string, replaceTags bool) (SubnetRecord, error) {
	tx, err := r.conn.BeginTx(ctx, nil)
	if err != nil {
		return SubnetRecord{}, fmt.Errorf("begin update subnet tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	qtx := r.queries.WithTx(tx)
	row, err := qtx.UpdateSubnet(ctx, sqlc.UpdateSubnetParams{
		Name:          subnet.Name,
		VlanID:        nullableIntPtr(subnet.VLANID),
		Cidr:          subnet.CIDR,
		IpVersion:     int64(subnet.IPVersion),
		Gateway:       subnet.Gateway,
		DhcpStart:     subnet.DHCPStart,
		DhcpEnd:       subnet.DHCPEnd,
		CountDhcpPool: boolToInt64(subnet.CountDHCPPool),
		Description:   subnet.Description,
		Notes:         subnet.Notes,
		UpdatedAt:     subnet.UpdatedAt.UTC().Format(time.RFC3339Nano),
		ID:            subnet.ID,
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return SubnetRecord{}, ErrNotFound
		}
		return SubnetRecord{}, fmt.Errorf("update subnet: %w", err)
	}

	if replaceTags {
		if err := qtx.DeleteEntityTags(ctx, sqlc.DeleteEntityTagsParams{
			EntityType: subnetEntityType,
			EntityID:   subnet.ID,
		}); err != nil {
			return SubnetRecord{}, fmt.Errorf("clear subnet tags: %w", err)
		}
		if err := insertEntityTags(ctx, qtx, subnetEntityType, subnet.ID, tagIDs); err != nil {
			return SubnetRecord{}, err
		}
	}

	if err := tx.Commit(); err != nil {
		return SubnetRecord{}, fmt.Errorf("commit update subnet tx: %w", err)
	}
	return mapSubnetRow(row)
}

// DeleteSubnet removes a subnet, its polymorphic entity_tags rows, and cascades IP allocations.
func (r *SQLiteInventoryRepository) DeleteSubnet(ctx context.Context, id string) (bool, error) {
	tx, err := r.conn.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("begin delete subnet tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	qtx := r.queries.WithTx(tx)
	if err := qtx.DeleteEntityTags(ctx, sqlc.DeleteEntityTagsParams{
		EntityType: subnetEntityType,
		EntityID:   id,
	}); err != nil {
		return false, fmt.Errorf("delete subnet entity tags: %w", err)
	}

	affected, err := qtx.DeleteSubnet(ctx, id)
	if err != nil {
		return false, fmt.Errorf("delete subnet: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("commit delete subnet tx: %w", err)
	}
	return affected > 0, nil
}

// CreateIPAllocation inserts a new IP allocation record.
func (r *SQLiteInventoryRepository) CreateIPAllocation(ctx context.Context, alloc IPAllocationRecord) (IPAllocationRecord, error) {
	row, err := r.queries.CreateIPAllocation(ctx, sqlc.CreateIPAllocationParams{
		ID:             alloc.ID,
		SubnetID:       alloc.SubnetID,
		Address:        alloc.Address,
		AddressSort:    alloc.AddressSort,
		MacAddress:     alloc.MACAddress,
		AllocationType: alloc.AllocationType,
		Status:         alloc.Status,
		NodeID:         nullableStringPtr(alloc.NodeID),
		Notes:          alloc.Notes,
		CreatedAt:      alloc.CreatedAt.UTC().Format(time.RFC3339Nano),
		UpdatedAt:      alloc.UpdatedAt.UTC().Format(time.RFC3339Nano),
	})
	if err != nil {
		if isUniqueConstraintErr(err) {
			return IPAllocationRecord{}, ErrConflict
		}
		return IPAllocationRecord{}, fmt.Errorf("create ip allocation: %w", err)
	}
	return mapIPAllocationRow(row)
}

// GetIPAllocationByID loads an IP allocation by ID.
func (r *SQLiteInventoryRepository) GetIPAllocationByID(ctx context.Context, id string) (IPAllocationRecord, error) {
	row, err := r.queries.GetIPAllocationByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return IPAllocationRecord{}, ErrNotFound
		}
		return IPAllocationRecord{}, fmt.Errorf("get ip allocation: %w", err)
	}
	return mapIPAllocationRow(row)
}

// ListIPAllocationsBySubnet returns all IP allocations belonging to subnetID in IP order.
func (r *SQLiteInventoryRepository) ListIPAllocationsBySubnet(ctx context.Context, subnetID string) ([]IPAllocationRecord, error) {
	rows, err := r.queries.ListIPAllocationsBySubnet(ctx, subnetID)
	if err != nil {
		return nil, fmt.Errorf("list ip allocations by subnet: %w", err)
	}
	return mapIPAllocationRows(rows)
}

// ListIPAllocationsByNode returns all IP allocations linked to nodeID in IP order.
func (r *SQLiteInventoryRepository) ListIPAllocationsByNode(ctx context.Context, nodeID string) ([]IPAllocationRecord, error) {
	rows, err := r.queries.ListIPAllocationsByNode(ctx, sql.NullString{String: nodeID, Valid: true})
	if err != nil {
		return nil, fmt.Errorf("list ip allocations by node: %w", err)
	}
	return mapIPAllocationRows(rows)
}

// ListAllIPAllocations returns every IP allocation ordered by numeric IP.
func (r *SQLiteInventoryRepository) ListAllIPAllocations(ctx context.Context) ([]IPAllocationRecord, error) {
	rows, err := r.queries.ListAllIPAllocations(ctx)
	if err != nil {
		return nil, fmt.Errorf("list all ip allocations: %w", err)
	}
	return mapIPAllocationRows(rows)
}

// ListIPAllocationsPage queries a filtered, sorted, paginated slice of IP allocations.
func (r *SQLiteInventoryRepository) ListIPAllocationsPage(ctx context.Context, filter IPAllocationListFilter) (IPAllocationPageResult, error) {
	var where []string
	var args []any

	if filter.SubnetID != "" {
		where = append(where, "a.subnet_id = ?")
		args = append(args, filter.SubnetID)
	}
	if filter.NodeID != "" {
		where = append(where, "a.node_id = ?")
		args = append(args, filter.NodeID)
	}
	if filter.Status != "" {
		where = append(where, "a.status = ?")
		args = append(args, filter.Status)
	}
	if filter.AllocationType != "" {
		where = append(where, "a.allocation_type = ?")
		args = append(args, filter.AllocationType)
	}
	if filter.Search != "" {
		lowerSearch := strings.ToLower(filter.Search)
		pattern := "%" + lowerSearch + "%"
		macCompact := strings.NewReplacer(":", "", "-", "", ".", "").Replace(lowerSearch)
		if macCompact != "" && macCompact != lowerSearch {
			macPattern := "%" + macCompact + "%"
			where = append(where, "(LOWER(a.address) LIKE ? OR LOWER(a.mac_address) LIKE ? OR REPLACE(a.mac_address, ':', '') LIKE ? OR LOWER(a.notes) LIKE ? OR LOWER(COALESCE(n.name, '')) LIKE ?)")
			args = append(args, pattern, pattern, macPattern, pattern, pattern)
		} else {
			where = append(where, "(LOWER(a.address) LIKE ? OR LOWER(a.mac_address) LIKE ? OR LOWER(a.notes) LIKE ? OR LOWER(COALESCE(n.name, '')) LIKE ?)")
			args = append(args, pattern, pattern, pattern, pattern)
		}
	}

	whereClause := ""
	if len(where) > 0 {
		whereClause = "WHERE " + strings.Join(where, " AND ")
	}

	fromJoin := "FROM ip_allocations a LEFT JOIN nodes n ON n.id = a.node_id"

	var total int
	countSQL := "SELECT COUNT(*) " + fromJoin + " " + whereClause
	if err := r.conn.QueryRowContext(ctx, countSQL, args...).Scan(&total); err != nil {
		return IPAllocationPageResult{}, fmt.Errorf("count filtered ip allocations: %w", err)
	}

	orderExpr := ipAllocationSortColumn(filter.SortBy)
	orderDir := "ASC"
	if strings.EqualFold(filter.SortDir, "desc") {
		orderDir = "DESC"
	}

	offset := (filter.Page - 1) * filter.PageSize
	pageArgs := append(append([]any{}, args...), filter.PageSize, offset)
	querySQL := fmt.Sprintf(
		"SELECT a.id, a.subnet_id, a.address, a.address_sort, a.mac_address, a.allocation_type, a.status, a.node_id, a.notes, a.created_at, a.updated_at, a.online, a.last_seen_at %s %s ORDER BY %s %s, a.id ASC LIMIT ? OFFSET ?",
		fromJoin,
		whereClause,
		orderExpr,
		orderDir,
	)

	rows, err := r.conn.QueryContext(ctx, querySQL, pageArgs...)
	if err != nil {
		return IPAllocationPageResult{}, fmt.Errorf("query ip allocations page: %w", err)
	}
	defer func() {
		_ = rows.Close()
	}()

	items := make([]IPAllocationRecord, 0, filter.PageSize)
	for rows.Next() {
		var raw sqlc.IpAllocation
		if scanErr := rows.Scan(
			&raw.ID,
			&raw.SubnetID,
			&raw.Address,
			&raw.AddressSort,
			&raw.MacAddress,
			&raw.AllocationType,
			&raw.Status,
			&raw.NodeID,
			&raw.Notes,
			&raw.CreatedAt,
			&raw.UpdatedAt,
			&raw.Online,
			&raw.LastSeenAt,
		); scanErr != nil {
			return IPAllocationPageResult{}, fmt.Errorf("scan ip allocation row: %w", scanErr)
		}
		rec, mapErr := mapIPAllocationRow(raw)
		if mapErr != nil {
			return IPAllocationPageResult{}, mapErr
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return IPAllocationPageResult{}, fmt.Errorf("iterate ip allocation rows: %w", err)
	}

	return IPAllocationPageResult{Items: items, Total: total}, nil
}

// UpdateIPAllocation updates an existing IP allocation.
func (r *SQLiteInventoryRepository) UpdateIPAllocation(ctx context.Context, alloc IPAllocationRecord) (IPAllocationRecord, error) {
	row, err := r.queries.UpdateIPAllocation(ctx, sqlc.UpdateIPAllocationParams{
		Address:        alloc.Address,
		AddressSort:    alloc.AddressSort,
		MacAddress:     alloc.MACAddress,
		AllocationType: alloc.AllocationType,
		Status:         alloc.Status,
		NodeID:         nullableStringPtr(alloc.NodeID),
		Notes:          alloc.Notes,
		UpdatedAt:      alloc.UpdatedAt.UTC().Format(time.RFC3339Nano),
		ID:             alloc.ID,
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return IPAllocationRecord{}, ErrNotFound
		}
		if isUniqueConstraintErr(err) {
			return IPAllocationRecord{}, ErrConflict
		}
		return IPAllocationRecord{}, fmt.Errorf("update ip allocation: %w", err)
	}
	return mapIPAllocationRow(row)
}

// UpdateIPAllocationTelemetry records scan-observed online state and last_seen_at without mutating operator fields.
func (r *SQLiteInventoryRepository) UpdateIPAllocationTelemetry(ctx context.Context, id string, online bool, lastSeenAt *time.Time) error {
	if err := r.queries.UpdateIPAllocationTelemetry(ctx, sqlc.UpdateIPAllocationTelemetryParams{
		Online:     sql.NullInt64{Int64: boolToInt64(online), Valid: true},
		LastSeenAt: nullableTimePtr(lastSeenAt),
		ID:         id,
	}); err != nil {
		return fmt.Errorf("update ip allocation telemetry: %w", err)
	}
	return nil
}

// DeleteIPAllocation removes an IP allocation by ID.
func (r *SQLiteInventoryRepository) DeleteIPAllocation(ctx context.Context, id string) (bool, error) {
	affected, err := r.queries.DeleteIPAllocation(ctx, id)
	if err != nil {
		return false, fmt.Errorf("delete ip allocation: %w", err)
	}
	return affected > 0, nil
}

func subnetSortColumn(sortBy string) string {
	switch sortBy {
	case "cidr":
		return "s.cidr"
	case "vlan_id":
		return "COALESCE(s.vlan_id, 999999)"
	case "ip_version":
		return "s.ip_version"
	case "updated_at":
		return "s.updated_at"
	default:
		return "LOWER(s.name)"
	}
}

func ipAllocationSortColumn(sortBy string) string {
	switch sortBy {
	case "allocation_type":
		return "a.allocation_type"
	case "status":
		return "a.status"
	case "mac_address":
		return "a.mac_address"
	case "updated_at":
		return "a.updated_at"
	default:
		return "a.address_sort"
	}
}

func mapSubnetRow(row sqlc.Subnet) (SubnetRecord, error) {
	createdAt, err := parseTimestamp(row.CreatedAt)
	if err != nil {
		return SubnetRecord{}, fmt.Errorf("parse subnet created_at: %w", err)
	}
	updatedAt, err := parseTimestamp(row.UpdatedAt)
	if err != nil {
		return SubnetRecord{}, fmt.Errorf("parse subnet updated_at: %w", err)
	}
	var vlanID *int
	if row.VlanID.Valid {
		v := int(row.VlanID.Int64)
		vlanID = &v
	}
	return SubnetRecord{
		ID:            row.ID,
		Name:          row.Name,
		VLANID:        vlanID,
		CIDR:          row.Cidr,
		IPVersion:     int(row.IpVersion),
		Gateway:       row.Gateway,
		DHCPStart:     row.DhcpStart,
		DHCPEnd:       row.DhcpEnd,
		CountDHCPPool: row.CountDhcpPool != 0,
		Description:   row.Description,
		Notes:         row.Notes,
		CreatedAt:     createdAt,
		UpdatedAt:     updatedAt,
	}, nil
}

func mapSubnetRows(rows []sqlc.Subnet) ([]SubnetRecord, error) {
	out := make([]SubnetRecord, 0, len(rows))
	for _, row := range rows {
		rec, err := mapSubnetRow(row)
		if err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, nil
}

func mapIPAllocationRow(row sqlc.IpAllocation) (IPAllocationRecord, error) {
	createdAt, err := parseTimestamp(row.CreatedAt)
	if err != nil {
		return IPAllocationRecord{}, fmt.Errorf("parse ip allocation created_at: %w", err)
	}
	updatedAt, err := parseTimestamp(row.UpdatedAt)
	if err != nil {
		return IPAllocationRecord{}, fmt.Errorf("parse ip allocation updated_at: %w", err)
	}
	var nodeID *string
	if row.NodeID.Valid && row.NodeID.String != "" {
		v := row.NodeID.String
		nodeID = &v
	}
	lastSeenAt, err := parseOptionalTime(row.LastSeenAt)
	if err != nil {
		return IPAllocationRecord{}, fmt.Errorf("parse ip allocation last_seen_at: %w", err)
	}
	return IPAllocationRecord{
		ID:             row.ID,
		SubnetID:       row.SubnetID,
		Address:        row.Address,
		AddressSort:    row.AddressSort,
		MACAddress:     row.MacAddress,
		AllocationType: row.AllocationType,
		Status:         row.Status,
		NodeID:         nodeID,
		Notes:          row.Notes,
		Online:         nullInt64ToBoolPtr(row.Online),
		LastSeenAt:     lastSeenAt,
		CreatedAt:      createdAt,
		UpdatedAt:      updatedAt,
	}, nil
}

func mapIPAllocationRows(rows []sqlc.IpAllocation) ([]IPAllocationRecord, error) {
	out := make([]IPAllocationRecord, 0, len(rows))
	for _, row := range rows {
		rec, err := mapIPAllocationRow(row)
		if err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, nil
}

func nullableIntPtr(v *int) sql.NullInt64 {
	if v == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: int64(*v), Valid: true}
}
