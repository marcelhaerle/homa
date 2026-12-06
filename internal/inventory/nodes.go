package inventory

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"homa/internal/db"
)

// NodeType categorizes the infrastructure role of a homelab Node.
type NodeType string

// Supported NodeType values.
const (
	NodeTypeBareMetal     NodeType = "bare_metal"
	NodeTypeVM            NodeType = "vm"
	NodeTypeLXC           NodeType = "lxc"
	NodeTypeNetworkDevice NodeType = "network_device"
	NodeTypeAppliance     NodeType = "appliance"
	NodeTypeOther         NodeType = "other"
)

// NodeStatus represents the operational lifecycle status of a Node.
type NodeStatus string

// Supported NodeStatus values.
const (
	NodeStatusActive         NodeStatus = "active"
	NodeStatusPlanned        NodeStatus = "planned"
	NodeStatusMaintenance    NodeStatus = "maintenance"
	NodeStatusOffline        NodeStatus = "offline"
	NodeStatusDecommissioned NodeStatus = "decommissioned"
)

var validNodeTypes = map[NodeType]struct{}{
	NodeTypeBareMetal:     {},
	NodeTypeVM:            {},
	NodeTypeLXC:           {},
	NodeTypeNetworkDevice: {},
	NodeTypeAppliance:     {},
	NodeTypeOther:         {},
}

var validNodeStatuses = map[NodeStatus]struct{}{
	NodeStatusActive:         {},
	NodeStatusPlanned:        {},
	NodeStatusMaintenance:    {},
	NodeStatusOffline:        {},
	NodeStatusDecommissioned: {},
}

// NodeRef is a lightweight reference used for ancestor lineage and child lists.
type NodeRef struct {
	ID       string     `json:"id" doc:"Unique node identifier"`
	Name     string     `json:"name" doc:"Node hostname or display name"`
	NodeType NodeType   `json:"node_type" doc:"Node infrastructure category"`
	Status   NodeStatus `json:"status" doc:"Operational status"`
}

// Node represents an inventory asset with optional parent linkage, tags, and Markdown notes.
type Node struct {
	ID           string     `json:"id" doc:"Unique node identifier"`
	Name         string     `json:"name" doc:"Node hostname or display name"`
	NodeType     NodeType   `json:"node_type" doc:"Node category (bare_metal, vm, lxc, network_device, appliance, other)"`
	Status       NodeStatus `json:"status" doc:"Operational status (active, planned, maintenance, offline, decommissioned)"`
	ParentNodeID *string    `json:"parent_node_id,omitempty" doc:"Optional parent node ID"`
	ParentName   string     `json:"parent_name,omitempty" doc:"Display name of parent node, if any"`
	ChildCount   int        `json:"child_count" doc:"Number of direct child nodes"`
	Tags         []Tag      `json:"tags" doc:"Shared tags assigned to this node"`
	Notes        string     `json:"notes" doc:"Markdown documentation notes"`
	Online       *bool      `json:"online,omitempty" doc:"Last scan-observed online reachability state (omitted if never scanned)"`
	LastSeenAt   *time.Time `json:"last_seen_at,omitempty" doc:"UTC timestamp when this node was last observed live by a scan"`
	Health       string     `json:"health,omitempty" doc:"Derived monitoring Entity Health from linked Checks (healthy, unhealthy, paused, unknown)"`
	CreatedAt    time.Time  `json:"created_at" doc:"UTC creation timestamp"`
	UpdatedAt    time.Time  `json:"updated_at" doc:"UTC last-updated timestamp"`
}

// NodeDetail expands a Node with its ancestor lineage, direct child nodes, assigned IP allocations, and running services.
type NodeDetail struct {
	Node
	Ancestors     []NodeRef          `json:"ancestors" doc:"Ordered ancestor chain from root down to immediate parent"`
	Children      []NodeRef          `json:"children" doc:"Direct child nodes hosted by or beneath this node"`
	IPAllocations []NodeIPAllocation `json:"ip_allocations" doc:"IP addresses assigned to this node across all subnets"`
	Services      []NodeService      `json:"services" doc:"Services and applications running on this node"`
}

