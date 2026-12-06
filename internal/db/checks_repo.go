package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"homa/internal/db/sqlc"
)

// CheckRecord represents a persisted monitoring Check Entity and its current Health state.
type CheckRecord struct {
	ID                      string
	Name                    string
	Type                    string
	Target                  string
	HTTPMethod              string
	VerifyTLS               bool
	DNSRecordType           string
	DNSResolver             string
	IntervalSeconds         int
	TimeoutSeconds          int
	ConditionsJSON          string
	FailureThreshold        int
	SuccessThreshold        int
	ReminderIntervalSeconds int
	Enabled                 bool
	SnoozeUntil             *time.Time
	PausedSince             *time.Time
	EntityType              string
	EntityID                string
	Orphaned                bool
	Notes                   string
	Health                  string
	ConsecutiveFailures     int
	ConsecutiveSuccesses    int
	LastRunAt               *time.Time
	LastStateChangeAt       *time.Time
	LastAlertedAt           *time.Time
	LastResponseTimeMS      *int64
	LastPassed              *bool
	LastError               string
	CreatedAt               time.Time
	UpdatedAt               time.Time
}

// CheckStateUpdate holds the persisted Health state and counters updated after a Check run.
type CheckStateUpdate struct {
	CheckID              string
	Health               string
	ConsecutiveFailures  int
	ConsecutiveSuccesses int
	LastRunAt            time.Time
	LastStateChangeAt    *time.Time
	LastAlertedAt        *time.Time
	LastResponseTimeMS   int64
	LastPassed           bool
	LastError            string
}

// CheckResultRecord represents the recorded outcome of one Check run.
type CheckResultRecord struct {
	ID                   string
	CheckID              string
	CheckedAt            time.Time
	Passed               bool
	ResponseTimeMS       int64
	StatusCode           *int
	ErrorMessage         string
	ConditionResultsJSON string
}

// CheckStateTransitionRecord represents a persisted Health state change for a Check.
type CheckStateTransitionRecord struct {
	ID         string
	CheckID    string
	FromHealth string
	ToHealth   string
	OccurredAt time.Time
	Reason     string
}

// CheckGapRecord represents a no-data period (such as Homa downtime) for a Check.
type CheckGapRecord struct {
	ID        string
	CheckID   string
	StartedAt time.Time
	EndedAt   time.Time
	Reason    string
}

// CheckSecretRecord represents one AES-256-GCM encrypted HTTP credential stored for a Check.
type CheckSecretRecord struct {
	CheckID    string
	SecretKey  string
	Ciphertext string
	UpdatedAt  time.Time
}

// CheckResultRollupRecord represents one hourly aggregate of Check Results (ADR 0004).
type CheckResultRollupRecord struct {
	CheckID           string
	BucketStart       time.Time
	TotalCount        int64
	PassedCount       int64
	FailedCount       int64
	PassRate          float64
	MinResponseTimeMS int64
	AvgResponseTimeMS float64
	MaxResponseTimeMS int64
}

// IgnoredCheckSuggestionRecord represents a persisted Ignored Suggestion record.
type IgnoredCheckSuggestionRecord struct {
	EntityType    string
	EntityID      string
	CheckType     string
	Target        string
	DNSRecordType string
	CreatedAt     time.Time
}

// CheckRepository abstracts persistence for Check Entities, Health state, state transitions, gaps, and secrets.
type CheckRepository interface {
	CreateCheck(ctx context.Context, rec CheckRecord) (CheckRecord, error)
	GetCheckByID(ctx context.Context, id string) (CheckRecord, error)
	ListAllChecks(ctx context.Context) ([]CheckRecord, error)
	ListChecksByEntity(ctx context.Context, entityType, entityID string) ([]CheckRecord, error)
	UpdateCheck(ctx context.Context, rec CheckRecord) (CheckRecord, error)
	UpdateCheckPauseState(ctx context.Context, id string, enabled bool, snoozeUntil, pausedSince *time.Time, updatedAt time.Time) (CheckRecord, error)
	OrphanChecksByEntity(ctx context.Context, entityType, entityID string, updatedAt time.Time) (int64, error)
	DeleteCheck(ctx context.Context, id string) (bool, error)
	RecordCheckState(ctx context.Context, state CheckStateUpdate, transition *CheckStateTransitionRecord) error
	ListCheckStateTransitions(ctx context.Context, checkID string, limit int) ([]CheckStateTransitionRecord, error)
	InsertCheckGap(ctx context.Context, gap CheckGapRecord) error
	ListCheckGaps(ctx context.Context, checkID string, limit int) ([]CheckGapRecord, error)
	ListCheckGapsSince(ctx context.Context, checkID string, since time.Time) ([]CheckGapRecord, error)
	ListCheckSecrets(ctx context.Context, checkID string) ([]CheckSecretRecord, error)
	ListAllCheckSecrets(ctx context.Context) ([]CheckSecretRecord, error)
	ReplaceCheckSecrets(ctx context.Context, checkID string, secrets []CheckSecretRecord) error
	GetMetaValue(ctx context.Context, key string) (string, *time.Time, error)
	UpsertMetaValue(ctx context.Context, key, value string, updatedAt time.Time) error
	InsertIgnoredCheckSuggestion(ctx context.Context, rec IgnoredCheckSuggestionRecord) error
	DeleteIgnoredCheckSuggestion(ctx context.Context, entityType, entityID, checkType, target, dnsRecordType string) error
	DeleteIgnoredCheckSuggestionsByEntity(ctx context.Context, entityType, entityID string) error
	ListIgnoredCheckSuggestions(ctx context.Context) ([]IgnoredCheckSuggestionRecord, error)
	ListIgnoredCheckSuggestionsByEntity(ctx context.Context, entityType, entityID string) ([]IgnoredCheckSuggestionRecord, error)
}

