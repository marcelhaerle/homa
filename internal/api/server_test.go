package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"homa/internal/api"
	"homa/internal/auth"
	"homa/internal/automation"
	"homa/internal/checks"
	"homa/internal/db"
	"homa/internal/inventory"
	"homa/internal/jobs"
	"homa/internal/secrets"
	"homa/internal/system"
	"homa/internal/wiki"
)

func newTestHandler(t *testing.T) http.Handler {
	t.Helper()

	ctx := context.Background()
	conn, err := db.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open in-memory db: %v", err)
	}
	t.Cleanup(func() {
		if closeErr := conn.Close(); closeErr != nil {
			t.Errorf("close db: %v", closeErr)
		}
	})

	repo := db.NewSQLiteSystemRepository(conn)
	svc := system.NewService(repo, "0.1.0-test")
	authRepo := db.NewSQLiteAuthRepository(conn)
	authSvc := auth.NewService(authRepo)
	invRepo := db.NewSQLiteInventoryRepository(conn)
	invSvc := inventory.NewService(invRepo)
	autoRepo := db.NewSQLiteAutomationRepository(conn)
	autoSvc := automation.NewService(autoRepo, secrets.NewVault(""), automation.DefaultRegistry(nil))
	jobRepo := db.NewSQLiteJobRepository(conn)
	jobRunner := jobs.NewRunner(jobRepo, jobs.Options{WorkerCount: 1, SchedulerInterval: time.Hour})
	checkRepo := db.NewSQLiteCheckRepository(conn)
	checkResultRepo := db.NewSQLCheckResultRepository(conn)
	checkSvc := checks.NewService(checkRepo, checkResultRepo, checks.Options{})
	wikiRepo := db.NewSQLiteWikiRepository(conn)
	wikiSvc := wiki.NewService(wikiRepo, wiki.WithMentionables(wiki.AllEntityMentionables(invRepo, autoRepo, checkRepo)...))

	staticFS := fstest.MapFS{
		"index.html":    &fstest.MapFile{Data: []byte("<!doctype html><html><body>Homa App</body></html>")},
		"assets/app.js": &fstest.MapFile{Data: []byte("console.log('homa');")},
	}

	return api.NewServer(api.Dependencies{
		System:     svc,
		Auth:       authSvc,
		Inventory:  invSvc,
		Automation: autoSvc,
		Jobs:       jobRunner,
		Wiki:       wikiSvc,
		Checks:     checkSvc,
		StaticFS:   staticFS,
	}).Handler()
}

func TestSystemHealthEndpointReturnsHealthySQLiteStatus(t *testing.T) {
	t.Parallel()

	handler := newTestHandler(t)
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/system/health", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var payload struct {
		Status    string `json:"status"`
		Version   string `json:"version"`
		Timestamp string `json:"timestamp"`
		Database  struct {
			Status        string `json:"status"`
			Driver        string `json:"driver"`
			JournalMode   string `json:"journal_mode"`
			SchemaVersion int64  `json:"schema_version"`
		} `json:"database"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode health response: %v", err)
	}

	if payload.Status != "ok" {
		t.Errorf("expected status=ok, got %q", payload.Status)
	}
	if payload.Version != "0.1.0-test" {
		t.Errorf("expected version=0.1.0-test, got %q", payload.Version)
	}
	if _, err := time.Parse(time.RFC3339Nano, payload.Timestamp); err != nil {
		t.Errorf("expected valid RFC3339 timestamp, got %q: %v", payload.Timestamp, err)
	}
	if payload.Database.Status != "ok" {
		t.Errorf("expected database.status=ok, got %q", payload.Database.Status)
	}
	if payload.Database.Driver != "sqlite" {
		t.Errorf("expected database.driver=sqlite, got %q", payload.Database.Driver)
	}
	if payload.Database.SchemaVersion < 1 {
		t.Errorf("expected database.schema_version>=1, got %d", payload.Database.SchemaVersion)
	}
}

func TestOpenAPIAndDocsEndpoints(t *testing.T) {
	t.Parallel()

	handler := newTestHandler(t)

	specReq := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/openapi.json", nil)
	specRec := httptest.NewRecorder()
	handler.ServeHTTP(specRec, specReq)

	if specRec.Code != http.StatusOK {
		t.Fatalf("expected openapi status 200, got %d", specRec.Code)
	}

	var doc struct {
		OpenAPI string `json:"openapi"`
		Info    struct {
			Title string `json:"title"`
		} `json:"info"`
		Paths map[string]any `json:"paths"`
	}
	if err := json.Unmarshal(specRec.Body.Bytes(), &doc); err != nil {
		t.Fatalf("decode openapi json: %v", err)
	}
	if !strings.HasPrefix(doc.OpenAPI, "3.1") {
		t.Errorf("expected OpenAPI 3.1.x, got %q", doc.OpenAPI)
	}
	if doc.Info.Title != "Homa API" {
		t.Errorf("expected title 'Homa API', got %q", doc.Info.Title)
	}
	if _, ok := doc.Paths["/api/v1/system/health"]; !ok {
		t.Errorf("expected /api/v1/system/health in OpenAPI paths, got %v", doc.Paths)
	}

	docsReq := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/docs", nil)
	docsRec := httptest.NewRecorder()
	handler.ServeHTTP(docsRec, docsReq)

	if docsRec.Code != http.StatusOK {
		t.Fatalf("expected docs status 200, got %d", docsRec.Code)
	}
	if !strings.Contains(docsRec.Header().Get("Content-Type"), "text/html") {
		t.Errorf("expected HTML docs response, got %q", docsRec.Header().Get("Content-Type"))
	}
}

func TestEmbeddedSPAServingAndAPINotFoundBoundary(t *testing.T) {
	t.Parallel()

	handler := newTestHandler(t)

	tests := []struct {
		name           string
		path           string
		wantStatus     int
		wantBodySubstr string
	}{
		{
			name:           "root serves index html",
			path:           "/",
			wantStatus:     http.StatusOK,
			wantBodySubstr: "Homa App",
		},
		{
			name:           "client route falls back to index html",
			path:           "/inventory/nodes",
			wantStatus:     http.StatusOK,
			wantBodySubstr: "Homa App",
		},
		{
			name:           "static asset serves directly",
			path:           "/assets/app.js",
			wantStatus:     http.StatusOK,
			wantBodySubstr: "console.log('homa');",
		},
		{
			name:           "unknown api route returns 404 instead of spa html",
			path:           "/api/v1/nonexistent",
			wantStatus:     http.StatusNotFound,
			wantBodySubstr: "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, tc.path, nil)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("GET %s: expected status %d, got %d (body: %s)", tc.path, tc.wantStatus, rec.Code, rec.Body.String())
			}
			if tc.wantBodySubstr != "" && !strings.Contains(rec.Body.String(), tc.wantBodySubstr) {
				t.Fatalf("GET %s: expected body containing %q, got %q", tc.path, tc.wantBodySubstr, rec.Body.String())
			}
			if tc.wantStatus == http.StatusNotFound && strings.Contains(rec.Body.String(), "Homa App") {
				t.Fatalf("GET %s: unknown API route leaked SPA HTML fallback", tc.path)
			}
		})
	}
}
