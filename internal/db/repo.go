package db

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"

	"github.com/pressly/goose/v3"

	"homa/internal/db/sqlc"
)

// DatabaseHealth summarizes persistence readiness and active migration state.
type DatabaseHealth struct {
	Driver        string
	JournalMode   string
	SchemaVersion int64
}

// SystemRepository abstracts system-level database health queries so alternative
// database engines (e.g., PostgreSQL) can be plugged in behind the same seam.
type SystemRepository interface {
	Check(ctx context.Context) (DatabaseHealth, error)
}

// SQLiteSystemRepository implements SystemRepository against SQLite via sqlc.
type SQLiteSystemRepository struct {
	conn    *sql.DB
	queries *sqlc.Queries
}

// NewSQLiteSystemRepository constructs a SQLite-backed SystemRepository.
func NewSQLiteSystemRepository(conn *sql.DB) *SQLiteSystemRepository {
	return &SQLiteSystemRepository{
		conn:    conn,
		queries: sqlc.New(conn),
	}
}

// Check verifies database connectivity, schema initialization, and migration version.
func (r *SQLiteSystemRepository) Check(ctx context.Context) (DatabaseHealth, error) {
	if _, err := r.queries.Ping(ctx); err != nil {
		return DatabaseHealth{}, fmt.Errorf("ping database: %w", err)
	}

	if _, err := r.queries.GetSystemMeta(ctx, "schema_initialized"); err != nil {
		return DatabaseHealth{}, fmt.Errorf("verify initialized schema: %w", err)
	}

	var journalMode string
	if err := r.conn.QueryRowContext(ctx, "PRAGMA journal_mode;").Scan(&journalMode); err != nil {
		return DatabaseHealth{}, fmt.Errorf("query journal_mode: %w", err)
	}

	subFS, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		return DatabaseHealth{}, fmt.Errorf("load migrations fs: %w", err)
	}
	provider, err := goose.NewProvider(goose.DialectSQLite3, r.conn, subFS)
	if err != nil {
		return DatabaseHealth{}, fmt.Errorf("init migration provider: %w", err)
	}
	version, err := provider.GetDBVersion(ctx)
	if err != nil {
		return DatabaseHealth{}, fmt.Errorf("query schema version: %w", err)
	}

	return DatabaseHealth{
		Driver:        "sqlite",
		JournalMode:   journalMode,
		SchemaVersion: version,
	}, nil
}