// CheckResultRepository abstracts high-volume Check Result storage behind a small,
// portable plain-SQL interface (ADR 0004).
type CheckResultRepository interface {
	InsertCheckResult(ctx context.Context, rec CheckResultRecord) error
	ListCheckResults(ctx context.Context, checkID string, limit, offset int) ([]CheckResultRecord, int, error)
	ListCheckResultsBefore(ctx context.Context, before time.Time) ([]CheckResultRecord, error)
	ListCheckResultsSince(ctx context.Context, checkID string, since time.Time) ([]CheckResultRecord, error)
	DeleteCheckResultsBefore(ctx context.Context, before time.Time) (int64, error)
	GetCheckResultRollup(ctx context.Context, checkID string, bucketStart time.Time) (CheckResultRollupRecord, error)
	UpsertCheckResultRollup(ctx context.Context, rec CheckResultRollupRecord) error
	ListCheckResultRollupsSince(ctx context.Context, checkID string, since time.Time) ([]CheckResultRollupRecord, error)
	DeleteCheckResultRollupsBefore(ctx context.Context, before time.Time) (int64, error)
}

// SQLiteCheckRepository implements CheckRepository using plain portable SQL via sqlc.
type SQLiteCheckRepository struct {
	conn    *sql.DB
	queries *sqlc.Queries
}

// NewSQLiteCheckRepository constructs a CheckRepository backed by the given SQL database.
func NewSQLiteCheckRepository(conn *sql.DB) *SQLiteCheckRepository {
	return &SQLiteCheckRepository{
		conn:    conn,
		queries: sqlc.New(conn),
	}
}

// SQLCheckResultRepository implements CheckResultRepository using plain portable SQL.
type SQLCheckResultRepository struct {
	queries *sqlc.Queries
}

// NewSQLCheckResultRepository constructs a portable CheckResultRepository backed by the given SQL database.
func NewSQLCheckResultRepository(conn *sql.DB) *SQLCheckResultRepository {
	return &SQLCheckResultRepository{
		queries: sqlc.New(conn),
	}
}

// CreateCheck inserts a new Check Entity row.
func (r *SQLiteCheckRepository) CreateCheck(ctx context.Context, rec CheckRecord) (CheckRecord, error) {
	row, err := r.queries.CreateCheck(ctx, sqlc.CreateCheckParams{
		ID:                      rec.ID,
		Name:                    rec.Name,
		Type:                    rec.Type,
		Target:                  rec.Target,
		HttpMethod:              rec.HTTPMethod,
		VerifyTls:               boolToInt64(rec.VerifyTLS),
		DnsRecordType:           rec.DNSRecordType,
		DnsResolver:             rec.DNSResolver,
		IntervalSeconds:         int64(rec.IntervalSeconds),
		TimeoutSeconds:          int64(rec.TimeoutSeconds),
		ConditionsJson:          rec.ConditionsJSON,
		FailureThreshold:        int64(rec.FailureThreshold),
		SuccessThreshold:        int64(rec.SuccessThreshold),
		ReminderIntervalSeconds: int64(rec.ReminderIntervalSeconds),
		Enabled:                 boolToInt64(rec.Enabled),
		SnoozeUntil:             nullableTimePtr(rec.SnoozeUntil),
		PausedSince:             nullableTimePtr(rec.PausedSince),
		EntityType:              rec.EntityType,
		EntityID:                rec.EntityID,
		Orphaned:                boolToInt64(rec.Orphaned),
		Notes:                   rec.Notes,
		Health:                  rec.Health,
		ConsecutiveFailures:     int64(rec.ConsecutiveFailures),
		ConsecutiveSuccesses:    int64(rec.ConsecutiveSuccesses),
		CreatedAt:               rec.CreatedAt.UTC().Format(time.RFC3339Nano),
		UpdatedAt:               rec.UpdatedAt.UTC().Format(time.RFC3339Nano),
	})
	if err != nil {
		return CheckRecord{}, fmt.Errorf("create check: %w", err)
	}
	return mapCheckRow(row)
}

// GetCheckByID fetches a single Check by ID.
func (r *SQLiteCheckRepository) GetCheckByID(ctx context.Context, id string) (CheckRecord, error) {
	row, err := r.queries.GetCheckByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return CheckRecord{}, ErrNotFound
		}
		return CheckRecord{}, fmt.Errorf("get check by id: %w", err)
	}
	return mapCheckRow(row)
}

