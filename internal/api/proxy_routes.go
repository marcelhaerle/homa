package api

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"homa/internal/auth"
	"homa/internal/inventory"
)

type listProxyRoutesInput struct {
	Search    string `query:"search" doc:"Case-insensitive substring search by hostname, upstream, service, target, TLS mode, directives, or notes"`
	TargetID  string `query:"target_id" doc:"Filter reverse proxy routes assigned to a specific target"`
	ServiceID string `query:"service_id" doc:"Filter reverse proxy routes linked to a specific Service ID"`
	TLSMode   string `query:"tls_mode" enum:",auto,internal,off,custom" doc:"Filter by TLS mode"`
	Enabled   string `query:"enabled" enum:",true,false" doc:"Filter by enabled state"`
	TagID     string `query:"tag_id" doc:"Filter routes assigned a specific tag ID"`
	SortBy    string `query:"sort_by" default:"hostname" enum:"hostname,service_name,target_id,tls_mode,enabled,updated_at" doc:"Column to sort by"`
	SortDir   string `query:"sort_dir" default:"asc" enum:"asc,desc" doc:"Sort direction"`
	Page      int    `query:"page" default:"1" minimum:"1" doc:"1-indexed page number"`
	PageSize  int    `query:"page_size" default:"25" minimum:"1" maximum:"100" doc:"Items per page"`
}

type listProxyRoutesOutput struct {
	Body inventory.ReverseProxyRouteListResult
}

type createProxyRouteBody struct {
	Hostname         string   `json:"hostname" required:"true" minLength:"1" maxLength:"253" doc:"External or internal domain/hostname (supports leading wildcard *.)"`
	ServiceID        *string  `json:"service_id,omitempty" doc:"Optional linked upstream Service ID (mutually exclusive with upstream_url)"`
	UpstreamURL      string   `json:"upstream_url,omitempty" doc:"Optional explicit http(s) upstream URL (mutually exclusive with service_id)"`
	TargetID         *string  `json:"target_id,omitempty" doc:"Optional reverse proxy automation target identifier"`
	TLSMode          string   `json:"tls_mode,omitempty" enum:"auto,internal,off,custom" doc:"TLS termination mode (defaults to auto)"`
	CustomDirectives string   `json:"custom_directives,omitempty" doc:"Optional custom Caddy directive snippet"`
	Enabled          *bool    `json:"enabled,omitempty" doc:"Whether this route is enabled (defaults to true)"`
	TagIDs           []string `json:"tag_ids,omitempty" doc:"Shared tag IDs to assign"`
	Notes            string   `json:"notes,omitempty" doc:"Markdown documentation notes"`
}

type createProxyRouteRequest struct {
	Body createProxyRouteBody
}

type updateProxyRouteBody struct {
	Hostname         *string   `json:"hostname,omitempty" minLength:"1" maxLength:"253" doc:"Updated hostname/domain"`
	ServiceID        *string   `json:"service_id,omitempty" doc:"Updated linked upstream Service ID, or empty string to clear"`
	UpstreamURL      *string   `json:"upstream_url,omitempty" doc:"Updated explicit upstream URL, or empty string to clear"`
	TargetID         *string   `json:"target_id,omitempty" doc:"Updated target identifier, or empty string to clear"`
	TLSMode          *string   `json:"tls_mode,omitempty" enum:"auto,internal,off,custom" doc:"Updated TLS mode"`
	CustomDirectives *string   `json:"custom_directives,omitempty" doc:"Updated custom Caddy directive snippet"`
	Enabled          *bool     `json:"enabled,omitempty" doc:"Updated enabled state"`
	TagIDs           *[]string `json:"tag_ids,omitempty" doc:"Complete replacement list of assigned tag IDs"`
	Notes            *string   `json:"notes,omitempty" doc:"Updated Markdown documentation notes"`
}

type updateProxyRouteRequest struct {
	ID   string `path:"id" doc:"Reverse Proxy Route ID"`
	Body updateProxyRouteBody
}

type proxyRouteIDInput struct {
	ID string `path:"id" doc:"Reverse Proxy Route ID"`
}

type proxyRouteOutput struct {
	Body inventory.ReverseProxyRoute
}

