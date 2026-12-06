package api

import (
	"context"
	"encoding/json"
	"io/fs"
	"net/http"
	"path"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"homa/internal/auth"
	"homa/internal/automation"
	"homa/internal/checks"
	"homa/internal/discovery"
	"homa/internal/inventory"
	"homa/internal/jobs"
	"homa/internal/system"
	"homa/internal/webhooks"
	"homa/internal/wiki"
)

// Dependencies bundles domain services and static assets required by Server.
type Dependencies struct {
	System     *system.Service
	Auth       *auth.Service
	Inventory  *inventory.Service
	Automation *automation.Service
	Discovery  *discovery.Service
	Jobs       *jobs.Runner
	Webhooks   *webhooks.Service
	Wiki       *wiki.Service
	Checks     *checks.Service
	StaticFS   fs.FS
}

// Server bundles the HTTP router, Huma OpenAPI instance, and embedded SPA handler.
type Server struct {
	router chi.Router
	huma   huma.API
}

type healthOutput struct {
	Body system.Health
}

// NewServer builds the Chi + Huma v2 HTTP server and mounts the embedded SPA.
func NewServer(deps Dependencies) *Server {
	router := chi.NewRouter()
	router.Use(middleware.Recoverer)
	router.Use(withRequestMeta)

	cfg := huma.DefaultConfig("Homa API", "0.1.0")
	cfg.OpenAPIPath = "/api/openapi"
	cfg.DocsPath = "/api/docs"
	cfg.SchemasPath = "/api/schemas"
	cfg.Info.Description = "Homelab inventory, discovery, and infrastructure automation API."
	cfg.Components.SecuritySchemes = map[string]*huma.SecurityScheme{
		"sessionCookie": {
			Type: "apiKey",
			In:   "cookie",
			Name: auth.SessionCookieName,
		},
		"bearerAuth": {
			Type:         "http",
			Scheme:       "bearer",
			BearerFormat: "API Token",
		},
	}

	humaAPI := humachi.New(router, cfg)

	huma.Register(humaAPI, huma.Operation{
		OperationID: "get-system-health",
		Method:      http.MethodGet,
		Path:        "/api/v1/system/health",
		Summary:     "Get system health",
		Description: "Returns server status, version, and embedded SQLite readiness details.",
		Tags:        []string{"System"},
	}, func(ctx context.Context, _ *struct{}) (*healthOutput, error) {
		health, err := deps.System.Health(ctx)
		if err != nil {
			return nil, huma.Error503ServiceUnavailable("database health check failed", err)
		}
		return &healthOutput{Body: health}, nil
	})

	registerAuthRoutes(router, humaAPI, deps.Auth)
	registerInventoryRoutes(humaAPI, deps.Auth, deps.Inventory, deps.Checks)
	registerIPAMRoutes(humaAPI, deps.Auth, deps.Inventory)
	registerServiceRoutes(humaAPI, deps.Auth, deps.Inventory, deps.Checks)
	registerDNSRoutes(humaAPI, deps.Auth, deps.Inventory)
	registerProxyRouteRoutes(humaAPI, deps.Auth, deps.Inventory)
	registerSearchRoutes(humaAPI, deps.Auth, deps.Inventory, deps.Wiki, deps.Checks)
	registerAutomationRoutes(humaAPI, deps.Auth, deps.Automation)
	registerDiscoveryRoutes(humaAPI, deps.Auth, deps.Discovery)
	registerJobRoutes(router, humaAPI, deps.Auth, deps.Jobs, deps.Checks)
	registerWebhookRoutes(humaAPI, deps.Auth, deps.Webhooks)
	registerWikiRoutes(humaAPI, deps.Auth, deps.Wiki)
	registerCheckRoutes(humaAPI, deps.Auth, deps.Checks)
	registerDashboardRoutes(humaAPI, deps)

	// Explicitly return JSON 404 for unknown /api routes instead of falling through to SPA HTML.
	router.NotFound(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/api" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status": http.StatusNotFound,
				"title":  "Not Found",
				"detail": "API endpoint not found",
			})
			return
		}
		serveSPA(deps.StaticFS, w, r)
	})

	return &Server{
		router: router,
		huma:   humaAPI,
	}
}

// Handler returns the root http.Handler.
func (s *Server) Handler() http.Handler {
	return s.router
}

// OpenAPIJSON marshals the generated OpenAPI 3.1 document as indented JSON.
func (s *Server) OpenAPIJSON() ([]byte, error) {
	return json.MarshalIndent(s.huma.OpenAPI(), "", "  ")
}

func serveSPA(staticFS fs.FS, w http.ResponseWriter, r *http.Request) {
	if staticFS == nil {
		http.NotFound(w, r)
		return
	}

	cleaned := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if cleaned == "" {
		cleaned = "index.html"
	}

	if info, err := fs.Stat(staticFS, cleaned); err == nil && !info.IsDir() {
		http.ServeFileFS(w, r, staticFS, cleaned)
		return
	}

	http.ServeFileFS(w, r, staticFS, "index.html")
}
