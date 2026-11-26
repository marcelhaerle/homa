package db_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"homa/internal/db"
)

func TestOpenFileSQLiteConfiguresPragmasAndRunsMigrations(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "homa.db")

	conn, err := db.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("db.Open(%q) failed: %v", dbPath, err)
	}
	defer func() {
		if closeErr := conn.Close(); closeErr != nil {
			t.Errorf("close db: %v", closeErr)
		}
	}()

	var journalMode string
	if err := conn.QueryRowContext(ctx, "PRAGMA journal_mode;").Scan(&journalMode); err != nil {
		t.Fatalf("query journal_mode: %v", err)
	}
	if !strings.EqualFold(journalMode, "wal") {
		t.Fatalf("expected journal_mode=wal, got %q", journalMode)
	}

	var foreignKeys int
	if err := conn.QueryRowContext(ctx, "PRAGMA foreign_keys;").Scan(&foreignKeys); err != nil {
		t.Fatalf("query foreign_keys: %v", err)
	}
	if foreignKeys != 1 {
		t.Fatalf("expected foreign_keys=1, got %d", foreignKeys)
	}

	var busyTimeout int
	if err := conn.QueryRowContext(ctx, "PRAGMA busy_timeout;").Scan(&busyTimeout); err != nil {
		t.Fatalf("query busy_timeout: %v", err)
	}
	if busyTimeout < 5000 {
		t.Fatalf("expected busy_timeout>=5000, got %d", busyTimeout)
	}

	repo := db.NewSQLiteSystemRepository(conn)
	status, err := repo.Check(ctx)
	if err != nil {
		t.Fatalf("repo.Check failed: %v", err)
	}
	if status.Driver != "sqlite" {
		t.Fatalf("expected driver=sqlite, got %q", status.Driver)
	}
	if status.SchemaVersion < 1 {
		t.Fatalf("expected schema_version>=1, got %d", status.SchemaVersion)
	}
}
