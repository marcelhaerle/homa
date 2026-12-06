package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"homa/internal/auth"
	"homa/internal/checks"
	"homa/internal/inventory"
)

// ListTagsResponse wraps all shared tags.
type ListTagsResponse struct {
	Tags []inventory.Tag `json:"tags" doc:"Shared inventory tags"`
}

type listTagsOutput struct {
	Body ListTagsResponse
}

type createTagBody struct {
	Name  string `json:"name" required:"true" minLength:"1" maxLength:"64" doc:"Tag label"`
	Color string `json:"color,omitempty" doc:"Optional 6-digit hex color (#RRGGBB)"`
}

type createTagRequest struct {
	Body createTagBody
}

type updateTagBody struct {
	Name  *string `json:"name,omitempty" minLength:"1" maxLength:"64" doc:"Updated tag label"`
	Color *string `json:"color,omitempty" doc:"Updated 6-digit hex color (#RRGGBB)"`
}

type updateTagRequest struct {
	ID   string `path:"id" doc:"Tag ID"`
	Body updateTagBody
}

type tagOutput struct {
	Body inventory.Tag
}

type tagIDInput struct {
	ID string `path:"id" doc:"Tag ID"`
}

// NodeTreeResponse wraps root nodes and their nested descendants.
type NodeTreeResponse struct {
	Roots []inventory.NodeTreeItem `json:"roots" doc:"Top-level nodes with recursively nested children"`
}

type nodeTreeOutput struct {
	Body NodeTreeResponse
}

type createNodeBody struct {
	Name         string   `json:"name" required:"true" minLength:"1" maxLength:"120" doc:"Node hostname or display name"`
	NodeType     string   `json:"node_type" required:"true" enum:"bare_metal,vm,lxc,network_device,appliance,other" doc:"Infrastructure category"`
	Status       string   `json:"status,omitempty" enum:"active,planned,maintenance,offline,decommissioned" doc:"Operational status (defaults to active)"`
	ParentNodeID *string  `json:"parent_node_id,omitempty" doc:"Optional parent node ID"`
	TagIDs       []string `json:"tag_ids,omitempty" doc:"Shared tag IDs to assign"`
	Notes        string   `json:"notes,omitempty" doc:"Markdown documentation notes"`
}

type createNodeRequest struct {
	Body createNodeBody
}

type updateNodeBody struct {
	Name         *string   `json:"name,omitempty" minLength:"1" maxLength:"120" doc:"Updated node name"`
	NodeType     *string   `json:"node_type,omitempty" enum:"bare_metal,vm,lxc,network_device,appliance,other" doc:"Updated node category"`
	Status       *string   `json:"status,omitempty" enum:"active,planned,maintenance,offline,decommissioned" doc:"Updated operational status"`
	ParentNodeID *string   `json:"parent_node_id,omitempty" doc:"Parent node ID, or empty string to detach to top-level"`
	TagIDs       *[]string `json:"tag_ids,omitempty" doc:"Complete replacement list of assigned tag IDs"`
	Notes        *string   `json:"notes,omitempty" doc:"Updated Markdown documentation notes"`
}

type updateNodeRequest struct {
	ID   string `path:"id" doc:"Node ID"`
	Body updateNodeBody
}

type nodeDetailOutput struct {
	Body inventory.NodeDetail
}

type nodeIDInput struct {
	ID string `path:"id" doc:"Node ID"`
}

type listNodesInput struct {
	Search   string `query:"search" doc:"Case-insensitive substring match against node name or notes"`
	NodeType string `query:"node_type" enum:",bare_metal,vm,lxc,network_device,appliance,other" doc:"Filter by node type"`
	Status   string `query:"status" enum:",active,planned,maintenance,offline,decommissioned" doc:"Filter by operational status"`
	TagID    string `query:"tag_id" doc:"Filter nodes assigned a specific tag ID"`
	ParentID string `query:"parent_id" doc:"Filter by parent node ID, or 'root' for top-level nodes only"`
	SortBy   string `query:"sort_by" default:"name" enum:"name,node_type,status,created_at,updated_at" doc:"Column to sort by"`
	SortDir  string `query:"sort_dir" default:"asc" enum:"asc,desc" doc:"Sort direction"`
	Page     int    `query:"page" default:"1" minimum:"1" doc:"1-indexed page number"`
	PageSize int    `query:"page_size" default:"25" minimum:"1" maximum:"100" doc:"Items per page"`
}

type listNodesOutput struct {
	Body inventory.NodeListResult
}

