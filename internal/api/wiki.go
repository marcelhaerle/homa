package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"homa/internal/auth"
	"homa/internal/wiki"
)

// WikiTreeResponse wraps the root Wiki Pages and their nested descendants.
type WikiTreeResponse struct {
	Roots []wiki.PageTreeItem `json:"roots" doc:"Top-level Wiki Pages with recursively nested children"`
}

// WikiTagFilterInput parses repeated tag_id query parameters for Wiki listing endpoints.
type WikiTagFilterInput struct {
	TagIDs []string `query:"tag_id" doc:"Filter Wiki Pages by one or more shared tag IDs"`
}

// Resolve populates TagIDs from repeated tag_id query parameters.
func (i *WikiTagFilterInput) Resolve(ctx huma.Context) []error {
	u := ctx.URL()
	if raw := u.Query()["tag_id"]; len(raw) > 0 {
		i.TagIDs = raw
	}
	return nil
}

type wikiTreeInput struct {
	WikiTagFilterInput
}

type wikiTreeOutput struct {
	Body WikiTreeResponse
}

// RecentWikiPagesResponse wraps the most recently updated Wiki Pages.
type RecentWikiPagesResponse struct {
	Pages []wiki.PageSummary `json:"pages" doc:"Most recently updated Wiki Pages"`
}

type recentWikiPagesInput struct {
	Limit int `query:"limit" default:"10" minimum:"1" maximum:"50" doc:"Maximum number of recent pages to return"`
	WikiTagFilterInput
}

type recentWikiPagesOutput struct {
	Body RecentWikiPagesResponse
}

type wikiPageByPathInput struct {
	Path string `query:"path" required:"true" minLength:"1" doc:"Slash-delimited Wiki Page Path (e.g. network/vlans/iot)"`
}

type wikiSearchInput struct {
	Query string `query:"q" doc:"Free-text search query matching Wiki Page titles and bodies (prefix matching supported)"`
	Limit int    `query:"limit" default:"20" minimum:"1" maximum:"50" doc:"Maximum number of search hits to return"`
}

// WikiSearchResponse wraps ranked full-text Wiki Page search results.
type WikiSearchResponse struct {
	Query   string           `json:"query" doc:"Normalized search query"`
	Results []wiki.SearchHit `json:"results" doc:"Ranked Wiki Page search hits with highlighted snippets"`
}

type wikiSearchOutput struct {
	Body WikiSearchResponse
}

type createWikiPageBody struct {
	Title        string   `json:"title" required:"true" minLength:"1" maxLength:"200" doc:"Page title"`
	Slug         string   `json:"slug,omitempty" maxLength:"120" doc:"Optional URL slug (auto-generated from title when omitted)"`
	Body         string   `json:"body,omitempty" doc:"Markdown body content"`
	ParentPageID *string  `json:"parent_page_id,omitempty" doc:"Optional parent Page ID"`
	TagIDs       []string `json:"tag_ids,omitempty" doc:"Shared tag IDs to assign"`
}

type createWikiPageRequest struct {
	Body createWikiPageBody
}

type updateWikiPageBody struct {
	Title             *string    `json:"title,omitempty" minLength:"1" maxLength:"200" doc:"Updated Page title"`
	Slug              *string    `json:"slug,omitempty" minLength:"1" maxLength:"120" doc:"Updated URL slug"`
	Body              *string    `json:"body,omitempty" doc:"Updated Markdown body content"`
	ParentPageID      *string    `json:"parent_page_id,omitempty" doc:"Updated parent Page ID, or empty string to move to root"`
	TagIDs            *[]string  `json:"tag_ids,omitempty" doc:"Complete replacement list of assigned tag IDs"`
	ExpectedUpdatedAt *time.Time `json:"expected_updated_at,omitempty" doc:"Optional optimistic-concurrency precondition matching the Page's updated_at timestamp. Omit to overwrite unconditionally."`
}

type updateWikiPageRequest struct {
	ID   string `path:"id" doc:"Wiki Page ID"`
	Body updateWikiPageBody
}

type moveWikiPageBody struct {
	ParentPageID      *string    `json:"parent_page_id,omitempty" doc:"Target parent Page ID, or empty string / null to move to root"`
	ExpectedUpdatedAt *time.Time `json:"expected_updated_at,omitempty" doc:"Optional optimistic-concurrency precondition matching the Page's updated_at timestamp. Omit to move unconditionally."`
}