// NodeTreeItem represents a node and its recursively nested descendants for hierarchy views.
type NodeTreeItem struct {
	ID           string         `json:"id" doc:"Unique node identifier"`
	Name         string         `json:"name" doc:"Node name"`
	NodeType     NodeType       `json:"node_type" doc:"Node category"`
	Status       NodeStatus     `json:"status" doc:"Operational status"`
	ParentNodeID *string        `json:"parent_node_id,omitempty" doc:"Parent node ID, if any"`
	Tags         []Tag          `json:"tags" doc:"Assigned shared tags"`
	Children     []NodeTreeItem `json:"children" doc:"Direct child nodes in the hierarchy"`
}

// ListNodesInput specifies multi-column filters, sorting, and pagination parameters.
type ListNodesInput struct {
	Search   string
	NodeType string
	Status   string
	TagID    string
	ParentID string
	SortBy   string
	SortDir  string
	Page     int
	PageSize int
}

// NodeListResult holds a paginated page of Nodes plus total counts.
type NodeListResult struct {
	Items      []Node `json:"items" doc:"Nodes matching the active filters for the requested page"`
	Total      int    `json:"total" doc:"Total number of matching nodes across all pages"`
	Page       int    `json:"page" doc:"Current 1-indexed page number"`
	PageSize   int    `json:"page_size" doc:"Maximum items per page"`
	TotalPages int    `json:"total_pages" doc:"Total number of pages"`
}

// CreateNodeInput specifies fields for creating a new Node.
type CreateNodeInput struct {
	Name         string
	NodeType     string
	Status       string
	ParentNodeID *string
	TagIDs       []string
	Notes        string
}

// UpdateNodeInput specifies partial fields for updating an existing Node.
// An empty-string ParentNodeID clears the parent; a nil pointer leaves it unchanged.
type UpdateNodeInput struct {
	Name         *string
	NodeType     *string
	Status       *string
	ParentNodeID *string
	TagIDs       *[]string
	Notes        *string
}

// CreateNode validates inputs, verifies parent/tags exist, and persists a new Node.
func (s *Service) CreateNode(ctx context.Context, input CreateNodeInput) (NodeDetail, error) {
	name, err := validateNodeName(input.Name)
	if err != nil {
		return NodeDetail{}, err
	}

	nodeType, err := parseNodeType(input.NodeType)
	if err != nil {
		return NodeDetail{}, err
	}

	statusStr := input.Status
	if strings.TrimSpace(statusStr) == "" {
		statusStr = string(NodeStatusActive)
	}
	status, err := parseNodeStatus(statusStr)
	if err != nil {
		return NodeDetail{}, err
	}

	parentID := cleanOptionalID(input.ParentNodeID)
	if parentID != nil {
		if _, err := s.repo.GetNodeByID(ctx, *parentID); err != nil {
			if errors.Is(err, db.ErrNotFound) {
				return NodeDetail{}, fmt.Errorf("%w: parent node not found", ErrValidation)
			}
			return NodeDetail{}, err
		}
	}

	tagIDs, err := s.validateTagIDs(ctx, input.TagIDs)
	if err != nil {
		return NodeDetail{}, err
	}

	now := s.now()
	created, err := s.repo.CreateNode(ctx, db.NodeRecord{
		ID:           uuid.NewString(),
		Name:         name,
		NodeType:     string(nodeType),
		Status:       string(status),
		ParentNodeID: parentID,
		Notes:        input.Notes,
		CreatedAt:    now,
		UpdatedAt:    now,
	}, tagIDs)
	if err != nil {
		return NodeDetail{}, err
	}

	return s.GetNode(ctx, created.ID)
}

// GetNode fetches a single Node along with its ancestor lineage, children, and tags.
func (s *Service) GetNode(ctx context.Context, id string) (NodeDetail, error) {
	rec, err := s.repo.GetNodeByID(ctx, id)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return NodeDetail{}, ErrNotFound
		}
		return NodeDetail{}, err
	}

	tags, err := s.repo.ListTagsForEntity(ctx, entityTypeNode, rec.ID)
	if err != nil {
		return NodeDetail{}, err
	}

	childrenRecs, err := s.repo.ListChildNodes(ctx, rec.ID)
	if err != nil {
		return NodeDetail{}, err
	}

	ancestors, parentName, err := s.buildAncestors(ctx, rec.ParentNodeID)
	if err != nil {
		return NodeDetail{}, err
	}

	ipAllocations, err := s.listNodeIPAllocations(ctx, rec.ID)
	if err != nil {
		return NodeDetail{}, err
	}

	services, err := s.listNodeServices(ctx, rec.ID)
	if err != nil {
		return NodeDetail{}, err
	}

	children := make([]NodeRef, 0, len(childrenRecs))
	for _, child := range childrenRecs {
		children = append(children, toNodeRef(child))
	}

	return NodeDetail{
		Node: Node{
			ID:           rec.ID,
			Name:         rec.Name,
			NodeType:     NodeType(rec.NodeType),
			Status:       NodeStatus(rec.Status),
			ParentNodeID: rec.ParentNodeID,
			ParentName:   parentName,
			ChildCount:   len(children),
			Tags:         toTags(tags),
			Notes:        rec.Notes,
			Online:       rec.Online,
			LastSeenAt:   rec.LastSeenAt,
			CreatedAt:    rec.CreatedAt,
			UpdatedAt:    rec.UpdatedAt,
		},
		Ancestors:     ancestors,
		Children:      children,
		IPAllocations: ipAllocations,
		Services:      services,
	}, nil
}

