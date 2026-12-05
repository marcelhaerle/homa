package api

import (
	"context"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"homa/internal/auth"
	"homa/internal/checks"
	"homa/internal/inventory"
	"homa/internal/wiki"
)

type globalSearchInput struct {
	Q     string `query:"q" doc:"Search query matching Nodes, Subnets, IP Allocations (IP/MAC), Services (name/port/URL/app type), Checks, Tags, and Wiki Pages"`
	Limit int    `query:"limit" default:"5" minimum:"1" maximum:"25" doc:"Maximum results returned per entity group"`
}

type globalSearchOutput struct {
	Body inventory.GlobalSearchResult
}

func registerSearchRoutes(humaAPI huma.API, authSvc *auth.Service, invSvc *inventory.Service, wikiSvc *wiki.Service, checkSvc *checks.Service) {
	huma.Register(humaAPI, huma.Operation{
		OperationID: "global-search",
		Method:      http.MethodGet,
		Path:        "/api/v1/search",
		Summary:     "Global cross-entity search",
		Description: "Searches across Nodes, Subnets, IP Allocations (IP and MAC), Services (name, port, URL, app type), Checks, Tags, and Wiki Pages, returning relevance-ranked grouped results.",
		Tags:        []string{"Search"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(ctx context.Context, input *globalSearchInput) (*globalSearchOutput, error) {
		res, err := invSvc.GlobalSearch(ctx, input.Q, input.Limit)
		if err != nil {
			return nil, mapInventoryError(err)
		}
		if checkSvc != nil && strings.TrimSpace(input.Q) != "" {
			checkHits, err := checkSvc.SearchChecks(ctx, input.Q, input.Limit)
			if err != nil {
				return nil, mapCheckError(err)
			}
			hits := make([]inventory.SearchCheckHit, 0, len(checkHits))
			for _, h := range checkHits {
				hits = append(hits, inventory.SearchCheckHit{
					ID:     h.ID,
					Name:   h.Name,
					Type:   string(h.Type),
					Target: h.Target,
					Health: string(h.Health),
				})
			}
			res.Checks = hits
			res.Total += len(hits)
		}
		if wikiSvc != nil && strings.TrimSpace(input.Q) != "" {
			wikiHits, err := wikiSvc.SearchPages(ctx, input.Q, input.Limit)
			if err != nil {
				return nil, mapWikiError(err)
			}
			pages := make([]inventory.SearchWikiPageHit, 0, len(wikiHits))
			for _, h := range wikiHits {
				pages = append(pages, inventory.SearchWikiPageHit{
					ID:    h.ID,
					Title: h.Title,
					Path:  h.Path,
				})
			}
			res.Pages = pages
			res.Total += len(pages)
		}
		return &globalSearchOutput{Body: res}, nil
	})
}