func registerInventoryRoutes(humaAPI huma.API, authSvc *auth.Service, invSvc *inventory.Service, checksSvc *checks.Service) {
	huma.Register(humaAPI, huma.Operation{
		OperationID: "list-tags",
		Method:      http.MethodGet,
		Path:        "/api/v1/tags",
		Summary:     "List shared tags",
		Description: "Returns all shared tags usable across inventory entities.",
		Tags:        []string{"Tags"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(ctx context.Context, _ *struct{}) (*listTagsOutput, error) {
		tags, err := invSvc.ListTags(ctx)
		if err != nil {
			return nil, mapInventoryError(err)
		}
		return &listTagsOutput{Body: ListTagsResponse{Tags: tags}}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID:   "create-tag",
		Method:        http.MethodPost,
		Path:          "/api/v1/tags",
		Summary:       "Create shared tag",
		Description:   "Creates a new shared colored tag for organizing inventory entities.",
		Tags:          []string{"Tags"},
		DefaultStatus: http.StatusCreated,
		Security:      protectedSecurity(auth.ScopeWrite),
		Middlewares:   huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeWrite)},
	}, func(ctx context.Context, input *createTagRequest) (*tagOutput, error) {
		tag, err := invSvc.CreateTag(ctx, inventory.CreateTagInput{
			Name:  input.Body.Name,
			Color: input.Body.Color,
		})
		if err != nil {
			return nil, mapInventoryError(err)
		}
		return &tagOutput{Body: tag}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "update-tag",
		Method:      http.MethodPatch,
		Path:        "/api/v1/tags/{id}",
		Summary:     "Update shared tag",
		Description: "Updates an existing shared tag's name or hex color.",
		Tags:        []string{"Tags"},
		Security:    protectedSecurity(auth.ScopeWrite),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeWrite)},
	}, func(ctx context.Context, input *updateTagRequest) (*tagOutput, error) {
		tag, err := invSvc.UpdateTag(ctx, input.ID, inventory.UpdateTagInput{
			Name:  input.Body.Name,
			Color: input.Body.Color,
		})
		if err != nil {
			return nil, mapInventoryError(err)
		}
		return &tagOutput{Body: tag}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID:   "delete-tag",
		Method:        http.MethodDelete,
		Path:          "/api/v1/tags/{id}",
		Summary:       "Delete shared tag",
		Description:   "Deletes a shared tag and removes it from all tagged entities.",
		Tags:          []string{"Tags"},
		DefaultStatus: http.StatusNoContent,
		Security:      protectedSecurity(auth.ScopeWrite),
		Middlewares:   huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeWrite)},
	}, func(ctx context.Context, input *tagIDInput) (*struct{}, error) {
		if err := invSvc.DeleteTag(ctx, input.ID); err != nil {
			return nil, mapInventoryError(err)
		}
		return nil, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "list-nodes",
		Method:      http.MethodGet,
		Path:        "/api/v1/nodes",
		Summary:     "List nodes",
		Description: "Returns a filtered, sorted, server-paginated list of inventory nodes.",
		Tags:        []string{"Nodes"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(ctx context.Context, input *listNodesInput) (*listNodesOutput, error) {
		res, err := invSvc.ListNodes(ctx, inventory.ListNodesInput{
			Search:   input.Search,
			NodeType: input.NodeType,
			Status:   input.Status,
			TagID:    input.TagID,
			ParentID: input.ParentID,
			SortBy:   input.SortBy,
			SortDir:  input.SortDir,
			Page:     input.Page,
			PageSize: input.PageSize,
		})
		if err != nil {
			return nil, mapInventoryError(err)
		}
		if err := enrichEntityHealth(ctx, checksSvc, "node", res.Items, func(n *inventory.Node) string { return n.ID }, func(n *inventory.Node, h string) { n.Health = h }); err != nil {
			return nil, huma.Error500InternalServerError("failed to resolve node health", err)
		}
		return &listNodesOutput{Body: res}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "get-nodes-tree",
		Method:      http.MethodGet,
		Path:        "/api/v1/nodes/tree",
		Summary:     "Get hierarchical node tree",
		Description: "Returns top-level nodes with recursively nested child nodes.",
		Tags:        []string{"Nodes"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(ctx context.Context, _ *struct{}) (*nodeTreeOutput, error) {
		roots, err := invSvc.ListNodeTree(ctx)
		if err != nil {
			return nil, mapInventoryError(err)
		}
		return &nodeTreeOutput{Body: NodeTreeResponse{Roots: roots}}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID:   "create-node",
		Method:        http.MethodPost,
		Path:          "/api/v1/nodes",
		Summary:       "Create node",
		Description:   "Creates a new hierarchical inventory node with optional parent, tags, and Markdown notes.",
		Tags:          []string{"Nodes"},
		DefaultStatus: http.StatusCreated,
		Security:      protectedSecurity(auth.ScopeWrite),
		Middlewares:   huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeWrite)},
	}, func(ctx context.Context, input *createNodeRequest) (*nodeDetailOutput, error) {
		detail, err := invSvc.CreateNode(ctx, inventory.CreateNodeInput{
			Name:         input.Body.Name,
			NodeType:     input.Body.NodeType,
			Status:       input.Body.Status,
			ParentNodeID: input.Body.ParentNodeID,
			TagIDs:       input.Body.TagIDs,
			Notes:        input.Body.Notes,
		})
		if err != nil {
			return nil, mapInventoryError(err)
		}
		return &nodeDetailOutput{Body: detail}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "get-node",
		Method:      http.MethodGet,
		Path:        "/api/v1/nodes/{id}",
		Summary:     "Get node detail",
		Description: "Returns node metadata, ancestor lineage, direct children, tags, and Markdown notes.",
		Tags:        []string{"Nodes"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(ctx context.Context, input *nodeIDInput) (*nodeDetailOutput, error) {
		detail, err := invSvc.GetNode(ctx, input.ID)
		if err != nil {
			return nil, mapInventoryError(err)
		}
		single := []inventory.Node{detail.Node}
		if err := enrichEntityHealth(ctx, checksSvc, "node", single, func(n *inventory.Node) string { return n.ID }, func(n *inventory.Node, h string) { n.Health = h }); err != nil {
			return nil, huma.Error500InternalServerError("failed to resolve node health", err)
		}
		detail.Node = single[0]
		return &nodeDetailOutput{Body: detail}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "update-node",
		Method:      http.MethodPatch,
		Path:        "/api/v1/nodes/{id}",
		Summary:     "Update node",
		Description: "Updates node fields, parent linkage (rejecting cycles), assigned tags, or Markdown notes.",
		Tags:        []string{"Nodes"},
		Security:    protectedSecurity(auth.ScopeWrite),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeWrite)},
	}, func(ctx context.Context, input *updateNodeRequest) (*nodeDetailOutput, error) {
		detail, err := invSvc.UpdateNode(ctx, input.ID, inventory.UpdateNodeInput{
			Name:         input.Body.Name,
			NodeType:     input.Body.NodeType,
			Status:       input.Body.Status,
			ParentNodeID: input.Body.ParentNodeID,
			TagIDs:       input.Body.TagIDs,
			Notes:        input.Body.Notes,
		})
		if err != nil {
			return nil, mapInventoryError(err)
		}
		return &nodeDetailOutput{Body: detail}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID:   "delete-node",
		Method:        http.MethodDelete,
		Path:          "/api/v1/nodes/{id}",
		Summary:       "Delete node",
		Description:   "Deletes a node and detaches any direct child nodes to top-level.",
		Tags:          []string{"Nodes"},
		DefaultStatus: http.StatusNoContent,
		Security:      protectedSecurity(auth.ScopeWrite),
		Middlewares:   huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeWrite)},
	}, func(ctx context.Context, input *nodeIDInput) (*struct{}, error) {
		if err := invSvc.DeleteNode(ctx, input.ID); err != nil {
			return nil, mapInventoryError(err)
		}
		return nil, nil
	})
}