// UpdateNode validates field updates, enforces acyclic parent-child hierarchy, and persists changes.
func (s *Service) UpdateNode(ctx context.Context, id string, input UpdateNodeInput) (NodeDetail, error) {
	existing, err := s.repo.GetNodeByID(ctx, id)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return NodeDetail{}, ErrNotFound
		}
		return NodeDetail{}, err
	}

	next := existing
	if input.Name != nil {
		trimmed, nameErr := validateNodeName(*input.Name)
		if nameErr != nil {
			return NodeDetail{}, nameErr
		}
		next.Name = trimmed
	}
	if input.NodeType != nil {
		nt, ntErr := parseNodeType(*input.NodeType)
		if ntErr != nil {
			return NodeDetail{}, ntErr
		}
		next.NodeType = string(nt)
	}
	if input.Status != nil {
		st, stErr := parseNodeStatus(*input.Status)
		if stErr != nil {
			return NodeDetail{}, stErr
		}
		next.Status = string(st)
	}
	if input.Notes != nil {
		next.Notes = *input.Notes
	}

	if input.ParentNodeID != nil {
		candidateParent := cleanOptionalID(input.ParentNodeID)
		if err := s.validateParentAssignment(ctx, existing.ID, candidateParent); err != nil {
			return NodeDetail{}, err
		}
		next.ParentNodeID = candidateParent
	}

	var (
		tagIDs      []string
		replaceTags bool
	)
	if input.TagIDs != nil {
		replaceTags = true
		tagIDs, err = s.validateTagIDs(ctx, *input.TagIDs)
		if err != nil {
			return NodeDetail{}, err
		}
	}

	next.UpdatedAt = s.now()
	if _, err := s.repo.UpdateNode(ctx, next, tagIDs, replaceTags); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return NodeDetail{}, ErrNotFound
		}
		return NodeDetail{}, err
	}

	return s.GetNode(ctx, existing.ID)
}

// DeleteNode deletes a node, detaching any direct children and removing its tag assignments.
func (s *Service) DeleteNode(ctx context.Context, id string) error {
	var cascadedServices []db.ServiceRecord
	if s.entityDeleteHook != nil {
		cascadedServices, _ = s.repo.ListServicesByNode(ctx, id)
	}
	deleted, err := s.repo.DeleteNode(ctx, id)
	if err != nil {
		return err
	}
	if !deleted {
		return ErrNotFound
	}
	s.notifyEntityDeleted(ctx, EntityTypeNode, id)
	for _, svc := range cascadedServices {
		s.notifyEntityDeleted(ctx, EntityTypeService, svc.ID)
	}
	return nil
}

