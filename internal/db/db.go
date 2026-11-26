package db

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/pressly/goose/v3"
	_ "modernc.org/sqlite" // Register pure-Go SQLite driver.
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Open opens a SQLite database at dsn (file path or ":memory:"), applies
// Homa's required PRAGMAs on every connection via DSN parameters, and runs
// embedded goose migrations.
func Open(ctx context.Context, dsn string) (*sql.DB, error) {
	inMemory := isMemoryDSN(dsn)
	if !inMemory {
		dir := filepath.Dir(dsn)
		if dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o750); err != nil {
				return nil, fmt.Errorf("create database directory: %w", err)
			}
		}
	}

	conn, err := sql.Open("sqlite", buildSQLiteDSN(dsn, inMemory))
	if err != nil {
		return nil, fmt.Errorf("open sqlite database: %w", err)
	}

	// Single connection guarantees consistent PRAGMA state and serializes SQLite writes.
	conn.SetMaxOpenConns(1)

	if err := conn.PingContext(ctx); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("connect sqlite database: %w", err)
	}

	if err := migrate(ctx, conn); err != nil {
		_ = conn.Close()
		return nil, err
	}

	return conn, nil
}

func buildSQLiteDSN(raw string, inMemory bool) string {
	pragmas := []string{
		"foreign_keys(1)",
		"busy_timeout(5000)",
	}
	if !inMemory {
		pragmas = append(pragmas,
			"journal_mode(WAL)",
			"synchronous(NORMAL)",
		)
	}

	params := url.Values{}
	for _, p := range pragmas {
		params.Add("_pragma", p)
	}

	base := raw
	if !inMemory && !strings.HasPrefix(base, "file:") {
		base = "file:" + base
	}
	sep := "?"
	if strings.Contains(base, "?") {
		sep = "&"
	}
	return base + sep + params.Encode()
}

func newMigrationProvider(conn *sql.DB) (*goose.Provider, error) {
	subFS, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		return nil, fmt.Errorf("load embedded migrations: %w", err)
	}

	provider, err := goose.NewProvider(goose.DialectSQLite3, conn, subFS)
	if err != nil {
		return nil, fmt.Errorf("initialize migration provider: %w", err)
	}
	return provider, nil
}

func migrate(ctx context.Context, conn *sql.DB) error {
	provider, err := newMigrationProvider(conn)
	if err != nil {
		return err
	}
	if _, err := provider.Up(ctx); err != nil {
		return fmt.Errorf("apply database migrations: %w", err)
	}
	return nil
}

func isMemoryDSN(dsn string) bool {
	return dsn == ":memory:" || strings.Contains(dsn, "mode=memory")
}