func enrichEntityHealth[T any](
	ctx context.Context,
	checksSvc *checks.Service,
	entityType string,
	items []T,
	getID func(*T) string,
	setHealth func(*T, string),
) error {
	if len(items) == 0 {
		return nil
	}
	if checksSvc == nil {
		for i := range items {
			setHealth(&items[i], string(checks.HealthUnknown))
		}
		return nil
	}
	ids := make([]string, len(items))
	for i := range items {
		ids[i] = getID(&items[i])
	}
	healthMap, err := checksSvc.EntityHealthMap(ctx, entityType, ids)
	if err != nil {
		return err
	}
	for i := range items {
		if h, ok := healthMap[getID(&items[i])]; ok {
			setHealth(&items[i], string(h))
		} else {
			setHealth(&items[i], string(checks.HealthUnknown))
		}
	}
	return nil
}

func mapInventoryError(err error) error {
	switch {
	case errors.Is(err, inventory.ErrNotFound):
		return huma.Error404NotFound(err.Error())
	case errors.Is(err, inventory.ErrConflict):
		return huma.Error409Conflict(err.Error())
	case errors.Is(err, inventory.ErrValidation):
		return huma.Error422UnprocessableEntity(err.Error())
	default:
		return huma.Error500InternalServerError("inventory operation failed", err)
	}
}
