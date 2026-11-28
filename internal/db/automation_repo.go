package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"homa/internal/db/sqlc"
)

// AutomationTargetRecord represents a persisted automation target row.
type AutomationTargetRecord struct {
	ID              string
	Name            string
	ProviderType    string
	ConfigJSON      string
	Enabled         bool
	AutoSync        bool
	LastTestStatus  string
	LastTestMessage string
	LastTestedAt    *time.Time
	LastSyncStatus  string
	LastSyncedAt    *time.Time
	Notes           string
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// TargetSecretRecord represents an encrypted provider credential stored in SQLite.
type TargetSecretRecord struct {
	TargetID   string
	SecretKey  string
	Ciphertext string
	UpdatedAt  time.Time
}

// TargetSecretMetadata carries non-sensitive metadata for a stored target secret.
type TargetSecretMetadata struct {
	TargetID  string
	SecretKey string
	UpdatedAt time.Time
}

// AutomationRepository abstracts persistence for automation targets and encrypted target secrets.
type AutomationRepository interface {
	CreateTarget(ctx context.Context, target AutomationTargetRecord, secrets []TargetSecretRecord) (AutomationTargetRecord, error)
	GetTargetByID(ctx context.Context, id string) (AutomationTargetRecord, error)
	ListAllTargets(ctx context.Context) ([]AutomationTargetRecord, error)
	UpdateTarget(ctx context.Context, target AutomationTargetRecord, upsertSecrets []TargetSecretRecord, deleteSecretKeys []string) (AutomationTargetRecord, error)
	UpdateTargetTestStatus(ctx context.Context, id, status, message string, testedAt time.Time) (AutomationTargetRecord, error)
	DeleteTarget(ctx context.Context, id string) (bool, error)
	ListTargetSecrets(ctx context.Context, targetID string) ([]TargetSecretRecord, error)
	ListAllTargetSecretMetadata(ctx context.Context) (map[string][]TargetSecretMetadata, error)
}

// SQLiteAutomationRepository implements AutomationRepository against SQLite via sqlc.
type SQLiteAutomationRepository struct {
	conn    *sql.DB
	queries *sqlc.Queries
}

// NewSQLiteAutomationRepository constructs a SQLite-backed AutomationRepository.
func NewSQLiteAutomationRepository(conn *sql.DB) *SQLiteAutomationRepository {
	return &SQLiteAutomationRepository{
		conn:    conn,
		queries: sqlc.New(conn),
	}
}

// CreateTarget atomically inserts an automation target and its encrypted secret rows.
func (r *SQLiteAutomationRepository) CreateTarget(
	ctx context.Context,
	target AutomationTargetRecord,
	secrets []TargetSecretRecord,
) (AutomationTargetRecord, error) {
	tx, err := r.conn.BeginTx(ctx, nil)
	if err != nil {
		return AutomationTargetRecord{}, fmt.Errorf("begin create automation target tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	qtx := r.queries.WithTx(tx)
	row, err := qtx.CreateAutomationTarget(ctx, sqlc.CreateAutomationTargetParams{
		ID:              target.ID,
		Name:            target.Name,
		ProviderType:    target.ProviderType,
		ConfigJson:      target.ConfigJSON,
		Enabled:         boolToInt64(target.Enabled),
		AutoSync:        boolToInt64(target.AutoSync),
		LastTestStatus:  target.LastTestStatus,
		LastTestMessage: target.LastTestMessage,
		LastTestedAt:    nullableTimePtr(target.LastTestedAt),
		LastSyncStatus:  target.LastSyncStatus,
		LastSyncedAt:    nullableTimePtr(target.LastSyncedAt),
		Notes:           target.Notes,
		CreatedAt:       target.CreatedAt.UTC().Format(time.RFC3339Nano),
		UpdatedAt:       target.UpdatedAt.UTC().Format(time.RFC3339Nano),
	})
	if err != nil {
		if isUniqueConstraintErr(err) {
			return AutomationTargetRecord{}, ErrConflict
		}
		return AutomationTargetRecord{}, fmt.Errorf("create automation target: %w", err)
	}

	for _, sec := range secrets {
		if err := qtx.UpsertTargetSecret(ctx, sqlc.UpsertTargetSecretParams{
			TargetID:   row.ID,
			SecretKey:  sec.SecretKey,
			Ciphertext: sec.Ciphertext,
			UpdatedAt:  sec.UpdatedAt.UTC().Format(time.RFC3339Nano),
		}); err != nil {
			return AutomationTargetRecord{}, fmt.Errorf("upsert target secret %q: %w", sec.SecretKey, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return AutomationTargetRecord{}, fmt.Errorf("commit create automation target tx: %w", err)
	}
	return mapAutomationTargetRow(row)
}

// GetTargetByID loads a single automation target by ID.
func (r *SQLiteAutomationRepository) GetTargetByID(ctx context.Context, id string) (AutomationTargetRecord, error) {
	row, err := r.queries.GetAutomationTargetByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return AutomationTargetRecord{}, sql.ErrNoRows
		}
		return AutomationTargetRecord{}, fmt.Errorf("get automation target by id: %w", err)
	}
	return mapAutomationTargetRow(row)
}

// ListAllTargets returns all automation targets ordered alphabetically by name.
func (r *SQLiteAutomationRepository) ListAllTargets(ctx context.Context) ([]AutomationTargetRecord, error) {
	rows, err := r.queries.ListAllAutomationTargets(ctx)
	if err != nil {
		return nil, fmt.Errorf("list all automation targets: %w", err)
	}
	result := make([]AutomationTargetRecord, 0, len(rows))
	for _, row := range rows {
		rec, mapErr := mapAutomationTargetRow(row)
		if mapErr != nil {
			return nil, mapErr
		}
		result = append(result, rec)
	}
	return result, nil
}

// UpdateTarget atomically updates target fields, rotates provided secrets, and removes cleared secrets.
func (r *SQLiteAutomationRepository) UpdateTarget(
	ctx context.Context,
	target AutomationTargetRecord,
	upsertSecrets []TargetSecretRecord,
	deleteSecretKeys []string,
) (AutomationTargetRecord, error) {
	tx, err := r.conn.BeginTx(ctx, nil)
	if err != nil {
		return AutomationTargetRecord{}, fmt.Errorf("begin update automation target tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	qtx := r.queries.WithTx(tx)
	row, err := qtx.UpdateAutomationTarget(ctx, sqlc.UpdateAutomationTargetParams{
		Name:       target.Name,
		ConfigJson: target.ConfigJSON,
		Enabled:    boolToInt64(target.Enabled),
		AutoSync:   boolToInt64(target.AutoSync),
		Notes:      target.Notes,
		UpdatedAt:  target.UpdatedAt.UTC().Format(time.RFC3339Nano),
		ID:         target.ID,
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return AutomationTargetRecord{}, sql.ErrNoRows
		}
		if isUniqueConstraintErr(err) {
			return AutomationTargetRecord{}, ErrConflict
		}
		return AutomationTargetRecord{}, fmt.Errorf("update automation target: %w", err)
	}

	for _, sec := range upsertSecrets {
		if err := qtx.UpsertTargetSecret(ctx, sqlc.UpsertTargetSecretParams{
			TargetID:   row.ID,
			SecretKey:  sec.SecretKey,
			Ciphertext: sec.Ciphertext,
			UpdatedAt:  sec.UpdatedAt.UTC().Format(time.RFC3339Nano),
		}); err != nil {
			return AutomationTargetRecord{}, fmt.Errorf("upsert target secret %q: %w", sec.SecretKey, err)
		}
	}

	for _, key := range deleteSecretKeys {
		if err := qtx.DeleteTargetSecret(ctx, sqlc.DeleteTargetSecretParams{
			TargetID:  row.ID,
			SecretKey: key,
		}); err != nil {
			return AutomationTargetRecord{}, fmt.Errorf("delete target secret %q: %w", key, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return AutomationTargetRecord{}, fmt.Errorf("commit update automation target tx: %w", err)
	}
	return mapAutomationTargetRow(row)
}

// UpdateTargetTestStatus persists the outcome of a non-mutating connectivity check.
func (r *SQLiteAutomationRepository) UpdateTargetTestStatus(
	ctx context.Context,
	id, status, message string,
	testedAt time.Time,
) (AutomationTargetRecord, error) {
	ts := testedAt.UTC().Format(time.RFC3339Nano)
	row, err := r.queries.UpdateAutomationTargetTestStatus(ctx, sqlc.UpdateAutomationTargetTestStatusParams{
		LastTestStatus:  status,
		LastTestMessage: message,
		LastTestedAt:    sql.NullString{String: ts, Valid: true},
		UpdatedAt:       ts,
		ID:              id,
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return AutomationTargetRecord{}, sql.ErrNoRows
		}
		return AutomationTargetRecord{}, fmt.Errorf("update automation target test status: %w", err)
	}
	return mapAutomationTargetRow(row)
}

// DeleteTarget removes an automation target and cascades its stored secrets.
func (r *SQLiteAutomationRepository) DeleteTarget(ctx context.Context, id string) (bool, error) {
	affected, err := r.queries.DeleteAutomationTarget(ctx, id)
	if err != nil {
		return false, fmt.Errorf("delete automation target: %w", err)
	}
	return affected > 0, nil
}

// ListTargetSecrets returns encrypted secret rows for a target so they can be decrypted in memory.
func (r *SQLiteAutomationRepository) ListTargetSecrets(ctx context.Context, targetID string) ([]TargetSecretRecord, error) {
	rows, err := r.queries.ListTargetSecretsByTargetID(ctx, targetID)
	if err != nil {
		return nil, fmt.Errorf("list target secrets: %w", err)
	}
	result := make([]TargetSecretRecord, 0, len(rows))
	for _, row := range rows {
		updatedAt, parseErr := time.Parse(time.RFC3339Nano, row.UpdatedAt)
		if parseErr != nil {
			return nil, fmt.Errorf("parse target secret updated_at: %w", parseErr)
		}
		result = append(result, TargetSecretRecord{
			TargetID:   row.TargetID,
			SecretKey:  row.SecretKey,
			Ciphertext: row.Ciphertext,
			UpdatedAt:  updatedAt,
		})
	}
	return result, nil
}

// ListAllTargetSecretMetadata returns non-sensitive secret presence metadata grouped by target ID.
func (r *SQLiteAutomationRepository) ListAllTargetSecretMetadata(ctx context.Context) (map[string][]TargetSecretMetadata, error) {
	rows, err := r.queries.ListAllTargetSecretMetadata(ctx)
	if err != nil {
		return nil, fmt.Errorf("list all target secret metadata: %w", err)
	}
	grouped := make(map[string][]TargetSecretMetadata)
	for _, row := range rows {
		updatedAt, parseErr := time.Parse(time.RFC3339Nano, row.UpdatedAt)
		if parseErr != nil {
			return nil, fmt.Errorf("parse target secret metadata updated_at: %w", parseErr)
		}
		grouped[row.TargetID] = append(grouped[row.TargetID], TargetSecretMetadata{
			TargetID:  row.TargetID,
			SecretKey: row.SecretKey,
			UpdatedAt: updatedAt,
		})
	}
	return grouped, nil
}

func mapAutomationTargetRow(row sqlc.AutomationTarget) (AutomationTargetRecord, error) {
	createdAt, err := time.Parse(time.RFC3339Nano, row.CreatedAt)
	if err != nil {
		return AutomationTargetRecord{}, fmt.Errorf("parse automation target created_at: %w", err)
	}
	updatedAt, err := time.Parse(time.RFC3339Nano, row.UpdatedAt)
	if err != nil {
		return AutomationTargetRecord{}, fmt.Errorf("parse automation target updated_at: %w", err)
	}

	var lastTestedAt *time.Time
	if row.LastTestedAt.Valid && row.LastTestedAt.String != "" {
		t, parseErr := time.Parse(time.RFC3339Nano, row.LastTestedAt.String)
		if parseErr != nil {
			return AutomationTargetRecord{}, fmt.Errorf("parse automation target last_tested_at: %w", parseErr)
		}
		lastTestedAt = &t
	}

	var lastSyncedAt *time.Time
	if row.LastSyncedAt.Valid && row.LastSyncedAt.String != "" {
		t, parseErr := time.Parse(time.RFC3339Nano, row.LastSyncedAt.String)
		if parseErr != nil {
			return AutomationTargetRecord{}, fmt.Errorf("parse automation target last_synced_at: %w", parseErr)
		}
		lastSyncedAt = &t
	}

	return AutomationTargetRecord{
		ID:              row.ID,
		Name:            row.Name,
		ProviderType:    row.ProviderType,
		ConfigJSON:      row.ConfigJson,
		Enabled:         row.Enabled != 0,
		AutoSync:        row.AutoSync != 0,
		LastTestStatus:  row.LastTestStatus,
		LastTestMessage: row.LastTestMessage,
		LastTestedAt:    lastTestedAt,
		LastSyncStatus:  row.LastSyncStatus,
		LastSyncedAt:    lastSyncedAt,
		Notes:           row.Notes,
		CreatedAt:       createdAt,
		UpdatedAt:       updatedAt,
	}, nil
}

func nullableTimePtr(t *time.Time) sql.NullString {
	if t == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: t.UTC().Format(time.RFC3339Nano), Valid: true}
}
