package api

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"homa/internal/auth"
	"homa/internal/checks"
	"homa/internal/inventory"
)

type listServicesInput struct {
	Search   string `query:"search" doc:"Case-insensitive substring search by service name, port, URL, app type, node name, IP address, or notes"`
	NodeID   string `query:"node_id" doc:"Filter services hosted on a specific Node ID"`
	Status   string `query:"status" enum:",active,planned,degraded,maintenance,offline,deprecated" doc:"Filter by operational status"`
	Protocol string `query:"protocol" enum:",tcp,udp,http,https" doc:"Filter by transport/application protocol"`
	AppType  string `query:"app_type" doc:"Filter by application type or signature"`
	TagID    string `query:"tag_id" doc:"Filter services assigned a specific tag ID"`
	SortBy   string `query:"sort_by" default:"name" enum:"name,node_name,port,protocol,app_type,status,updated_at" doc:"Column to sort by"`
	SortDir  string `query:"sort_dir" default:"asc" enum:"asc,desc" doc:"Sort direction"`
	Page     int    `query:"page" default:"1" minimum:"1" doc:"1-indexed page number"`
	PageSize int    `query:"page_size" default:"25" minimum:"1" maximum:"100" doc:"Items per page"`
}

type listServicesOutput struct {
	Body inventory.ServiceListResult
}

type createServiceBody struct {
	Name           string   `json:"name" required:"true" minLength:"1" maxLength:"120" doc:"Service or application name"`
	NodeID         string   `json:"node_id" required:"true" minLength:"1" doc:"Hosting inventory Node ID"`
	IPAllocationID *string  `json:"ip_allocation_id,omitempty" doc:"Optional linked IP Allocation ID (must belong to node_id if node-bound)"`
	Port           *int     `json:"port,omitempty" doc:"Optional listening network port (1-65535)"`
	Protocol       string   `json:"protocol,omitempty" enum:"tcp,udp,http,https" doc:"Transport/application protocol (defaults to tcp)"`
	URL            string   `json:"url,omitempty" doc:"Optional full http(s) URL or relative path"`
	AppType        string   `json:"app_type,omitempty" doc:"Optional application type or fingerprint signature"`
	Status         string   `json:"status,omitempty" enum:"active,planned,degraded,maintenance,offline,deprecated" doc:"Operational status (defaults to active)"`
	TagIDs         []string `json:"tag_ids,omitempty" doc:"Shared tag IDs to assign"`
	Notes          string   `json:"notes,omitempty" doc:"Markdown documentation notes"`
}

type createServiceRequest struct {
	Body createServiceBody
}

type updateServiceBody struct {
	Name           *string   `json:"name,omitempty" minLength:"1" maxLength:"120" doc:"Updated service name"`
	NodeID         *string   `json:"node_id,omitempty" minLength:"1" doc:"Updated hosting Node ID"`
	IPAllocationID *string   `json:"ip_allocation_id,omitempty" doc:"Updated linked IP Allocation ID, or empty string to unlink"`
	Port           *int      `json:"port,omitempty" doc:"Updated port (1-65535), or 0 to clear"`
	Protocol       *string   `json:"protocol,omitempty" enum:"tcp,udp,http,https" doc:"Updated transport/application protocol"`
	URL            *string   `json:"url,omitempty" doc:"Updated http(s) URL or relative path, or empty string to clear"`
	AppType        *string   `json:"app_type,omitempty" doc:"Updated application type or signature"`
	Status         *string   `json:"status,omitempty" enum:"active,planned,degraded,maintenance,offline,deprecated" doc:"Updated operational status"`
	TagIDs         *[]string `json:"tag_ids,omitempty" doc:"Complete replacement list of assigned tag IDs"`
	Notes          *string   `json:"notes,omitempty" doc:"Updated Markdown documentation notes"`
}

type updateServiceRequest struct {
	ID   string `path:"id" doc:"Service ID"`
	Body updateServiceBody
}

type serviceIDInput struct {
	ID string `path:"id" doc:"Service ID"`
}

type serviceOutput struct {
	Body inventory.HostedService
}

