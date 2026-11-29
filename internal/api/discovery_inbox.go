package api

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"homa/internal/auth"
	"homa/internal/discovery"
)

type listDiscoveryInboxInput struct {
	Status   string `query:"status" default:"pending" enum:"pending,ignored,promoted,merged,all" doc:"Filter inbox items by triage status"`
	ItemType string `query:"item_type" enum:",host,service" doc:"Optional filter by finding category (host or service)"`
	Search   string `query:"search" doc:"Case-insensitive search across IP, MAC, hostname, port, matched node, or application"`
	Page     int    `query:"page" default:"1" minimum:"1" doc:"1-indexed page number"`
	PageSize int    `query:"page_size" default:"25" minimum:"1" maximum:"100" doc:"Items per page"`
}

type listDiscoveryInboxOutput struct {
	Body discovery.InboxListResult
}

type inboxSummaryOutput struct {
	Body discovery.InboxCounts
}

type inboxItemIDInput struct {
	ID string `path:"id" doc:"Discovery Inbox item ID"`
}

type inboxItemOutput struct {
	Body discovery.InboxItem
}

type promoteInboxBody struct {
	CreateNode             bool    `json:"create_node,omitempty" doc:"Create a new inventory Node from this finding"`
	NodeName               string  `json:"node_name,omitempty" maxLength:"120" doc:"Name for the new Node (defaults to discovered hostname or IP)"`
	NodeType               string  `json:"node_type,omitempty" doc:"Node type (bare_metal, vm, lxc, network_device, appliance, other)"`
	NodeStatus             string  `json:"node_status,omitempty" doc:"Node operational status (defaults to active)"`
	ParentNodeID           *string `json:"parent_node_id,omitempty" doc:"Optional parent Node ID for hierarchy"`
	NodeNotes              string  `json:"node_notes,omitempty" doc:"Optional Markdown notes for the new Node"`
	ExistingNodeID         *string `json:"existing_node_id,omitempty" doc:"Attach newly created IP Allocation and/or Service to an existing Node instead of creating a new one"`
	CreateIPAllocation     bool    `json:"create_ip_allocation,omitempty" doc:"Create a new IP Allocation from this finding"`
	SubnetID               string  `json:"subnet_id,omitempty" doc:"Target inventory Subnet ID for the new IP Allocation"`
	Address                string  `json:"address,omitempty" doc:"IP address to allocate (defaults to discovered IP)"`
	MACAddress             string  `json:"mac_address,omitempty" doc:"MAC address to record (defaults to discovered MAC)"`
	AllocationType         string  `json:"allocation_type,omitempty" doc:"Allocation type (static, dhcp, reserved, vip)"`
	ExistingIPAllocationID *string `json:"existing_ip_allocation_id,omitempty" doc:"Link newly created Service to an existing IP Allocation"`
	CreateService          bool    `json:"create_service,omitempty" doc:"Create a new inventory Service from this finding"`
	ServiceName            string  `json:"service_name,omitempty" maxLength:"120" doc:"Name for the new Service"`
	Port                   *int    `json:"port,omitempty" minimum:"1" maximum:"65535" doc:"Listening TCP/UDP port"`
	Protocol               string  `json:"protocol,omitempty" doc:"Protocol (tcp, udp, http, https)"`
	URL                    string  `json:"url,omitempty" maxLength:"2048" doc:"Service URL or relative path"`
	AppType                string  `json:"app_type,omitempty" maxLength:"80" doc:"Application type/fingerprint slug"`
	ServiceNotes           string  `json:"service_notes,omitempty" doc:"Optional Markdown notes for the new Service"`
}

type promoteInboxRequest struct {
	ID   string `path:"id" doc:"Discovery Inbox item ID"`
	Body promoteInboxBody
}

type promoteInboxOutput struct {
	Body discovery.PromoteInboxResult
}

