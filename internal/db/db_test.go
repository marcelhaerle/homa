package db_test

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pressly/goose/v3"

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

func TestMigrationSetsVerifyTLSDefaultTrueForExistingChecks(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "migrate-verify-tls.db")

	rawConn, err := sql.Open("sqlite", "file:"+dbPath+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatalf("open raw sqlite: %v", err)
	}
	provider, err := goose.NewProvider(goose.DialectSQLite3, rawConn, os.DirFS("migrations"))
	if err != nil {
		_ = rawConn.Close()
		t.Fatalf("new goose provider: %v", err)
	}
	if _, err := provider.UpTo(ctx, 24); err != nil {
		_ = rawConn.Close()
		t.Fatalf("migrate up to 24: %v", err)
	}

	_, err = rawConn.ExecContext(ctx, `
		INSERT INTO checks (
			id, name, type, target, http_method, interval_seconds, timeout_seconds,
			conditions_json, failure_threshold, success_threshold, enabled, notes,
			health, consecutive_failures, consecutive_successes, created_at, updated_at
		) VALUES (
			'existing-http-check', 'Existing HTTPS', 'http', 'https://example.local', 'GET',
			60, 10, '[{"field":"status","operator":"eq","value":"2xx"}]', 3, 2, 1, '',
			'unknown', 0, 0, '2026-12-05T10:00:00Z', '2026-12-05T10:00:00Z'
		)
	`)
	if err != nil {
		_ = rawConn.Close()
		t.Fatalf("insert pre-migration check: %v", err)
	}
	if err := rawConn.Close(); err != nil {
		t.Fatalf("close raw conn: %v", err)
	}

	conn, err := db.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("db.Open after migration: %v", err)
	}
	defer func() {
		_ = conn.Close()
	}()

	repo := db.NewSQLiteCheckRepository(conn)
	rec, err := repo.GetCheckByID(ctx, "existing-http-check")
	if err != nil {
		t.Fatalf("GetCheckByID: %v", err)
	}
	if !rec.VerifyTLS {
		t.Fatalf("expected migrated existing check to have VerifyTLS=true, got false")
	}
}

func TestMigrationSetsCountDHCPPoolDefaultFalseForExistingSubnets(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "migrate-count-dhcp-pool.db")

	rawConn, err := sql.Open("sqlite", "file:"+dbPath+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatalf("open raw sqlite: %v", err)
	}
	provider, err := goose.NewProvider(goose.DialectSQLite3, rawConn, os.DirFS("migrations"))
	if err != nil {
		_ = rawConn.Close()
		t.Fatalf("new goose provider: %v", err)
	}
	if _, err := provider.UpTo(ctx, 26); err != nil {
		_ = rawConn.Close()
		t.Fatalf("migrate up to 26: %v", err)
	}

	_, err = rawConn.ExecContext(ctx, `
		INSERT INTO subnets (
			id, name, vlan_id, cidr, ip_version, gateway, dhcp_start, dhcp_end,
			description, notes, created_at, updated_at
		) VALUES (
			'existing-subnet', 'Legacy LAN', 10, '10.0.10.0/24', 4, '10.0.10.1',
			'10.0.10.100', '10.0.10.199', 'Pre-migration subnet', '',
			'2026-12-05T10:00:00Z', '2026-12-05T10:00:00Z'
		)
	`)
	if err != nil {
		_ = rawConn.Close()
		t.Fatalf("insert pre-migration subnet: %v", err)
	}
	if err := rawConn.Close(); err != nil {
		t.Fatalf("close raw conn: %v", err)
	}

	conn, err := db.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("db.Open after migration: %v", err)
	}
	defer func() {
		_ = conn.Close()
	}()

	repo := db.NewSQLiteInventoryRepository(conn)
	rec, err := repo.GetSubnetByID(ctx, "existing-subnet")
	if err != nil {
		t.Fatalf("GetSubnetByID: %v", err)
	}
	if rec.CountDHCPPool {
		t.Fatalf("expected migrated existing subnet to have CountDHCPPool=false, got true")
	}
}

func TestMigrationSetsICMPPingDefaultTrueForExistingScanProfiles(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "migrate-icmp-ping.db")

	rawConn, err := sql.Open("sqlite", "file:"+dbPath+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatalf("open raw sqlite: %v", err)
	}
	provider, err := goose.NewProvider(goose.DialectSQLite3, rawConn, os.DirFS("migrations"))
	if err != nil {
		_ = rawConn.Close()
		t.Fatalf("new goose provider: %v", err)
	}
	if _, err := provider.UpTo(ctx, 27); err != nil {
		_ = rawConn.Close()
		t.Fatalf("migrate up to 27: %v", err)
	}

	_, err = rawConn.ExecContext(ctx, `
		INSERT INTO scan_profiles (
			id, name, description, provider_type, subnet_ids_json, cidrs_json,
			ports_json, concurrency, timeout_ms, cron_expr, enabled,
			last_run_status, created_at, updated_at
		) VALUES (
			'existing-profile', 'Legacy LAN Sweep', 'Pre-migration profile', 'pure_go_active',
			'[]', '["10.0.10.0/24"]', '[22,80,443]', 64, 1500, '', 1,
			'never', '2026-12-05T10:00:00Z', '2026-12-05T10:00:00Z'
		)
	`)
	if err != nil {
		_ = rawConn.Close()
		t.Fatalf("insert pre-migration scan profile: %v", err)
	}
	if err := rawConn.Close(); err != nil {
		t.Fatalf("close raw conn: %v", err)
	}

	conn, err := db.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("db.Open after migration: %v", err)
	}
	defer func() {
		_ = conn.Close()
	}()

	repo := db.NewSQLiteDiscoveryRepository(conn)
	rec, err := repo.GetScanProfileByID(ctx, "existing-profile")
	if err != nil {
		t.Fatalf("GetScanProfileByID: %v", err)
	}
	if !rec.ICMPPing {
		t.Fatalf("expected migrated existing scan profile to have ICMPPing=true, got false")
	}
}