func registerServiceRoutes(humaAPI huma.API, authSvc *auth.Service, invSvc *inventory.Service, checksSvc *checks.Service) {
	huma.Register(humaAPI, huma.Operation{
		OperationID: "list-services",
		Method:      http.MethodGet,
		Path:        "/api/v1/services",
		Summary:     "List services",
		Description: "Returns a filtered, sorted, paginated directory of homelab services and applications.",
		Tags:        []string{"Services"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(ctx context.Context, input *listServicesInput) (*listServicesOutput, error) {
		res, err := invSvc.ListServices(ctx, inventory.ListServicesInput{
			Search:   input.Search,
			NodeID:   input.NodeID,
			Status:   input.Status,
			Protocol: input.Protocol,
			AppType:  input.AppType,
			TagID:    input.TagID,
			SortBy:   input.SortBy,
			SortDir:  input.SortDir,
			Page:     input.Page,
			PageSize: input.PageSize,
		})
		if err != nil {
			return nil, mapInventoryError(err)
		}
		if err := enrichEntityHealth(ctx, checksSvc, "service", res.Items, func(s *inventory.HostedService) string { return s.ID }, func(s *inventory.HostedService, h string) { s.Health = h }); err != nil {
			return nil, huma.Error500InternalServerError("failed to resolve service health", err)
		}
		return &listServicesOutput{Body: res}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID:   "create-service",
		Method:        http.MethodPost,
		Path:          "/api/v1/services",
		Summary:       "Create service",
		Description:   "Catalogs a new application or service linked to a hosting Node and optional IP Allocation.",
		Tags:          []string{"Services"},
		DefaultStatus: http.StatusCreated,
		Security:      protectedSecurity(auth.ScopeWrite),
		Middlewares:   huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeWrite)},
	}, func(ctx context.Context, input *createServiceRequest) (*serviceOutput, error) {
		svc, err := invSvc.CreateService(ctx, inventory.CreateServiceInput{
			Name:           input.Body.Name,
			NodeID:         input.Body.NodeID,
			IPAllocationID: input.Body.IPAllocationID,
			Port:           input.Body.Port,
			Protocol:       input.Body.Protocol,
			URL:            input.Body.URL,
			AppType:        input.Body.AppType,
			Status:         input.Body.Status,
			TagIDs:         input.Body.TagIDs,
			Notes:          input.Body.Notes,
		})
		if err != nil {
			return nil, mapInventoryError(err)
		}
		return &serviceOutput{Body: svc}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "get-service",
		Method:      http.MethodGet,
		Path:        "/api/v1/services/{id}",
		Summary:     "Get service detail",
		Description: "Returns full metadata, linked Node and IP Allocation, tags, and Markdown notes for a service.",
		Tags:        []string{"Services"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(ctx context.Context, input *serviceIDInput) (*serviceOutput, error) {
		svc, err := invSvc.GetService(ctx, input.ID)
		if err != nil {
			return nil, mapInventoryError(err)
		}
		single := []inventory.HostedService{svc}
		if err := enrichEntityHealth(ctx, checksSvc, "service", single, func(s *inventory.HostedService) string { return s.ID }, func(s *inventory.HostedService, h string) { s.Health = h }); err != nil {
			return nil, huma.Error500InternalServerError("failed to resolve service health", err)
		}
		return &serviceOutput{Body: single[0]}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "update-service",
		Method:      http.MethodPatch,
		Path:        "/api/v1/services/{id}",
		Summary:     "Update service",
		Description: "Updates service metadata, Node/IP linkage (enforcing node-bound IP integrity), tags, or Markdown notes.",
		Tags:        []string{"Services"},
		Security:    protectedSecurity(auth.ScopeWrite),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeWrite)},
	}, func(ctx context.Context, input *updateServiceRequest) (*serviceOutput, error) {
		svc, err := invSvc.UpdateService(ctx, input.ID, inventory.UpdateServiceInput{
			Name:           input.Body.Name,
			NodeID:         input.Body.NodeID,
			IPAllocationID: input.Body.IPAllocationID,
			Port:           input.Body.Port,
			Protocol:       input.Body.Protocol,
			URL:            input.Body.URL,
			AppType:        input.Body.AppType,
			Status:         input.Body.Status,
			TagIDs:         input.Body.TagIDs,
			Notes:          input.Body.Notes,
		})
		if err != nil {
			return nil, mapInventoryError(err)
		}
		return &serviceOutput{Body: svc}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID:   "delete-service",
		Method:        http.MethodDelete,
		Path:          "/api/v1/services/{id}",
		Summary:       "Delete service",
		Description:   "Removes a service and its tag assignments from inventory.",
		Tags:          []string{"Services"},
		DefaultStatus: http.StatusNoContent,
		Security:      protectedSecurity(auth.ScopeWrite),
		Middlewares:   huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeWrite)},
	}, func(ctx context.Context, input *serviceIDInput) (*struct{}, error) {
		if err := invSvc.DeleteService(ctx, input.ID); err != nil {
			return nil, mapInventoryError(err)
		}
		return nil, nil
	})
}