type moveWikiPageRequest struct {
	ID   string `path:"id" doc:"Wiki Page ID"`
	Body moveWikiPageBody
}

type wikiPageIDInput struct {
	ID string `path:"id" doc:"Wiki Page ID"`
}

type wikiPageOutput struct {
	Body wiki.Page
}

// WikiBacklinksResponse wraps the Wiki Pages that mention a target.
type WikiBacklinksResponse struct {
	Pages []wiki.PageSummary `json:"pages" doc:"Wiki Pages that mention this target"`
}

type wikiBacklinksInput struct {
	TargetType string `path:"target_type" minLength:"1" doc:"Registered mentionable type key (e.g. node, subnet, ip, service, dns_zone, dns_record, proxy_route, automation_target, page)"`
	TargetID   string `path:"target_id" minLength:"1" doc:"Target identifier"`
}

type wikiBacklinksOutput struct {
	Body WikiBacklinksResponse
}

type wikiMentionAutocompleteInput struct {
	Query string `query:"q" doc:"Search query for matching mentionable targets"`
	Limit int    `query:"limit" default:"10" minimum:"1" maximum:"50" doc:"Maximum number of results to return"`
}

// WikiMentionAutocompleteResponse wraps ranked mentionable autocomplete results.
type WikiMentionAutocompleteResponse struct {
	Query   string                     `json:"query" doc:"Normalized search query"`
	Results []wiki.MentionSearchResult `json:"results" doc:"Matching mentionable targets across registered types"`
}

type wikiMentionAutocompleteOutput struct {
	Body WikiMentionAutocompleteResponse
}