type mergeInboxBody struct {
	TargetType      string `json:"target_type" required:"true" enum:"node,service" doc:"Inventory entity type to merge into (node or service)"`
	TargetNodeID    string `json:"target_node_id,omitempty" doc:"Existing inventory Node ID (required when target_type=node)"`
	AttachIP        bool   `json:"attach_ip,omitempty" doc:"Attach or create the discovered IP/MAC allocation on the target Node"`
	SubnetID        string `json:"subnet_id,omitempty" doc:"Subnet ID when creating a new IP Allocation on the target Node"`
	Address         string `json:"address,omitempty" doc:"IP address to attach (defaults to discovered IP)"`
	MACAddress      string `json:"mac_address,omitempty" doc:"MAC address to record (defaults to discovered MAC)"`
	AllocationType  string `json:"allocation_type,omitempty" doc:"Allocation type when creating a new IP Allocation"`
	CreateService   bool   `json:"create_service,omitempty" doc:"Create a new Service on the target Node for this discovered port/app"`
	ServiceName     string `json:"service_name,omitempty" maxLength:"120" doc:"Service name when create_service=true"`
	Port            *int   `json:"port,omitempty" minimum:"1" maximum:"65535" doc:"Port when creating or updating a Service"`
	Protocol        string `json:"protocol,omitempty" doc:"Protocol (tcp, udp, http, https)"`
	URL             string `json:"url,omitempty" maxLength:"2048" doc:"Service URL"`
	AppType         string `json:"app_type,omitempty" maxLength:"80" doc:"Application fingerprint slug"`
	TargetServiceID string `json:"target_service_id,omitempty" doc:"Existing inventory Service ID (required when target_type=service)"`
	UpdatePort      bool   `json:"update_port,omitempty" doc:"Update port/protocol on target Service from finding"`
	UpdateURL       bool   `json:"update_url,omitempty" doc:"Update URL on target Service from finding"`
	UpdateAppType   bool   `json:"update_app_type,omitempty" doc:"Update app_type on target Service from finding"`
	ResolutionNote  string `json:"resolution_note,omitempty" maxLength:"500" doc:"Optional note recording why this finding was merged"`
}

type mergeInboxRequest struct {
	ID   string `path:"id" doc:"Discovery Inbox item ID"`
	Body mergeInboxBody
}

type mergeInboxOutput struct {
	Body discovery.MergeInboxResult
}

type ignoreInboxBody struct {
	ResolutionNote string `json:"resolution_note,omitempty" maxLength:"500" doc:"Optional reason for ignoring this finding"`
}

type ignoreInboxRequest struct {
	ID   string `path:"id" doc:"Discovery Inbox item ID"`
	Body ignoreInboxBody
}