// ListNodes queries filtered, sorted, paginated Nodes enriched with parent names, child counts, and tags.
func (s *Service) ListNodes(ctx context.Context, input ListNodesInput) (NodeListResult, error) {
	nodeType := ""
	if strings.TrimSpace(input.NodeType) != "" {
		parsed, err := parseNodeType(input.NodeType)
		if err != nil {
			return NodeListResult{}, err
		}
		nodeType = string(parsed)
	}

	status := ""
	if strings.TrimSpace(input.Status) != "" {
		parsed, err := parseNodeStatus(input.Status)
		if err != nil {
			return NodeListResult{}, err
		}
		status = string(parsed)
	}

	page := input.Page
	if page < 1 {
		page = 1
	}
	pageSize := input.PageSize
	if pageSize <= 0 {
		pageSize = 25
	}
	if pageSize > 100 {
		pageSize = 100
	}

	sortBy := strings.TrimSpace(strings.ToLower(input.SortBy))
	if sortBy == "" {
		sortBy = "name"
	}
	sortDir := strings.TrimSpace(strings.ToLower(input.SortDir))
	if sortDir != "desc" {
		sortDir = "asc"
	}

	pageRes, err := s.repo.ListNodesPage(ctx, db.NodeListFilter{
		Search:   strings.TrimSpace(input.Search),
		NodeType: nodeType,
		Status:   status,
		TagID:    strings.TrimSpace(input.TagID),
		ParentID: strings.TrimSpace(input.ParentID),
		SortBy:   sortBy,
		SortDir:  sortDir,
		Page:     page,
		PageSize: pageSize,
	})
	if err != nil {
		return NodeListResult{}, err
	}

	allNodes, err := s.repo.ListAllNodes(ctx)
	if err != nil {
		return NodeListResult{}, err
	}
	nameByID := make(map[string]string, len(allNodes))
	childCountByParent := make(map[string]int, len(allNodes))
	for _, n := range allNodes {
		nameByID[n.ID] = n.Name
		if n.ParentNodeID != nil {
			childCountByParent[*n.ParentNodeID]++
		}
	}

	tagsByNode, err := s.repo.ListEntityTagsByType(ctx, entityTypeNode)
	if err != nil {
		return NodeListResult{}, err
	}

	items := make([]Node, 0, len(pageRes.Items))
	for _, rec := range pageRes.Items {
		parentName := ""
		if rec.ParentNodeID != nil {
			parentName = nameByID[*rec.ParentNodeID]
		}
		items = append(items, Node{
			ID:           rec.ID,
			Name:         rec.Name,
			NodeType:     NodeType(rec.NodeType),
			Status:       NodeStatus(rec.Status),
			ParentNodeID: rec.ParentNodeID,
			ParentName:   parentName,
			ChildCount:   childCountByParent[rec.ID],
			Tags:         toTags(tagsByNode[rec.ID]),
			Notes:        rec.Notes,
			Online:       rec.Online,
			LastSeenAt:   rec.LastSeenAt,
			CreatedAt:    rec.CreatedAt,
			UpdatedAt:    rec.UpdatedAt,
		})
	}

	totalPages := 0
	if pageRes.Total > 0 {
		totalPages = (pageRes.Total + pageSize - 1) / pageSize
	}

	return NodeListResult{
		Items:      items,
		Total:      pageRes.Total,
		Page:       page,
		PageSize:   pageSize,
		TotalPages: totalPages,
	}, nil
}

// ListNodeTree builds the complete nested node hierarchy starting at top-level root nodes.
func (s *Service) ListNodeTree(ctx context.Context) ([]NodeTreeItem, error) {
	allNodes, err := s.repo.ListAllNodes(ctx)
	if err != nil {
		return nil, err
	}

	tagsByNode, err := s.repo.ListEntityTagsByType(ctx, entityTypeNode)
	if err != nil {
		return nil, err
	}

	byID := make(map[string]db.NodeRecord, len(allNodes))
	childrenByParent := make(map[string][]db.NodeRecord, len(allNodes))
	for _, n := range allNodes {
		byID[n.ID] = n
	}

	var roots []db.NodeRecord
	for _, n := range allNodes {
		if n.ParentNodeID == nil {
			roots = append(roots, n)
			continue
		}
		if _, parentExists := byID[*n.ParentNodeID]; !parentExists {
			roots = append(roots, n)
			continue
		}
		childrenByParent[*n.ParentNodeID] = append(childrenByParent[*n.ParentNodeID], n)
	}

	var build func(rec db.NodeRecord, seen map[string]bool) NodeTreeItem
	build = func(rec db.NodeRecord, seen map[string]bool) NodeTreeItem {
		seen[rec.ID] = true
		childRecs := childrenByParent[rec.ID]
		children := make([]NodeTreeItem, 0, len(childRecs))
		for _, child := range childRecs {
			if seen[child.ID] {
				continue
			}
			children = append(children, build(child, seen))
		}
		return NodeTreeItem{
			ID:           rec.ID,
			Name:         rec.Name,
			NodeType:     NodeType(rec.NodeType),
			Status:       NodeStatus(rec.Status),
			ParentNodeID: rec.ParentNodeID,
			Tags:         toTags(tagsByNode[rec.ID]),
			Children:     children,
		}
	}

	result := make([]NodeTreeItem, 0, len(roots))
	for _, root := range roots {
		result = append(result, build(root, make(map[string]bool)))
	}
	return result, nil
}