func registerWikiRoutes(humaAPI huma.API, authSvc *auth.Service, wikiSvc *wiki.Service) {
	if wikiSvc == nil {
		return
	}

	huma.Register(humaAPI, huma.Operation{
		OperationID: "get-wiki-tree",
		Method:      http.MethodGet,
		Path:        "/api/v1/wiki/pages/tree",
		Summary:     "Get Wiki Page tree",
		Description: "Returns all Wiki Pages organized as a nested tree with siblings sorted alphabetically by title.",
		Tags:        []string{"Wiki"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(ctx context.Context, input *wikiTreeInput) (*wikiTreeOutput, error) {
		roots, err := wikiSvc.GetTree(ctx, input.TagIDs)
		if err != nil {
			return nil, mapWikiError(err)
		}
		return &wikiTreeOutput{Body: WikiTreeResponse{Roots: roots}}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "list-recent-wiki-pages",
		Method:      http.MethodGet,
		Path:        "/api/v1/wiki/pages/recent",
		Summary:     "List recently updated Wiki Pages",
		Description: "Returns the most recently updated Wiki Pages ordered by updated_at descending.",
		Tags:        []string{"Wiki"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(ctx context.Context, input *recentWikiPagesInput) (*recentWikiPagesOutput, error) {
		pages, err := wikiSvc.ListRecent(ctx, input.Limit, input.TagIDs)
		if err != nil {
			return nil, mapWikiError(err)
		}
		return &recentWikiPagesOutput{Body: RecentWikiPagesResponse{Pages: pages}}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "get-wiki-page-by-path",
		Method:      http.MethodGet,
		Path:        "/api/v1/wiki/pages/by-path",
		Summary:     "Get Wiki Page by Path",
		Description: "Looks up a Wiki Page by its slash-delimited ancestor-slug Path, resolving recorded Path redirects to the target Page and its canonical Path.",
		Tags:        []string{"Wiki"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(ctx context.Context, input *wikiPageByPathInput) (*wikiPageOutput, error) {
		page, err := wikiSvc.GetPageByPath(ctx, input.Path)
		if err != nil {
			return nil, mapWikiError(err)
		}
		return &wikiPageOutput{Body: page}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "search-wiki-pages",
		Method:      http.MethodGet,
		Path:        "/api/v1/wiki/pages/search",
		Summary:     "Full-text search Wiki Pages",
		Description: "Searches Wiki Page titles and bodies using SQLite FTS5 with prefix matching, weighting title matches above body matches and returning highlighted snippets.",
		Tags:        []string{"Wiki"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(ctx context.Context, input *wikiSearchInput) (*wikiSearchOutput, error) {
		hits, err := wikiSvc.SearchPages(ctx, input.Query, input.Limit)
		if err != nil {
			return nil, mapWikiError(err)
		}
		return &wikiSearchOutput{
			Body: WikiSearchResponse{
				Query:   input.Query,
				Results: hits,
			},
		}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID:   "create-wiki-page",
		Method:        http.MethodPost,
		Path:          "/api/v1/wiki/pages",
		Summary:       "Create Wiki Page",
		Description:   "Creates a new Wiki Page at root or under an optional parent Page.",
		Tags:          []string{"Wiki"},
		DefaultStatus: http.StatusCreated,
		Security:      protectedSecurity(auth.ScopeWrite),
		Middlewares:   huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeWrite)},
	}, func(ctx context.Context, input *createWikiPageRequest) (*wikiPageOutput, error) {
		page, err := wikiSvc.CreatePage(ctx, wiki.CreatePageInput{
			Title:        input.Body.Title,
			Slug:         input.Body.Slug,
			Body:         input.Body.Body,
			ParentPageID: input.Body.ParentPageID,
			TagIDs:       input.Body.TagIDs,
			EditorUserID: editorUserID(ctx),
		})
		if err != nil {
			return nil, mapWikiError(err)
		}
		return &wikiPageOutput{Body: page}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "get-wiki-page",
		Method:      http.MethodGet,
		Path:        "/api/v1/wiki/pages/{id}",
		Summary:     "Get Wiki Page by ID",
		Description: "Returns a Wiki Page including its Path, breadcrumbs, child count, and last editor.",
		Tags:        []string{"Wiki"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(ctx context.Context, input *wikiPageIDInput) (*wikiPageOutput, error) {
		page, err := wikiSvc.GetPageByID(ctx, input.ID)
		if err != nil {
			return nil, mapWikiError(err)
		}
		return &wikiPageOutput{Body: page}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "update-wiki-page",
		Method:      http.MethodPatch,
		Path:        "/api/v1/wiki/pages/{id}",
		Summary:     "Update Wiki Page",
		Description: "Updates a Wiki Page's title, slug, Markdown body, and/or parent Page. Returns 409 Conflict with the current Page when expected_updated_at is stale.",
		Tags:        []string{"Wiki"},
		Security:    protectedSecurity(auth.ScopeWrite),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeWrite)},
	}, func(ctx context.Context, input *updateWikiPageRequest) (*wikiPageOutput, error) {
		page, err := wikiSvc.UpdatePage(ctx, input.ID, wiki.UpdatePageInput{
			Title:             input.Body.Title,
			Slug:              input.Body.Slug,
			Body:              input.Body.Body,
			ParentPageID:      input.Body.ParentPageID,
			TagIDs:            input.Body.TagIDs,
			ExpectedUpdatedAt: input.Body.ExpectedUpdatedAt,
			EditorUserID:      editorUserID(ctx),
		})
		if err != nil {
			return nil, mapWikiError(err)
		}
		return &wikiPageOutput{Body: page}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "move-wiki-page",
		Method:      http.MethodPost,
		Path:        "/api/v1/wiki/pages/{id}/move",
		Summary:     "Move Wiki Page",
		Description: "Moves a Wiki Page under another Page or to the root. Rejects cyclic moves and returns 409 Conflict with the current Page when expected_updated_at is stale.",
		Tags:        []string{"Wiki"},
		Security:    protectedSecurity(auth.ScopeWrite),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeWrite)},
	}, func(ctx context.Context, input *moveWikiPageRequest) (*wikiPageOutput, error) {
		page, err := wikiSvc.MovePage(
			ctx,
			input.ID,
			input.Body.ParentPageID,
			input.Body.ExpectedUpdatedAt,
			editorUserID(ctx),
		)
		if err != nil {
			return nil, mapWikiError(err)
		}
		return &wikiPageOutput{Body: page}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "autocomplete-wiki-mentions",
		Method:      http.MethodGet,
		Path:        "/api/v1/wiki/mentions/autocomplete",
		Summary:     "Autocomplete Wiki Mentions",
		Description: "Searches across all registered mentionable types (such as Nodes and Wiki Pages) and returns typed autocomplete candidates.",
		Tags:        []string{"Wiki"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(ctx context.Context, input *wikiMentionAutocompleteInput) (*wikiMentionAutocompleteOutput, error) {
		results, err := wikiSvc.AutocompleteMentions(ctx, input.Query, input.Limit)
		if err != nil {
			return nil, mapWikiError(err)
		}
		return &wikiMentionAutocompleteOutput{
			Body: WikiMentionAutocompleteResponse{
				Query:   input.Query,
				Results: results,
			},
		}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "list-wiki-page-backlinks",
		Method:      http.MethodGet,
		Path:        "/api/v1/wiki/pages/{id}/backlinks",
		Summary:     "List Wiki Page Backlinks",
		Description: "Returns all Wiki Pages that mention the specified Wiki Page.",
		Tags:        []string{"Wiki"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(ctx context.Context, input *wikiPageIDInput) (*wikiBacklinksOutput, error) {
		pages, err := wikiSvc.ListPageBacklinks(ctx, input.ID)
		if err != nil {
			return nil, mapWikiError(err)
		}
		return &wikiBacklinksOutput{Body: WikiBacklinksResponse{Pages: pages}}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "list-wiki-backlinks",
		Method:      http.MethodGet,
		Path:        "/api/v1/wiki/backlinks/{target_type}/{target_id}",
		Summary:     "List Wiki Backlinks",
		Description: "Returns all Wiki Pages that mention any registered mentionable target (Entity or Page) by type and ID.",
		Tags:        []string{"Wiki"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(ctx context.Context, input *wikiBacklinksInput) (*wikiBacklinksOutput, error) {
		pages, err := wikiSvc.ListBacklinks(ctx, input.TargetType, input.TargetID)
		if err != nil {
			return nil, mapWikiError(err)
		}
		return &wikiBacklinksOutput{Body: WikiBacklinksResponse{Pages: pages}}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID:   "delete-wiki-page",
		Method:        http.MethodDelete,
		Path:          "/api/v1/wiki/pages/{id}",
		Summary:       "Delete Wiki Page",
		Description:   "Permanently deletes a Wiki Page and re-parents its direct children up one level in a single transaction. Rejects with 409 if any re-parented child's slug collides with an existing sibling.",
		Tags:          []string{"Wiki"},
		DefaultStatus: http.StatusNoContent,
		Security:      protectedSecurity(auth.ScopeWrite),
		Middlewares:   huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeWrite)},
	}, func(ctx context.Context, input *wikiPageIDInput) (*struct{}, error) {
		if err := wikiSvc.DeletePage(ctx, input.ID); err != nil {
			return nil, mapWikiError(err)
		}
		return nil, nil
	})
}

func editorUserID(ctx context.Context) string {
	if principal, ok := PrincipalFromContext(ctx); ok {
		return principal.User.ID
	}
	return ""
}

// WikiEditConflictError is returned with HTTP 409 Conflict when an update or move
// precondition fails because the Page changed after the client loaded it.
type WikiEditConflictError struct {
	Title       string    `json:"title" doc:"Short human-readable summary of the problem"`
	Status      int       `json:"status" doc:"HTTP status code (409)"`
	Detail      string    `json:"detail" doc:"Human-readable explanation of the edit conflict"`
	Code        string    `json:"code" doc:"Machine-readable conflict code (edit_conflict)"`
	CurrentPage wiki.Page `json:"current_page" doc:"The latest persisted version of the Wiki Page"`
}

func (e *WikiEditConflictError) Error() string {
	return e.Detail
}

// GetStatus returns the HTTP status code for the edit conflict response.
func (e *WikiEditConflictError) GetStatus() int {
	return e.Status
}

func mapWikiError(err error) error {
	var editConflict *wiki.EditConflictError
	if errors.As(err, &editConflict) {
		return &WikiEditConflictError{
			Title:       http.StatusText(http.StatusConflict),
			Status:      http.StatusConflict,
			Detail:      editConflict.Error(),
			Code:        "edit_conflict",
			CurrentPage: editConflict.CurrentPage,
		}
	}
	switch {
	case errors.Is(err, wiki.ErrNotFound):
		return huma.Error404NotFound(err.Error())
	case errors.Is(err, wiki.ErrConflict), errors.Is(err, wiki.ErrDeleteCollision):
		return huma.Error409Conflict(err.Error())
	case errors.Is(err, wiki.ErrValidation):
		return huma.Error422UnprocessableEntity(err.Error())
	default:
		return huma.Error500InternalServerError("wiki operation failed", err)
	}
}