// ListAllChecks returns all Checks ordered by name.
func (r *SQLiteCheckRepository) ListAllChecks(ctx context.Context) ([]CheckRecord, error) {
	rows, err := r.queries.ListAllChecks(ctx)
	if err != nil {
		return nil, fmt.Errorf("list all checks: %w", err)
	}
	out := make([]CheckRecord, 0, len(rows))
	for _, row := range rows {
		rec, err := mapCheckRow(row)
		if err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, nil
}

// ListChecksByEntity returns all Checks linked to a specific Entity ordered by name.
func (r *SQLiteCheckRepository) ListChecksByEntity(ctx context.Context, entityType, entityID string) ([]CheckRecord, error) {
	rows, err := r.queries.ListChecksByEntity(ctx, sqlc.ListChecksByEntityParams{
		EntityType: entityType,
		EntityID:   entityID,
	})
	if err != nil {
		return nil, fmt.Errorf("list checks by entity: %w", err)
	}
	out := make([]CheckRecord, 0, len(rows))
	for _, row := range rows {
		rec, err := mapCheckRow(row)
		if err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, nil
}

// UpdateCheck updates a Check's configuration and metadata.
func (r *SQLiteCheckRepository) UpdateCheck(ctx context.Context, rec CheckRecord) (CheckRecord, error) {
	row, err := r.queries.UpdateCheck(ctx, sqlc.UpdateCheckParams{
		Name:                    rec.Name,
		Type:                    rec.Type,
		Target:                  rec.Target,
		HttpMethod:              rec.HTTPMethod,
		VerifyTls:               boolToInt64(rec.VerifyTLS),
		DnsRecordType:           rec.DNSRecordType,
		DnsResolver:             rec.DNSResolver,
		IntervalSeconds:         int64(rec.IntervalSeconds),
		TimeoutSeconds:          int64(rec.TimeoutSeconds),
		ConditionsJson:          rec.ConditionsJSON,
		FailureThreshold:        int64(rec.FailureThreshold),
		SuccessThreshold:        int64(rec.SuccessThreshold),
		ReminderIntervalSeconds: int64(rec.ReminderIntervalSeconds),
		Enabled:                 boolToInt64(rec.Enabled),
		SnoozeUntil:             nullableTimePtr(rec.SnoozeUntil),
		PausedSince:             nullableTimePtr(rec.PausedSince),
		EntityType:              rec.EntityType,
		EntityID:                rec.EntityID,
		Orphaned:                boolToInt64(rec.Orphaned),
		Notes:                   rec.Notes,
		UpdatedAt:               rec.UpdatedAt.UTC().Format(time.RFC3339Nano),
		ID:                      rec.ID,
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return CheckRecord{}, ErrNotFound
		}
		return CheckRecord{}, fmt.Errorf("update check: %w", err)
	}
	return mapCheckRow(row)
}

// UpdateCheckPauseState updates a Check's enabled flag, snooze-until time, and paused-since marker.
func (r *SQLiteCheckRepository) UpdateCheckPauseState(ctx context.Context, id string, enabled bool, snoozeUntil, pausedSince *time.Time, updatedAt time.Time) (CheckRecord, error) {
	row, err := r.queries.UpdateCheckPauseState(ctx, sqlc.UpdateCheckPauseStateParams{
		Enabled:     boolToInt64(enabled),
		SnoozeUntil: nullableTimePtr(snoozeUntil),
		PausedSince: nullableTimePtr(pausedSince),
		UpdatedAt:   updatedAt.UTC().Format(time.RFC3339Nano),
		ID:          id,
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return CheckRecord{}, ErrNotFound
		}
		return CheckRecord{}, fmt.Errorf("update check pause state: %w", err)
	}
	return mapCheckRow(row)
}

// OrphanChecksByEntity unlinks all Checks tied to (entityType, entityID) and marks them orphaned
// without stopping or disabling them.
func (r *SQLiteCheckRepository) OrphanChecksByEntity(ctx context.Context, entityType, entityID string, updatedAt time.Time) (int64, error) {
	affected, err := r.queries.OrphanChecksByEntity(ctx, sqlc.OrphanChecksByEntityParams{
		UpdatedAt:  updatedAt.UTC().Format(time.RFC3339Nano),
		EntityType: entityType,
		EntityID:   entityID,
	})
	if err != nil {
		return 0, fmt.Errorf("orphan checks by entity: %w", err)
	}
	return affected, nil
}

// DeleteCheck removes a Check and its cascaded results, transitions, gaps, and secrets.
func (r *SQLiteCheckRepository) DeleteCheck(ctx context.Context, id string) (bool, error) {
	tx, err := r.conn.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("begin delete check tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	qtx := r.queries.WithTx(tx)
	if err := qtx.DeleteCheckSecretsByCheckID(ctx, id); err != nil {
		return false, fmt.Errorf("delete check secrets: %w", err)
	}
	rowsAffected, err := qtx.DeleteCheck(ctx, id)
	if err != nil {
		return false, fmt.Errorf("delete check: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("commit delete check tx: %w", err)
	}
	return rowsAffected > 0, nil
}

// RecordCheckState atomically updates the Check's persisted Health state/counters and optionally inserts a transition.
func (r *SQLiteCheckRepository) RecordCheckState(ctx context.Context, state CheckStateUpdate, transition *CheckStateTransitionRecord) error {
	tx, err := r.conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin record check state tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	qtx := r.queries.WithTx(tx)
	var lastStateChange sql.NullString
	if state.LastStateChangeAt != nil {
		lastStateChange = sql.NullString{
			String: state.LastStateChangeAt.UTC().Format(time.RFC3339Nano),
			Valid:  true,
		}
	}
	var lastAlerted sql.NullString
	if state.LastAlertedAt != nil {
		lastAlerted = sql.NullString{
			String: state.LastAlertedAt.UTC().Format(time.RFC3339Nano),
			Valid:  true,
		}
	}

	if err := qtx.UpdateCheckState(ctx, sqlc.UpdateCheckStateParams{
		Health:               state.Health,
		ConsecutiveFailures:  int64(state.ConsecutiveFailures),
		ConsecutiveSuccesses: int64(state.ConsecutiveSuccesses),
		LastRunAt: sql.NullString{
			String: state.LastRunAt.UTC().Format(time.RFC3339Nano),
			Valid:  true,
		},
		LastStateChangeAt: lastStateChange,
		LastAlertedAt:     lastAlerted,
		LastResponseTimeMs: sql.NullInt64{
			Int64: state.LastResponseTimeMS,
			Valid: true,
		},
		LastPassed: sql.NullInt64{
			Int64: boolToInt64(state.LastPassed),
			Valid: true,
		},
		LastError: state.LastError,
		ID:        state.CheckID,
	}); err != nil {
		return fmt.Errorf("update check state: %w", err)
	}

	if transition != nil {
		if err := qtx.InsertCheckStateTransition(ctx, sqlc.InsertCheckStateTransitionParams{
			ID:         transition.ID,
			CheckID:    transition.CheckID,
			FromHealth: transition.FromHealth,
			ToHealth:   transition.ToHealth,
			OccurredAt: transition.OccurredAt.UTC().Format(time.RFC3339Nano),
			Reason:     transition.Reason,
		}); err != nil {
			return fmt.Errorf("insert check state transition: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit record check state tx: %w", err)
	}
	return nil
}

// ListCheckStateTransitions lists persisted Health state transitions for a Check, newest first.
func (r *SQLiteCheckRepository) ListCheckStateTransitions(ctx context.Context, checkID string, limit int) ([]CheckStateTransitionRecord, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := r.queries.ListCheckStateTransitionsByCheckID(ctx, sqlc.ListCheckStateTransitionsByCheckIDParams{
		CheckID: checkID,
		Limit:   int64(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("list check state transitions: %w", err)
	}
	out := make([]CheckStateTransitionRecord, 0, len(rows))
	for _, row := range rows {
		ts, err := time.Parse(time.RFC3339Nano, row.OccurredAt)
		if err != nil {
			return nil, fmt.Errorf("parse transition occurred_at: %w", err)
		}
		out = append(out, CheckStateTransitionRecord{
			ID:         row.ID,
			CheckID:    row.CheckID,
			FromHealth: row.FromHealth,
			ToHealth:   row.ToHealth,
			OccurredAt: ts,
			Reason:     row.Reason,
		})
	}
	return out, nil
}

// InsertCheckGap records a no-data gap for a Check.
func (r *SQLiteCheckRepository) InsertCheckGap(ctx context.Context, gap CheckGapRecord) error {
	if err := r.queries.InsertCheckGap(ctx, sqlc.InsertCheckGapParams{
		ID:        gap.ID,
		CheckID:   gap.CheckID,
		StartedAt: gap.StartedAt.UTC().Format(time.RFC3339Nano),
		EndedAt:   gap.EndedAt.UTC().Format(time.RFC3339Nano),
		Reason:    gap.Reason,
	}); err != nil {
		return fmt.Errorf("insert check gap: %w", err)
	}
	return nil
}

// ListCheckGaps lists persisted no-data gaps for a Check, newest first.
func (r *SQLiteCheckRepository) ListCheckGaps(ctx context.Context, checkID string, limit int) ([]CheckGapRecord, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := r.queries.ListCheckGapsByCheckID(ctx, sqlc.ListCheckGapsByCheckIDParams{
		CheckID: checkID,
		Limit:   int64(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("list check gaps: %w", err)
	}
	out := make([]CheckGapRecord, 0, len(rows))
	for _, row := range rows {
		startedAt, err := time.Parse(time.RFC3339Nano, row.StartedAt)
		if err != nil {
			return nil, fmt.Errorf("parse gap started_at: %w", err)
		}
		endedAt, err := time.Parse(time.RFC3339Nano, row.EndedAt)
		if err != nil {
			return nil, fmt.Errorf("parse gap ended_at: %w", err)
		}
		out = append(out, CheckGapRecord{
			ID:        row.ID,
			CheckID:   row.CheckID,
			StartedAt: startedAt,
			EndedAt:   endedAt,
			Reason:    row.Reason,
		})
	}
	return out, nil
}

// ListCheckGapsSince lists persisted no-data gaps for a Check that end at or after since, ordered chronologically.
func (r *SQLiteCheckRepository) ListCheckGapsSince(ctx context.Context, checkID string, since time.Time) ([]CheckGapRecord, error) {
	sinceUTC := since.UTC()
	rows, err := r.queries.ListCheckGapsByCheckIDSince(ctx, sqlc.ListCheckGapsByCheckIDSinceParams{
		CheckID: checkID,
		EndedAt: sinceUTC.Truncate(time.Second).Format("2006-01-02T15:04:05"),
	})
	if err != nil {
		return nil, fmt.Errorf("list check gaps since: %w", err)
	}
	out := make([]CheckGapRecord, 0, len(rows))
	for _, row := range rows {
		startedAt, err := time.Parse(time.RFC3339Nano, row.StartedAt)
		if err != nil {
			return nil, fmt.Errorf("parse gap started_at: %w", err)
		}
		endedAt, err := time.Parse(time.RFC3339Nano, row.EndedAt)
		if err != nil {
			return nil, fmt.Errorf("parse gap ended_at: %w", err)
		}
		if !endedAt.After(sinceUTC) {
			continue
		}
		out = append(out, CheckGapRecord{
			ID:        row.ID,
			CheckID:   row.CheckID,
			StartedAt: startedAt,
			EndedAt:   endedAt,
			Reason:    row.Reason,
		})
	}
	return out, nil
}

// ListCheckSecrets returns all encrypted HTTP credential records for a Check.
func (r *SQLiteCheckRepository) ListCheckSecrets(ctx context.Context, checkID string) ([]CheckSecretRecord, error) {
	rows, err := r.queries.ListCheckSecretsByCheckID(ctx, checkID)
	if err != nil {
		return nil, fmt.Errorf("list check secrets: %w", err)
	}
	return mapCheckSecretRows(rows)
}

// ListAllCheckSecrets returns all encrypted HTTP credential records across all Checks.
func (r *SQLiteCheckRepository) ListAllCheckSecrets(ctx context.Context) ([]CheckSecretRecord, error) {
	rows, err := r.queries.ListAllCheckSecrets(ctx)
	if err != nil {
		return nil, fmt.Errorf("list all check secrets: %w", err)
	}
	return mapCheckSecretRows(rows)
}

// ReplaceCheckSecrets atomically replaces the full set of encrypted HTTP credentials for a Check.
func (r *SQLiteCheckRepository) ReplaceCheckSecrets(ctx context.Context, checkID string, secrets []CheckSecretRecord) error {
	tx, err := r.conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin replace check secrets tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	qtx := r.queries.WithTx(tx)
	if err := qtx.DeleteCheckSecretsByCheckID(ctx, checkID); err != nil {
		return fmt.Errorf("clear check secrets: %w", err)
	}
	for _, sec := range secrets {
		if err := qtx.UpsertCheckSecret(ctx, sqlc.UpsertCheckSecretParams{
			CheckID:    checkID,
			SecretKey:  sec.SecretKey,
			Ciphertext: sec.Ciphertext,
			UpdatedAt:  sec.UpdatedAt.UTC().Format(time.RFC3339Nano),
		}); err != nil {
			return fmt.Errorf("upsert check secret %q: %w", sec.SecretKey, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit replace check secrets tx: %w", err)
	}
	return nil
}

func mapCheckSecretRows(rows []sqlc.CheckSecret) ([]CheckSecretRecord, error) {
	out := make([]CheckSecretRecord, 0, len(rows))
	for _, row := range rows {
		updatedAt, err := time.Parse(time.RFC3339Nano, row.UpdatedAt)
		if err != nil {
			return nil, fmt.Errorf("parse check secret updated_at: %w", err)
		}
		out = append(out, CheckSecretRecord{
			CheckID:    row.CheckID,
			SecretKey:  row.SecretKey,
			Ciphertext: row.Ciphertext,
			UpdatedAt:  updatedAt,
		})
	}
	return out, nil
}

// InsertCheckResult persists one Check Result row using plain portable SQL.
func (r *SQLCheckResultRepository) InsertCheckResult(ctx context.Context, rec CheckResultRecord) error {
	if err := r.queries.InsertCheckResult(ctx, sqlc.InsertCheckResultParams{
		ID:                   rec.ID,
		CheckID:              rec.CheckID,
		CheckedAt:            rec.CheckedAt.UTC().Format(time.RFC3339Nano),
		Passed:               boolToInt64(rec.Passed),
		ResponseTimeMs:       rec.ResponseTimeMS,
		StatusCode:           nullableIntPtr(rec.StatusCode),
		ErrorMessage:         rec.ErrorMessage,
		ConditionResultsJson: rec.ConditionResultsJSON,
	}); err != nil {
		return fmt.Errorf("insert check result: %w", err)
	}
	return nil
}

// ListCheckResults returns paginated Check Results for a Check, newest first, along with total count.
func (r *SQLCheckResultRepository) ListCheckResults(ctx context.Context, checkID string, limit, offset int) ([]CheckResultRecord, int, error) {
	if limit <= 0 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	total, err := r.queries.CountCheckResultsByCheckID(ctx, checkID)
	if err != nil {
		return nil, 0, fmt.Errorf("count check results: %w", err)
	}
	rows, err := r.queries.ListCheckResultsByCheckID(ctx, sqlc.ListCheckResultsByCheckIDParams{
		CheckID: checkID,
		Limit:   int64(limit),
		Offset:  int64(offset),
	})
	if err != nil {
		return nil, 0, fmt.Errorf("list check results: %w", err)
	}
	out, err := mapCheckResultRows(rows)
	if err != nil {
		return nil, 0, err
	}
	return out, int(total), nil
}

// ListCheckResultsBefore returns all raw Check Results with checked_at strictly before before.
func (r *SQLCheckResultRepository) ListCheckResultsBefore(ctx context.Context, before time.Time) ([]CheckResultRecord, error) {
	beforeUTC := before.UTC()
	upperBound := beforeUTC.Add(time.Second).Truncate(time.Second).Format("2006-01-02T15:04:05")
	rows, err := r.queries.ListCheckResultsBefore(ctx, upperBound)
	if err != nil {
		return nil, fmt.Errorf("list check results before: %w", err)
	}
	mapped, err := mapCheckResultRows(rows)
	if err != nil {
		return nil, err
	}
	out := make([]CheckResultRecord, 0, len(mapped))
	for _, rec := range mapped {
		if rec.CheckedAt.Before(beforeUTC) {
			out = append(out, rec)
		}
	}
	return out, nil
}

// ListCheckResultsSince returns raw Check Results for a Check at or after since, ordered chronologically.
func (r *SQLCheckResultRepository) ListCheckResultsSince(ctx context.Context, checkID string, since time.Time) ([]CheckResultRecord, error) {
	sinceUTC := since.UTC()
	lowerBound := sinceUTC.Truncate(time.Second).Format("2006-01-02T15:04:05")
	rows, err := r.queries.ListCheckResultsByCheckIDSince(ctx, sqlc.ListCheckResultsByCheckIDSinceParams{
		CheckID:   checkID,
		CheckedAt: lowerBound,
	})
	if err != nil {
		return nil, fmt.Errorf("list check results since: %w", err)
	}
	mapped, err := mapCheckResultRows(rows)
	if err != nil {
		return nil, err
	}
	out := make([]CheckResultRecord, 0, len(mapped))
	for _, rec := range mapped {
		if !rec.CheckedAt.Before(sinceUTC) {
			out = append(out, rec)
		}
	}
	return out, nil
}

// DeleteCheckResultsBefore removes raw Check Results strictly older than before.
func (r *SQLCheckResultRepository) DeleteCheckResultsBefore(ctx context.Context, before time.Time) (int64, error) {
	cutoff := before.UTC().Truncate(time.Second).Format("2006-01-02T15:04:05")
	deleted, err := r.queries.DeleteCheckResultsBefore(ctx, cutoff)
	if err != nil {
		return 0, fmt.Errorf("delete check results before: %w", err)
	}
	return deleted, nil
}

// GetCheckResultRollup fetches a single hourly rollup bucket for a Check.
func (r *SQLCheckResultRepository) GetCheckResultRollup(ctx context.Context, checkID string, bucketStart time.Time) (CheckResultRollupRecord, error) {
	row, err := r.queries.GetCheckResultRollup(ctx, sqlc.GetCheckResultRollupParams{
		CheckID:     checkID,
		BucketStart: bucketStart.UTC().Truncate(time.Hour).Format(time.RFC3339),
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return CheckResultRollupRecord{}, ErrNotFound
		}
		return CheckResultRollupRecord{}, fmt.Errorf("get check result rollup: %w", err)
	}
	return mapCheckResultRollupRow(row)
}

// UpsertCheckResultRollup creates or replaces an hourly Check Result rollup bucket.
func (r *SQLCheckResultRepository) UpsertCheckResultRollup(ctx context.Context, rec CheckResultRollupRecord) error {
	if err := r.queries.UpsertCheckResultRollup(ctx, sqlc.UpsertCheckResultRollupParams{
		CheckID:           rec.CheckID,
		BucketStart:       rec.BucketStart.UTC().Truncate(time.Hour).Format(time.RFC3339),
		TotalCount:        rec.TotalCount,
		PassedCount:       rec.PassedCount,
		FailedCount:       rec.FailedCount,
		PassRate:          rec.PassRate,
		MinResponseTimeMs: rec.MinResponseTimeMS,
		AvgResponseTimeMs: rec.AvgResponseTimeMS,
		MaxResponseTimeMs: rec.MaxResponseTimeMS,
	}); err != nil {
		return fmt.Errorf("upsert check result rollup: %w", err)
	}
	return nil
}

// ListCheckResultRollupsSince returns hourly rollups for a Check at or after since, ordered chronologically.
func (r *SQLCheckResultRepository) ListCheckResultRollupsSince(ctx context.Context, checkID string, since time.Time) ([]CheckResultRollupRecord, error) {
	rows, err := r.queries.ListCheckResultRollupsByCheckIDSince(ctx, sqlc.ListCheckResultRollupsByCheckIDSinceParams{
		CheckID:     checkID,
		BucketStart: since.UTC().Truncate(time.Hour).Format(time.RFC3339),
	})
	if err != nil {
		return nil, fmt.Errorf("list check result rollups since: %w", err)
	}
	out := make([]CheckResultRollupRecord, 0, len(rows))
	for _, row := range rows {
		rec, err := mapCheckResultRollupRow(row)
		if err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, nil
}

// DeleteCheckResultRollupsBefore removes hourly rollups strictly older than before.
func (r *SQLCheckResultRepository) DeleteCheckResultRollupsBefore(ctx context.Context, before time.Time) (int64, error) {
	cutoff := before.UTC().Truncate(time.Hour).Format(time.RFC3339)
	deleted, err := r.queries.DeleteCheckResultRollupsBefore(ctx, cutoff)
	if err != nil {
		return 0, fmt.Errorf("delete check result rollups before: %w", err)
	}
	return deleted, nil
}

// GetMetaValue reads a key-value entry from system_meta.
func (r *SQLiteCheckRepository) GetMetaValue(ctx context.Context, key string) (string, *time.Time, error) {
	row, err := r.queries.GetSystemMeta(ctx, key)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", nil, ErrNotFound
		}
		return "", nil, fmt.Errorf("get system meta %q: %w", key, err)
	}
	var updatedAt *time.Time
	if row.UpdatedAt != "" {
		if ts, parseErr := time.Parse(time.RFC3339Nano, row.UpdatedAt); parseErr == nil {
			updatedAt = &ts
		}
	}
	return row.Value, updatedAt, nil
}

// UpsertMetaValue writes a key-value entry to system_meta.
func (r *SQLiteCheckRepository) UpsertMetaValue(ctx context.Context, key, value string, updatedAt time.Time) error {
	if err := r.queries.UpsertSystemMeta(ctx, sqlc.UpsertSystemMetaParams{
		Key:       key,
		Value:     value,
		UpdatedAt: updatedAt.UTC().Format(time.RFC3339Nano),
	}); err != nil {
		return fmt.Errorf("upsert system meta %q: %w", key, err)
	}
	return nil
}

func mapCheckResultRows(rows []sqlc.CheckResult) ([]CheckResultRecord, error) {
	out := make([]CheckResultRecord, 0, len(rows))
	for _, row := range rows {
		checkedAt, err := time.Parse(time.RFC3339Nano, row.CheckedAt)
		if err != nil {
			return nil, fmt.Errorf("parse check result checked_at: %w", err)
		}
		var statusCode *int
		if row.StatusCode.Valid {
			v := int(row.StatusCode.Int64)
			statusCode = &v
		}
		out = append(out, CheckResultRecord{
			ID:                   row.ID,
			CheckID:              row.CheckID,
			CheckedAt:            checkedAt,
			Passed:               row.Passed != 0,
			ResponseTimeMS:       row.ResponseTimeMs,
			StatusCode:           statusCode,
			ErrorMessage:         row.ErrorMessage,
			ConditionResultsJSON: row.ConditionResultsJson,
		})
	}
	return out, nil
}

func mapCheckResultRollupRow(row sqlc.CheckResultRollup) (CheckResultRollupRecord, error) {
	bucketStart, err := time.Parse(time.RFC3339, row.BucketStart)
	if err != nil {
		return CheckResultRollupRecord{}, fmt.Errorf("parse rollup bucket_start: %w", err)
	}
	return CheckResultRollupRecord{
		CheckID:           row.CheckID,
		BucketStart:       bucketStart,
		TotalCount:        row.TotalCount,
		PassedCount:       row.PassedCount,
		FailedCount:       row.FailedCount,
		PassRate:          row.PassRate,
		MinResponseTimeMS: row.MinResponseTimeMs,
		AvgResponseTimeMS: row.AvgResponseTimeMs,
		MaxResponseTimeMS: row.MaxResponseTimeMs,
	}, nil
}

func parseNullableTime(ns sql.NullString, label string) (*time.Time, error) {
	if !ns.Valid || ns.String == "" {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339Nano, ns.String)
	if err != nil {
		return nil, fmt.Errorf("parse check %s: %w", label, err)
	}
	return &t, nil
}

func mapCheckRow(row sqlc.Check) (CheckRecord, error) {
	createdAt, err := time.Parse(time.RFC3339Nano, row.CreatedAt)
	if err != nil {
		return CheckRecord{}, fmt.Errorf("parse check created_at: %w", err)
	}
	updatedAt, err := time.Parse(time.RFC3339Nano, row.UpdatedAt)
	if err != nil {
		return CheckRecord{}, fmt.Errorf("parse check updated_at: %w", err)
	}
	snoozeUntil, err := parseNullableTime(row.SnoozeUntil, "snooze_until")
	if err != nil {
		return CheckRecord{}, err
	}
	pausedSince, err := parseNullableTime(row.PausedSince, "paused_since")
	if err != nil {
		return CheckRecord{}, err
	}
	lastRunAt, err := parseNullableTime(row.LastRunAt, "last_run_at")
	if err != nil {
		return CheckRecord{}, err
	}
	lastStateChangeAt, err := parseNullableTime(row.LastStateChangeAt, "last_state_change_at")
	if err != nil {
		return CheckRecord{}, err
	}
	lastAlertedAt, err := parseNullableTime(row.LastAlertedAt, "last_alerted_at")
	if err != nil {
		return CheckRecord{}, err
	}
	var lastResponseTimeMS *int64
	if row.LastResponseTimeMs.Valid {
		v := row.LastResponseTimeMs.Int64
		lastResponseTimeMS = &v
	}
	var lastPassed *bool
	if row.LastPassed.Valid {
		v := row.LastPassed.Int64 != 0
		lastPassed = &v
	}

	return CheckRecord{
		ID:                      row.ID,
		Name:                    row.Name,
		Type:                    row.Type,
		Target:                  row.Target,
		HTTPMethod:              row.HttpMethod,
		VerifyTLS:               row.VerifyTls != 0,
		DNSRecordType:           row.DnsRecordType,
		DNSResolver:             row.DnsResolver,
		IntervalSeconds:         int(row.IntervalSeconds),
		TimeoutSeconds:          int(row.TimeoutSeconds),
		ConditionsJSON:          row.ConditionsJson,
		FailureThreshold:        int(row.FailureThreshold),
		SuccessThreshold:        int(row.SuccessThreshold),
		ReminderIntervalSeconds: int(row.ReminderIntervalSeconds),
		Enabled:                 row.Enabled != 0,
		SnoozeUntil:             snoozeUntil,
		PausedSince:             pausedSince,
		EntityType:              row.EntityType,
		EntityID:                row.EntityID,
		Orphaned:                row.Orphaned != 0,
		Notes:                   row.Notes,
		Health:                  row.Health,
		ConsecutiveFailures:     int(row.ConsecutiveFailures),
		ConsecutiveSuccesses:    int(row.ConsecutiveSuccesses),
		LastRunAt:               lastRunAt,
		LastStateChangeAt:       lastStateChangeAt,
		LastAlertedAt:           lastAlertedAt,
		LastResponseTimeMS:      lastResponseTimeMS,
		LastPassed:              lastPassed,
		LastError:               row.LastError,
		CreatedAt:               createdAt,
		UpdatedAt:               updatedAt,
	}, nil
}

// InsertIgnoredCheckSuggestion records an Ignored Suggestion (idempotent).
func (r *SQLiteCheckRepository) InsertIgnoredCheckSuggestion(ctx context.Context, rec IgnoredCheckSuggestionRecord) error {
	if err := r.queries.InsertIgnoredCheckSuggestion(ctx, sqlc.InsertIgnoredCheckSuggestionParams{
		EntityType:    rec.EntityType,
		EntityID:      rec.EntityID,
		CheckType:     rec.CheckType,
		Target:        rec.Target,
		DnsRecordType: rec.DNSRecordType,
		CreatedAt:     rec.CreatedAt.UTC().Format(time.RFC3339Nano),
	}); err != nil {
		return fmt.Errorf("insert ignored check suggestion: %w", err)
	}
	return nil
}

// DeleteIgnoredCheckSuggestion removes an Ignored Suggestion record (idempotent).
func (r *SQLiteCheckRepository) DeleteIgnoredCheckSuggestion(ctx context.Context, entityType, entityID, checkType, target, dnsRecordType string) error {
	if err := r.queries.DeleteIgnoredCheckSuggestion(ctx, sqlc.DeleteIgnoredCheckSuggestionParams{
		EntityType:    entityType,
		EntityID:      entityID,
		CheckType:     checkType,
		Target:        target,
		DnsRecordType: dnsRecordType,
	}); err != nil {
		return fmt.Errorf("delete ignored check suggestion: %w", err)
	}
	return nil
}

// DeleteIgnoredCheckSuggestionsByEntity removes all Ignored Suggestions for a deleted Entity.
func (r *SQLiteCheckRepository) DeleteIgnoredCheckSuggestionsByEntity(ctx context.Context, entityType, entityID string) error {
	if err := r.queries.DeleteIgnoredCheckSuggestionsByEntity(ctx, sqlc.DeleteIgnoredCheckSuggestionsByEntityParams{
		EntityType: entityType,
		EntityID:   entityID,
	}); err != nil {
		return fmt.Errorf("delete ignored check suggestions by entity: %w", err)
	}
	return nil
}

// ListIgnoredCheckSuggestions returns all persisted Ignored Suggestion records.
func (r *SQLiteCheckRepository) ListIgnoredCheckSuggestions(ctx context.Context) ([]IgnoredCheckSuggestionRecord, error) {
	rows, err := r.queries.ListIgnoredCheckSuggestions(ctx)
	if err != nil {
		return nil, fmt.Errorf("list ignored check suggestions: %w", err)
	}
	return mapIgnoredCheckSuggestionRows(rows)
}

// ListIgnoredCheckSuggestionsByEntity returns persisted Ignored Suggestion records for one Entity.
func (r *SQLiteCheckRepository) ListIgnoredCheckSuggestionsByEntity(ctx context.Context, entityType, entityID string) ([]IgnoredCheckSuggestionRecord, error) {
	rows, err := r.queries.ListIgnoredCheckSuggestionsByEntity(ctx, sqlc.ListIgnoredCheckSuggestionsByEntityParams{
		EntityType: entityType,
		EntityID:   entityID,
	})
	if err != nil {
		return nil, fmt.Errorf("list ignored check suggestions by entity: %w", err)
	}
	return mapIgnoredCheckSuggestionRows(rows)
}

func mapIgnoredCheckSuggestionRows(rows []sqlc.IgnoredCheckSuggestion) ([]IgnoredCheckSuggestionRecord, error) {
	out := make([]IgnoredCheckSuggestionRecord, 0, len(rows))
	for _, row := range rows {
		createdAt, err := time.Parse(time.RFC3339Nano, row.CreatedAt)
		if err != nil {
			return nil, fmt.Errorf("parse ignored check suggestion created_at: %w", err)
		}
		out = append(out, IgnoredCheckSuggestionRecord{
			EntityType:    row.EntityType,
			EntityID:      row.EntityID,
			CheckType:     row.CheckType,
			Target:        row.Target,
			DNSRecordType: row.DnsRecordType,
			CreatedAt:     createdAt,
		})
	}
	return out, nil
}