func registerProxyRouteRoutes(humaAPI huma.API, authSvc *auth.Service, invSvc *inventory.Service) {
	huma.Register(humaAPI, huma.Operation{
		OperationID: "list-proxy-routes",
		Method:      http.MethodGet,
		Path:        "/api/v1/proxy-routes",
		Summary:     "List reverse proxy routes",
		Description: "Returns a filtered, sorted, paginated list of reverse proxy routes with resolved upstreams and tags.",
		Tags:        []string{"Reverse Proxy Routes"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(ctx context.Context, input *listProxyRoutesInput) (*listProxyRoutesOutput, error) {
		enabled, err := parseOptionalBoolQuery(input.Enabled)
		if err != nil {
			return nil, huma.Error422UnprocessableEntity("invalid enabled query parameter")
		}
		res, err := invSvc.ListReverseProxyRoutes(ctx, inventory.ListReverseProxyRoutesInput{
			Search:    input.Search,
			TargetID:  input.TargetID,
			ServiceID: input.ServiceID,
			TLSMode:   input.TLSMode,
			Enabled:   enabled,
			TagID:     input.TagID,
			SortBy:    input.SortBy,
			SortDir:   input.SortDir,
			Page:      input.Page,
			PageSize:  input.PageSize,
		})
		if err != nil {
			return nil, mapInventoryError(err)
		}
		return &listProxyRoutesOutput{Body: res}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID:   "create-proxy-route",
		Method:        http.MethodPost,
		Path:          "/api/v1/proxy-routes",
		Summary:       "Create reverse proxy route",
		Description:   "Creates a reverse proxy route mapping a hostname to an upstream Service or explicit URL, preventing duplicate hostnames on the same target.",
		Tags:          []string{"Reverse Proxy Routes"},
		DefaultStatus: http.StatusCreated,
		Security:      protectedSecurity(auth.ScopeWrite),
		Middlewares:   huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeWrite)},
	}, func(ctx context.Context, input *createProxyRouteRequest) (*proxyRouteOutput, error) {
		route, err := invSvc.CreateReverseProxyRoute(ctx, inventory.CreateReverseProxyRouteInput{
			Hostname:         input.Body.Hostname,
			ServiceID:        input.Body.ServiceID,
			UpstreamURL:      input.Body.UpstreamURL,
			TargetID:         input.Body.TargetID,
			TLSMode:          input.Body.TLSMode,
			CustomDirectives: input.Body.CustomDirectives,
			Enabled:          input.Body.Enabled,
			TagIDs:           input.Body.TagIDs,
			Notes:            input.Body.Notes,
		})
		if err != nil {
			return nil, mapInventoryError(err)
		}
		return &proxyRouteOutput{Body: route}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "get-proxy-route",
		Method:      http.MethodGet,
		Path:        "/api/v1/proxy-routes/{id}",
		Summary:     "Get reverse proxy route",
		Description: "Returns full metadata, dynamically resolved upstream, TLS configuration, custom Caddy directives, tags, and notes.",
		Tags:        []string{"Reverse Proxy Routes"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(ctx context.Context, input *proxyRouteIDInput) (*proxyRouteOutput, error) {
		route, err := invSvc.GetReverseProxyRoute(ctx, input.ID)
		if err != nil {
			return nil, mapInventoryError(err)
		}
		return &proxyRouteOutput{Body: route}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "update-proxy-route",
		Method:      http.MethodPatch,
		Path:        "/api/v1/proxy-routes/{id}",
		Summary:     "Update reverse proxy route",
		Description: "Updates a reverse proxy route's hostname, upstream, target, TLS mode, custom directives, enabled flag, tags, or notes.",
		Tags:        []string{"Reverse Proxy Routes"},
		Security:    protectedSecurity(auth.ScopeWrite),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeWrite)},
	}, func(ctx context.Context, input *updateProxyRouteRequest) (*proxyRouteOutput, error) {
		route, err := invSvc.UpdateReverseProxyRoute(ctx, input.ID, inventory.UpdateReverseProxyRouteInput{
			Hostname:         input.Body.Hostname,
			ServiceID:        input.Body.ServiceID,
			UpstreamURL:      input.Body.UpstreamURL,
			TargetID:         input.Body.TargetID,
			TLSMode:          input.Body.TLSMode,
			CustomDirectives: input.Body.CustomDirectives,
			Enabled:          input.Body.Enabled,
			TagIDs:           input.Body.TagIDs,
			Notes:            input.Body.Notes,
		})
		if err != nil {
			return nil, mapInventoryError(err)
		}
		return &proxyRouteOutput{Body: route}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID:   "delete-proxy-route",
		Method:        http.MethodDelete,
		Path:          "/api/v1/proxy-routes/{id}",
		Summary:       "Delete reverse proxy route",
		Description:   "Removes a reverse proxy route and its tag assignments from inventory.",
		Tags:          []string{"Reverse Proxy Routes"},
		DefaultStatus: http.StatusNoContent,
		Security:      protectedSecurity(auth.ScopeWrite),
		Middlewares:   huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeWrite)},
	}, func(ctx context.Context, input *proxyRouteIDInput) (*struct{}, error) {
		if err := invSvc.DeleteReverseProxyRoute(ctx, input.ID); err != nil {
			return nil, mapInventoryError(err)
		}
		return nil, nil
	})
}
