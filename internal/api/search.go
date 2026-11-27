package api

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"homa/internal/auth"
	"homa/internal/inventory"
)

type globalSearchInput struct {
	Q     string `query:"q" doc:"Search query matching Nodes, Subnets, IP Allocations (IP/MAC), Services (name/port/URL/app type), and Tags"`
	Limit int    `query:"limit" default:"5" minimum:"1" maximum:"25" doc:"Maximum results returned per entity group"`
}

type globalSearchOutput struct {
	Body inventory.GlobalSearchResult
}

func registerSearchRoutes(humaAPI huma.API, authSvc *auth.Service, invSvc *inventory.Service) {
	huma.Register(humaAPI, huma.Operation{
		OperationID: "global-search",
		Method:      http.MethodGet,
		Path:        "/api/v1/search",
		Summary:     "Global cross-entity search",
		Description: "Searches across Nodes, Subnets, IP Allocations (IP and MAC), Services (name, port, URL, app type), and Tags, returning relevance-ranked grouped results.",
		Tags:        []string{"Search"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(ctx context.Context, input *globalSearchInput) (*globalSearchOutput, error) {
		res, err := invSvc.GlobalSearch(ctx, input.Q, input.Limit)
		if err != nil {
			return nil, mapInventoryError(err)
		}
		return &globalSearchOutput{Body: res}, nil
	})
}