func registerDiscoveryInboxRoutes(humaAPI huma.API, authSvc *auth.Service, svc *discovery.Service) {
	huma.Register(humaAPI, huma.Operation{
		OperationID: "list-discovery-inbox",
		Method:      http.MethodGet,
		Path:        "/api/v1/discovery/inbox",
		Summary:     "List Discovery Inbox items",
		Description: "Returns filtered, paginated Discovery Inbox findings awaiting or having completed triage, along with global status counts.",
		Tags:        []string{"Discovery"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(ctx context.Context, input *listDiscoveryInboxInput) (*listDiscoveryInboxOutput, error) {
		res, err := svc.ListInbox(ctx, discovery.ListInboxInput{
			Status:   input.Status,
			ItemType: input.ItemType,
			Search:   input.Search,
			Page:     input.Page,
			PageSize: input.PageSize,
		})
		if err != nil {
			return nil, mapDiscoveryError(err)
		}
		return &listDiscoveryInboxOutput{Body: res}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "get-discovery-inbox-summary",
		Method:      http.MethodGet,
		Path:        "/api/v1/discovery/inbox/summary",
		Summary:     "Get Discovery Inbox counts",
		Description: "Returns Discovery Inbox counts by status for the navigation badge and operational overview.",
		Tags:        []string{"Discovery"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(ctx context.Context, _ *struct{}) (*inboxSummaryOutput, error) {
		counts, err := svc.InboxSummary(ctx)
		if err != nil {
			return nil, mapDiscoveryError(err)
		}
		return &inboxSummaryOutput{Body: counts}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "get-discovery-inbox-item",
		Method:      http.MethodGet,
		Path:        "/api/v1/discovery/inbox/{id}",
		Summary:     "Get Discovery Inbox item",
		Description: "Returns a single Discovery Inbox item by ID.",
		Tags:        []string{"Discovery"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(ctx context.Context, input *inboxItemIDInput) (*inboxItemOutput, error) {
		item, err := svc.GetInboxItem(ctx, input.ID)
		if err != nil {
			return nil, mapDiscoveryError(err)
		}
		return &inboxItemOutput{Body: item}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "promote-discovery-inbox-item",
		Method:      http.MethodPost,
		Path:        "/api/v1/discovery/inbox/{id}/promote",
		Summary:     "Promote Discovery Inbox item",
		Description: "Promotes a Discovery Inbox finding into a new Node, IP Allocation, and/or Service and marks the item promoted.",
		Tags:        []string{"Discovery"},
		Security:    protectedSecurity(auth.ScopeWrite),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeWrite)},
	}, func(ctx context.Context, input *promoteInboxRequest) (*promoteInboxOutput, error) {
		res, err := svc.PromoteInboxItem(ctx, input.ID, discovery.PromoteInboxInput{
			CreateNode:             input.Body.CreateNode,
			NodeName:               input.Body.NodeName,
			NodeType:               input.Body.NodeType,
			NodeStatus:             input.Body.NodeStatus,
			ParentNodeID:           input.Body.ParentNodeID,
			NodeNotes:              input.Body.NodeNotes,
			ExistingNodeID:         input.Body.ExistingNodeID,
			CreateIPAllocation:     input.Body.CreateIPAllocation,
			SubnetID:               input.Body.SubnetID,
			Address:                input.Body.Address,
			MACAddress:             input.Body.MACAddress,
			AllocationType:         input.Body.AllocationType,
			ExistingIPAllocationID: input.Body.ExistingIPAllocationID,
			CreateService:          input.Body.CreateService,
			ServiceName:            input.Body.ServiceName,
			Port:                   input.Body.Port,
			Protocol:               input.Body.Protocol,
			URL:                    input.Body.URL,
			AppType:                input.Body.AppType,
			ServiceNotes:           input.Body.ServiceNotes,
		})
		if err != nil {
			return nil, mapDiscoveryError(err)
		}
		return &promoteInboxOutput{Body: res}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "merge-discovery-inbox-item",
		Method:      http.MethodPost,
		Path:        "/api/v1/discovery/inbox/{id}/merge",
		Summary:     "Merge Discovery Inbox item into existing asset",
		Description: "Merges a discovered IP/MAC/service finding into an existing inventory Node or Service.",
		Tags:        []string{"Discovery"},
		Security:    protectedSecurity(auth.ScopeWrite),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeWrite)},
	}, func(ctx context.Context, input *mergeInboxRequest) (*mergeInboxOutput, error) {
		res, err := svc.MergeInboxItem(ctx, input.ID, discovery.MergeInboxInput{
			TargetType:      input.Body.TargetType,
			TargetNodeID:    input.Body.TargetNodeID,
			AttachIP:        input.Body.AttachIP,
			SubnetID:        input.Body.SubnetID,
			Address:         input.Body.Address,
			MACAddress:      input.Body.MACAddress,
			AllocationType:  input.Body.AllocationType,
			CreateService:   input.Body.CreateService,
			ServiceName:     input.Body.ServiceName,
			Port:            input.Body.Port,
			Protocol:        input.Body.Protocol,
			URL:             input.Body.URL,
			AppType:         input.Body.AppType,
			TargetServiceID: input.Body.TargetServiceID,
			UpdatePort:      input.Body.UpdatePort,
			UpdateURL:       input.Body.UpdateURL,
			UpdateAppType:   input.Body.UpdateAppType,
			ResolutionNote:  input.Body.ResolutionNote,
		})
		if err != nil {
			return nil, mapDiscoveryError(err)
		}
		return &mergeInboxOutput{Body: res}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "ignore-discovery-inbox-item",
		Method:      http.MethodPost,
		Path:        "/api/v1/discovery/inbox/{id}/ignore",
		Summary:     "Ignore Discovery Inbox item",
		Description: "Marks a Discovery Inbox finding ignored so subsequent scans suppress it instead of re-creating inbox noise.",
		Tags:        []string{"Discovery"},
		Security:    protectedSecurity(auth.ScopeWrite),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeWrite)},
	}, func(ctx context.Context, input *ignoreInboxRequest) (*inboxItemOutput, error) {
		item, err := svc.IgnoreInboxItem(ctx, input.ID, input.Body.ResolutionNote)
		if err != nil {
			return nil, mapDiscoveryError(err)
		}
		return &inboxItemOutput{Body: item}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "unignore-discovery-inbox-item",
		Method:      http.MethodPost,
		Path:        "/api/v1/discovery/inbox/{id}/unignore",
		Summary:     "Restore ignored Discovery Inbox item",
		Description: "Restores a previously ignored Discovery Inbox finding back to pending status.",
		Tags:        []string{"Discovery"},
		Security:    protectedSecurity(auth.ScopeWrite),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeWrite)},
	}, func(ctx context.Context, input *inboxItemIDInput) (*inboxItemOutput, error) {
		item, err := svc.UnignoreInboxItem(ctx, input.ID)
		if err != nil {
			return nil, mapDiscoveryError(err)
		}
		return &inboxItemOutput{Body: item}, nil
	})
}
