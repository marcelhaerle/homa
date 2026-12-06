package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"homa/internal/api"
	"homa/internal/auth"
	"homa/internal/automation"
	"homa/internal/checks"
	"homa/internal/db"
	"homa/internal/discovery"
	"homa/internal/inventory"
	"homa/internal/jobs"
	"homa/internal/secrets"
	"homa/internal/system"
	"homa/internal/webhooks"
	"homa/internal/wiki"
	"homa/web"
)

// version can be overridden at build time via -ldflags "-X main.version=...".
var version = "0.1.0-dev"

func main() {
	if err := run(); err != nil {
		slog.Error("fatal error", "error", err)
		os.Exit(1)
	}
}

func run() error {
	exportOpenAPI := flag.String("export-openapi", "", "write OpenAPI 3.1 JSON spec to path and exit")
	flag.Parse()

	if *exportOpenAPI != "" {
		srv := api.NewServer(api.Dependencies{
			System:     system.NewService(nil, version),
			Auth:       auth.NewService(nil),
			Inventory:  inventory.NewService(nil),
			Automation: automation.NewService(nil, secrets.NewVault(""), automation.DefaultRegistry(nil)),
			Discovery:  discovery.NewService(nil, discovery.DefaultRegistry(nil)),
			Jobs:       jobs.NewRunner(nil, jobs.Options{}),
			Webhooks:   webhooks.NewService(nil, secrets.NewVault(""), webhooks.Options{}),
			Wiki:       wiki.NewService(nil),
			Checks:     checks.NewService(nil, nil, checks.Options{}),
		})
		specBytes, err := srv.OpenAPIJSON()
		if err != nil {
			return fmt.Errorf("marshal openapi spec: %w", err)
		}
		if err := os.WriteFile(*exportOpenAPI, append(specBytes, '\n'), 0o600); err != nil {
			return fmt.Errorf("write openapi spec: %w", err)
		}
		return nil
	}

	addr := envOrDefault("HOMA_ADDR", ":8080")
	dbPath := envOrDefault("HOMA_DB_PATH", "./data/homa.db")

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	conn, err := db.Open(ctx, dbPath)
	if err != nil {
		return fmt.Errorf("initialize database: %w", err)
	}
	defer func() {
		if closeErr := conn.Close(); closeErr != nil {
			slog.Warn("failed to close database cleanly", "error", closeErr)
		}
	}()

	distFS, err := web.DistFS()
	if err != nil {
		return fmt.Errorf("load embedded frontend assets: %w", err)
	}

	repo := db.NewSQLiteSystemRepository(conn)
	systemSvc := system.NewService(repo, version)
	vault := secrets.NewVaultFromEnv()
	if !vault.Configured() {
		slog.Warn("secrets vault is not configured; encrypted credentials cannot be stored until HOMA_MASTER_KEY is set", "error", vault.Err())
	}
	authRepo := db.NewSQLiteAuthRepository(conn)
	authSvc := auth.NewService(authRepo, auth.WithVault(vault))
	invRepo := db.NewSQLiteInventoryRepository(conn)
	invSvc := inventory.NewService(invRepo)
	autoRepo := db.NewSQLiteAutomationRepository(conn)
	autoSvc := automation.NewService(autoRepo, vault, automation.DefaultRegistry(nil))
	jobRepo := db.NewSQLiteJobRepository(conn)
	jobRunner := jobs.NewRunner(jobRepo, jobs.Options{})
	autoSvc.ConfigureEngine(invSvc, jobRunner)
	discRepo := db.NewSQLiteDiscoveryRepository(conn)
	discSvc := discovery.NewService(discRepo, discovery.DefaultRegistry(nil))
	discSvc.ConfigureEngine(invSvc, jobRunner)
	if err := discSvc.RecoverInterrupted(ctx); err != nil {
		return fmt.Errorf("recover interrupted scan runs: %w", err)
	}
	invSvc.SetDNSChangeHook(autoSvc.HandleDNSInventoryChange)
	invSvc.SetProxyRouteChangeHook(autoSvc.HandleProxyInventoryChange)
	webhookRepo := db.NewSQLiteWebhookRepository(conn)
	webhookSvc := webhooks.NewService(webhookRepo, vault, webhooks.Options{})
	checkRepo := db.NewSQLiteCheckRepository(conn)
	checkResultRepo := db.NewSQLCheckResultRepository(conn)
	checkSvc := checks.NewService(checkRepo, checkResultRepo, checks.Options{
		Vault:      vault,
		Inventory:  invRepo,
		Automation: autoRepo,
	})
	invSvc.SetEntityDeleteHook(checkSvc.HandleEntityDeleted)
	autoSvc.SetEntityDeleteHook(checkSvc.HandleEntityDeleted)
	wikiRepo := db.NewSQLiteWikiRepository(conn)
	wikiSvc := wiki.NewService(wikiRepo, wiki.WithMentionables(wiki.AllEntityMentionables(invRepo, autoRepo, checkRepo)...))
	webhookSvc.Start(ctx)
	defer webhookSvc.Stop()
	autoSvc.SetEventHook(webhookSvc.Emit)
	discSvc.SetEventHook(webhookSvc.Emit)
	checkSvc.SetEventHook(webhookSvc.Emit)
	if err := jobRunner.Start(ctx); err != nil {
		return fmt.Errorf("start background job runner: %w", err)
	}
	defer jobRunner.Stop()
	if err := checkSvc.Start(ctx); err != nil {
		return fmt.Errorf("start check runner: %w", err)
	}
	defer checkSvc.Stop()

	srv := api.NewServer(api.Dependencies{
		System:     systemSvc,
		Auth:       authSvc,
		Inventory:  invSvc,
		Automation: autoSvc,
		Discovery:  discSvc,
		Jobs:       jobRunner,
		Webhooks:   webhookSvc,
		Wiki:       wikiSvc,
		Checks:     checkSvc,
		StaticFS:   distFS,
	})

	httpServer := &http.Server{
		Addr:              addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}

	errCh := make(chan error, 1)
	go func() {
		slog.Info("homa listening", "addr", addr, "db", dbPath, "version", version)
		if listenErr := httpServer.ListenAndServe(); listenErr != nil && !errors.Is(listenErr, http.ErrServerClosed) {
			errCh <- listenErr
		}
		close(errCh)
	}()

	select {
	case listenErr := <-errCh:
		return listenErr
	case <-ctx.Done():
		slog.Info("shutting down homa")
		jobRunner.Broker().Close()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return httpServer.Shutdown(shutdownCtx)
	}
}

func envOrDefault(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