func (s *Service) validateParentAssignment(ctx context.Context, nodeID string, candidateParentID *string) error {
	if candidateParentID == nil {
		return nil
	}
	if *candidateParentID == nodeID {
		return fmt.Errorf("%w: node cannot be its own parent", ErrValidation)
	}

	allNodes, err := s.repo.ListAllNodes(ctx)
	if err != nil {
		return err
	}
	byID := make(map[string]db.NodeRecord, len(allNodes))
	for _, n := range allNodes {
		byID[n.ID] = n
	}

	curr, exists := byID[*candidateParentID]
	if !exists {
		return fmt.Errorf("%w: parent node not found", ErrValidation)
	}

	visited := map[string]bool{nodeID: true}
	for {
		if visited[curr.ID] {
			return fmt.Errorf("%w: cyclic node hierarchy detected", ErrValidation)
		}
		visited[curr.ID] = true
		if curr.ParentNodeID == nil {
			return nil
		}
		next, ok := byID[*curr.ParentNodeID]
		if !ok {
			return nil
		}
		curr = next
	}
}

func (s *Service) buildAncestors(ctx context.Context, parentID *string) ([]NodeRef, string, error) {
	if parentID == nil {
		return []NodeRef{}, "", nil
	}

	allNodes, err := s.repo.ListAllNodes(ctx)
	if err != nil {
		return nil, "", err
	}
	byID := make(map[string]db.NodeRecord, len(allNodes))
	for _, n := range allNodes {
		byID[n.ID] = n
	}

	var reversed []NodeRef
	visited := make(map[string]bool)
	currID := parentID
	for currID != nil && !visited[*currID] {
		visited[*currID] = true
		node, ok := byID[*currID]
		if !ok {
			break
		}
		reversed = append(reversed, toNodeRef(node))
		currID = node.ParentNodeID
	}

	ancestors := make([]NodeRef, len(reversed))
	for i := range reversed {
		ancestors[i] = reversed[len(reversed)-1-i]
	}

	parentName := ""
	if len(ancestors) > 0 {
		parentName = ancestors[len(ancestors)-1].Name
	}
	return ancestors, parentName, nil
}

func (s *Service) validateTagIDs(ctx context.Context, rawIDs []string) ([]string, error) {
	if len(rawIDs) == 0 {
		return []string{}, nil
	}
	allTags, err := s.repo.ListTags(ctx)
	if err != nil {
		return nil, err
	}
	known := make(map[string]struct{}, len(allTags))
	for _, t := range allTags {
		known[t.ID] = struct{}{}
	}

	seen := make(map[string]struct{}, len(rawIDs))
	cleaned := make([]string, 0, len(rawIDs))
	for _, raw := range rawIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, ok := known[id]; !ok {
			return nil, fmt.Errorf("%w: unknown tag id %q", ErrValidation, id)
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		cleaned = append(cleaned, id)
	}
	return cleaned, nil
}

func validateNodeName(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > 120 {
		return "", fmt.Errorf("%w: node name must be between 1 and 120 characters", ErrValidation)
	}
	return trimmed, nil
}

func parseNodeType(raw string) (NodeType, error) {
	nt := NodeType(strings.TrimSpace(strings.ToLower(raw)))
	if _, ok := validNodeTypes[nt]; !ok {
		return "", fmt.Errorf("%w: invalid node_type %q", ErrValidation, raw)
	}
	return nt, nil
}

func parseNodeStatus(raw string) (NodeStatus, error) {
	st := NodeStatus(strings.TrimSpace(strings.ToLower(raw)))
	if _, ok := validNodeStatuses[st]; !ok {
		return "", fmt.Errorf("%w: invalid status %q", ErrValidation, raw)
	}
	return st, nil
}

func cleanOptionalID(raw *string) *string {
	if raw == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*raw)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func toNodeRef(rec db.NodeRecord) NodeRef {
	return NodeRef{
		ID:       rec.ID,
		Name:     rec.Name,
		NodeType: NodeType(rec.NodeType),
		Status:   NodeStatus(rec.Status),
	}
}
