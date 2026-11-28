package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"homa/internal/db/sqlc"
)

// ErrJobOverlap indicates an active queued or running job already exists for the same dedupe key.
var ErrJobOverlap = errors.New("an active job run already exists for this target")

// JobRunRecord represents a persisted background job execution row.
type JobRunRecord struct {
	ID                string
	JobType           string
	Status            string
	TargetType        string
	TargetID          *string
	TargetName        string
	DedupeKey         string
	TriggerSource     string
	TriggeredByUserID *string
	TriggeredByName   string
	ScheduleID        *string
	ScheduleName      string
	PayloadJSON       string
	SummaryJSON       string
	ErrorMessage      string
	ProgressCompleted int
	ProgressTotal     int
	QueuedAt          time.Time
	StartedAt         *time.Time
	FinishedAt        *time.Time
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// JobLogRecord represents a persisted structured log entry for a job run.
type JobLogRecord struct {
	ID         int64
	RunID      string
	Level      string
	Message    string
	FieldsJSON string
	CreatedAt  time.Time
}

// JobScheduleRecord represents a persisted recurring cron schedule row.
type JobScheduleRecord struct {
	ID          string
	Name        string
	JobType     string
	TargetKey   string
	CronExpr    string
	PayloadJSON string
	Enabled     bool
	LastRunAt   *time.Time
	NextRunAt   *time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// JobRepository abstracts SQLite persistence for background job runs, logs, and cron schedules.
type JobRepository interface {
	CreateJobRun(ctx context.Context, run JobRunRecord, rejectOverlap bool) (JobRunRecord, error)
	GetJobRunByID(ctx context.Context, id string) (JobRunRecord, error)
	ListAllJobRuns(ctx context.Context) ([]JobRunRecord, error)
	ListJobRunsByStatus(ctx context.Context, status string) ([]JobRunRecord, error)
	MarkJobRunRunning(ctx context.Context, id string, startedAt time.Time) (JobRunRecord, bool, error)
	UpdateJobRunProgress(ctx context.Context, id string, completed, total int, updatedAt time.Time) (JobRunRecord, error)
	CompleteJobRun(ctx context.Context, id, status, summaryJSON, errorMessage string, finishedAt time.Time) (JobRunRecord, error)
	RecoverInterruptedRuns(ctx context.Context, now time.Time) ([]JobRunRecord, error)

	InsertJobLog(ctx context.Context, entry JobLogRecord) (JobLogRecord, error)
	ListJobLogs(ctx context.Context, runID string, afterID int64) ([]JobLogRecord, error)

	CreateJobSchedule(ctx context.Context, sched JobScheduleRecord) (JobScheduleRecord, error)
	GetJobScheduleByID(ctx context.Context, id string) (JobScheduleRecord, error)
	ListAllJobSchedules(ctx context.Context) ([]JobScheduleRecord, error)
	ListDueJobSchedules(ctx context.Context, now time.Time) ([]JobScheduleRecord, error)
	UpdateJobSchedule(ctx context.Context, sched JobScheduleRecord) (JobScheduleRecord, error)
	UpdateJobScheduleRunTimes(ctx context.Context, id string, lastRunAt, nextRunAt *time.Time, updatedAt time.Time) (JobScheduleRecord, error)
	DeleteJobSchedule(ctx context.Context, id string) (bool, error)
}

// SQLiteJobRepository implements JobRepository against SQLite via sqlc.
type SQLiteJobRepository struct {
	conn    *sql.DB
	queries *sqlc.Queries
}

// NewSQLiteJobRepository constructs a SQLite-backed JobRepository.
func NewSQLiteJobRepository(conn *sql.DB) *SQLiteJobRepository {
	return &SQLiteJobRepository{
		conn:    conn,
		queries: sqlc.New(conn),
	}
}

// CreateJobRun inserts a new job run, optionally checking for overlapping active runs atomically.
func (r *SQLiteJobRepository) CreateJobRun(ctx context.Context, run JobRunRecord, rejectOverlap bool) (JobRunRecord, error) {
	tx, err := r.conn.BeginTx(ctx, nil)
	if err != nil {
		return JobRunRecord{}, fmt.Errorf("begin create job run tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	qtx := r.queries.WithTx(tx)
	if rejectOverlap && run.DedupeKey != "" {
		activeCount, countErr := qtx.CountActiveJobRunsByDedupeKey(ctx, run.DedupeKey)
		if countErr != nil {
			return JobRunRecord{}, fmt.Errorf("count active job runs by dedupe key: %w", countErr)
		}
		if activeCount > 0 {
			return JobRunRecord{}, ErrJobOverlap
		}
	}

	row, err := qtx.CreateJobRun(ctx, sqlc.CreateJobRunParams{
		ID:                run.ID,
		JobType:           run.JobType,
		Status:            run.Status,
		TargetType:        run.TargetType,
		TargetID:          nullableStringPtr(run.TargetID),
		TargetName:        run.TargetName,
		DedupeKey:         run.DedupeKey,
		TriggerSource:     run.TriggerSource,
		TriggeredByUserID: nullableStringPtr(run.TriggeredByUserID),
		TriggeredByName:   run.TriggeredByName,
		ScheduleID:        nullableStringPtr(run.ScheduleID),
		ScheduleName:      run.ScheduleName,
		PayloadJson:       run.PayloadJSON,
		SummaryJson:       run.SummaryJSON,
		ErrorMessage:      run.ErrorMessage,
		ProgressCompleted: int64(run.ProgressCompleted),
		ProgressTotal:     int64(run.ProgressTotal),
		QueuedAt:          run.QueuedAt.UTC().Format(time.RFC3339Nano),
		StartedAt:         nullableTimePtr(run.StartedAt),
		FinishedAt:        nullableTimePtr(run.FinishedAt),
		CreatedAt:         run.CreatedAt.UTC().Format(time.RFC3339Nano),
		UpdatedAt:         run.UpdatedAt.UTC().Format(time.RFC3339Nano),
	})
	if err != nil {
		return JobRunRecord{}, fmt.Errorf("create job run: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return JobRunRecord{}, fmt.Errorf("commit create job run tx: %w", err)
	}
	return mapJobRunRow(row)
}

// GetJobRunByID loads a single job run by ID.
func (r *SQLiteJobRepository) GetJobRunByID(ctx context.Context, id string) (JobRunRecord, error) {
	row, err := r.queries.GetJobRunByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return JobRunRecord{}, sql.ErrNoRows
		}
		return JobRunRecord{}, fmt.Errorf("get job run by id: %w", err)
	}
	return mapJobRunRow(row)
}

// ListAllJobRuns returns all job runs ordered newest-first.
func (r *SQLiteJobRepository) ListAllJobRuns(ctx context.Context) ([]JobRunRecord, error) {
	rows, err := r.queries.ListAllJobRuns(ctx)
	if err != nil {
		return nil, fmt.Errorf("list all job runs: %w", err)
	}
	out := make([]JobRunRecord, 0, len(rows))
	for _, row := range rows {
		rec, mapErr := mapJobRunRow(row)
		if mapErr != nil {
			return nil, mapErr
		}
		out = append(out, rec)
	}
	return out, nil
}

// ListJobRunsByStatus returns job runs matching a status ordered oldest-first.
func (r *SQLiteJobRepository) ListJobRunsByStatus(ctx context.Context, status string) ([]JobRunRecord, error) {
	rows, err := r.queries.ListJobRunsByStatus(ctx, status)
	if err != nil {
		return nil, fmt.Errorf("list job runs by status: %w", err)
	}
	out := make([]JobRunRecord, 0, len(rows))
	for _, row := range rows {
		rec, mapErr := mapJobRunRow(row)
		if mapErr != nil {
			return nil, mapErr
		}
		out = append(out, rec)
	}
	return out, nil
}

// MarkJobRunRunning atomically transitions a queued job run to running.
// Returns claimed=false if the run was already claimed or no longer queued.
func (r *SQLiteJobRepository) MarkJobRunRunning(ctx context.Context, id string, startedAt time.Time) (JobRunRecord, bool, error) {
	ts := startedAt.UTC().Format(time.RFC3339Nano)
	row, err := r.queries.MarkJobRunRunning(ctx, sqlc.MarkJobRunRunningParams{
		StartedAt: sql.NullString{String: ts, Valid: true},
		UpdatedAt: ts,
		ID:        id,
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return JobRunRecord{}, false, nil
		}
		return JobRunRecord{}, false, fmt.Errorf("mark job run running: %w", err)
	}
	rec, mapErr := mapJobRunRow(row)
	if mapErr != nil {
		return JobRunRecord{}, false, mapErr
	}
	return rec, true, nil
}

// UpdateJobRunProgress updates completed/total progress counters on a run.
func (r *SQLiteJobRepository) UpdateJobRunProgress(ctx context.Context, id string, completed, total int, updatedAt time.Time) (JobRunRecord, error) {
	row, err := r.queries.UpdateJobRunProgress(ctx, sqlc.UpdateJobRunProgressParams{
		ProgressCompleted: int64(completed),
		ProgressTotal:     int64(total),
		UpdatedAt:         updatedAt.UTC().Format(time.RFC3339Nano),
		ID:                id,
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return JobRunRecord{}, sql.ErrNoRows
		}
		return JobRunRecord{}, fmt.Errorf("update job run progress: %w", err)
	}
	return mapJobRunRow(row)
}

// CompleteJobRun transitions a job run to a terminal status with summary/error and finished timestamp.
func (r *SQLiteJobRepository) CompleteJobRun(ctx context.Context, id, status, summaryJSON, errorMessage string, finishedAt time.Time) (JobRunRecord, error) {
	ts := finishedAt.UTC().Format(time.RFC3339Nano)
	row, err := r.queries.CompleteJobRun(ctx, sqlc.CompleteJobRunParams{
		Status:       status,
		SummaryJson:  summaryJSON,
		ErrorMessage: errorMessage,
		FinishedAt:   sql.NullString{String: ts, Valid: true},
		UpdatedAt:    ts,
		ID:           id,
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return JobRunRecord{}, sql.ErrNoRows
		}
		return JobRunRecord{}, fmt.Errorf("complete job run: %w", err)
	}
	return mapJobRunRow(row)
}

// RecoverInterruptedRuns transitions any persisted runs left in `running` state to `interrupted`
// and appends an audit log note to each recovered run atomically.
func (r *SQLiteJobRepository) RecoverInterruptedRuns(ctx context.Context, now time.Time) ([]JobRunRecord, error) {
	tx, err := r.conn.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin recover interrupted runs tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	qtx := r.queries.WithTx(tx)
	runningRows, err := qtx.ListJobRunsByStatus(ctx, "running")
	if err != nil {
		return nil, fmt.Errorf("list running jobs for recovery: %w", err)
	}
	if len(runningRows) == 0 {
		return nil, nil
	}

	ts := now.UTC().Format(time.RFC3339Nano)
	recovered := make([]JobRunRecord, 0, len(runningRows))
	for _, row := range runningRows {
		updated, completeErr := qtx.CompleteJobRun(ctx, sqlc.CompleteJobRunParams{
			Status:       "interrupted",
			SummaryJson:  row.SummaryJson,
			ErrorMessage: "Run interrupted by unexpected server restart",
			FinishedAt:   sql.NullString{String: ts, Valid: true},
			UpdatedAt:    ts,
			ID:           row.ID,
		})
		if completeErr != nil {
			return nil, fmt.Errorf("mark job run %s interrupted: %w", row.ID, completeErr)
		}

		if _, logErr := qtx.InsertJobLog(ctx, sqlc.InsertJobLogParams{
			RunID:      row.ID,
			Level:      "warn",
			Message:    "Run was still in running state at server startup and was automatically transitioned to interrupted.",
			FieldsJson: `{"recovery":"startup"}`,
			CreatedAt:  ts,
		}); logErr != nil {
			return nil, fmt.Errorf("insert startup recovery audit log for %s: %w", row.ID, logErr)
		}

		rec, mapErr := mapJobRunRow(updated)
		if mapErr != nil {
			return nil, mapErr
		}
		recovered = append(recovered, rec)
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit recover interrupted runs tx: %w", err)
	}
	return recovered, nil
}

// InsertJobLog appends a structured log entry for a run.
func (r *SQLiteJobRepository) InsertJobLog(ctx context.Context, entry JobLogRecord) (JobLogRecord, error) {
	row, err := r.queries.InsertJobLog(ctx, sqlc.InsertJobLogParams{
		RunID:      entry.RunID,
		Level:      entry.Level,
		Message:    entry.Message,
		FieldsJson: entry.FieldsJSON,
		CreatedAt:  entry.CreatedAt.UTC().Format(time.RFC3339Nano),
	})
	if err != nil {
		return JobLogRecord{}, fmt.Errorf("insert job log: %w", err)
	}
	return mapJobLogRow(row)
}

// ListJobLogs returns persisted log entries for a run strictly after afterID, ordered by id ASC.
func (r *SQLiteJobRepository) ListJobLogs(ctx context.Context, runID string, afterID int64) ([]JobLogRecord, error) {
	rows, err := r.queries.ListJobLogsByRunID(ctx, sqlc.ListJobLogsByRunIDParams{
		RunID: runID,
		ID:    afterID,
	})
	if err != nil {
		return nil, fmt.Errorf("list job logs: %w", err)
	}
	out := make([]JobLogRecord, 0, len(rows))
	for _, row := range rows {
		rec, mapErr := mapJobLogRow(row)
		if mapErr != nil {
			return nil, mapErr
		}
		out = append(out, rec)
	}
	return out, nil
}

// CreateJobSchedule persists a new recurring cron schedule.
func (r *SQLiteJobRepository) CreateJobSchedule(ctx context.Context, sched JobScheduleRecord) (JobScheduleRecord, error) {
	row, err := r.queries.CreateJobSchedule(ctx, sqlc.CreateJobScheduleParams{
		ID:          sched.ID,
		Name:        sched.Name,
		JobType:     sched.JobType,
		TargetKey:   sched.TargetKey,
		CronExpr:    sched.CronExpr,
		PayloadJson: sched.PayloadJSON,
		Enabled:     boolToInt64(sched.Enabled),
		LastRunAt:   nullableRFC3339SecondPtr(sched.LastRunAt),
		NextRunAt:   nullableRFC3339SecondPtr(sched.NextRunAt),
		CreatedAt:   sched.CreatedAt.UTC().Format(time.RFC3339Nano),
		UpdatedAt:   sched.UpdatedAt.UTC().Format(time.RFC3339Nano),
	})
	if err != nil {
		if isUniqueConstraintErr(err) {
			return JobScheduleRecord{}, ErrConflict
		}
		return JobScheduleRecord{}, fmt.Errorf("create job schedule: %w", err)
	}
	return mapJobScheduleRow(row)
}

// GetJobScheduleByID loads a schedule by ID.
func (r *SQLiteJobRepository) GetJobScheduleByID(ctx context.Context, id string) (JobScheduleRecord, error) {
	row, err := r.queries.GetJobScheduleByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return JobScheduleRecord{}, sql.ErrNoRows
		}
		return JobScheduleRecord{}, fmt.Errorf("get job schedule by id: %w", err)
	}
	return mapJobScheduleRow(row)
}

// ListAllJobSchedules returns all schedules ordered alphabetically by name.
func (r *SQLiteJobRepository) ListAllJobSchedules(ctx context.Context) ([]JobScheduleRecord, error) {
	rows, err := r.queries.ListAllJobSchedules(ctx)
	if err != nil {
		return nil, fmt.Errorf("list all job schedules: %w", err)
	}
	out := make([]JobScheduleRecord, 0, len(rows))
	for _, row := range rows {
		rec, mapErr := mapJobScheduleRow(row)
		if mapErr != nil {
			return nil, mapErr
		}
		out = append(out, rec)
	}
	return out, nil
}

// ListDueJobSchedules returns enabled schedules whose next_run_at <= now.
func (r *SQLiteJobRepository) ListDueJobSchedules(ctx context.Context, now time.Time) ([]JobScheduleRecord, error) {
	rows, err := r.queries.ListDueJobSchedules(ctx, sql.NullString{
		String: now.UTC().Truncate(time.Second).Format(time.RFC3339),
		Valid:  true,
	})
	if err != nil {
		return nil, fmt.Errorf("list due job schedules: %w", err)
	}
	out := make([]JobScheduleRecord, 0, len(rows))
	for _, row := range rows {
		rec, mapErr := mapJobScheduleRow(row)
		if mapErr != nil {
			return nil, mapErr
		}
		out = append(out, rec)
	}
	return out, nil
}

// UpdateJobSchedule updates mutable fields on a recurring schedule.
func (r *SQLiteJobRepository) UpdateJobSchedule(ctx context.Context, sched JobScheduleRecord) (JobScheduleRecord, error) {
	row, err := r.queries.UpdateJobSchedule(ctx, sqlc.UpdateJobScheduleParams{
		Name:        sched.Name,
		JobType:     sched.JobType,
		TargetKey:   sched.TargetKey,
		CronExpr:    sched.CronExpr,
		PayloadJson: sched.PayloadJSON,
		Enabled:     boolToInt64(sched.Enabled),
		NextRunAt:   nullableRFC3339SecondPtr(sched.NextRunAt),
		UpdatedAt:   sched.UpdatedAt.UTC().Format(time.RFC3339Nano),
		ID:          sched.ID,
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return JobScheduleRecord{}, sql.ErrNoRows
		}
		if isUniqueConstraintErr(err) {
			return JobScheduleRecord{}, ErrConflict
		}
		return JobScheduleRecord{}, fmt.Errorf("update job schedule: %w", err)
	}
	return mapJobScheduleRow(row)
}

// UpdateJobScheduleRunTimes updates last_run_at and next_run_at after a scheduler tick.
func (r *SQLiteJobRepository) UpdateJobScheduleRunTimes(ctx context.Context, id string, lastRunAt, nextRunAt *time.Time, updatedAt time.Time) (JobScheduleRecord, error) {
	row, err := r.queries.UpdateJobScheduleRunTimes(ctx, sqlc.UpdateJobScheduleRunTimesParams{
		LastRunAt: nullableRFC3339SecondPtr(lastRunAt),
		NextRunAt: nullableRFC3339SecondPtr(nextRunAt),
		UpdatedAt: updatedAt.UTC().Format(time.RFC3339Nano),
		ID:        id,
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return JobScheduleRecord{}, sql.ErrNoRows
		}
		return JobScheduleRecord{}, fmt.Errorf("update job schedule run times: %w", err)
	}
	return mapJobScheduleRow(row)
}

// DeleteJobSchedule deletes a recurring schedule by ID.
func (r *SQLiteJobRepository) DeleteJobSchedule(ctx context.Context, id string) (bool, error) {
	affected, err := r.queries.DeleteJobSchedule(ctx, id)
	if err != nil {
		return false, fmt.Errorf("delete job schedule: %w", err)
	}
	return affected > 0, nil
}

func mapJobRunRow(row sqlc.JobRun) (JobRunRecord, error) {
	queuedAt, err := time.Parse(time.RFC3339Nano, row.QueuedAt)
	if err != nil {
		return JobRunRecord{}, fmt.Errorf("parse job run queued_at: %w", err)
	}
	createdAt, err := time.Parse(time.RFC3339Nano, row.CreatedAt)
	if err != nil {
		return JobRunRecord{}, fmt.Errorf("parse job run created_at: %w", err)
	}
	updatedAt, err := time.Parse(time.RFC3339Nano, row.UpdatedAt)
	if err != nil {
		return JobRunRecord{}, fmt.Errorf("parse job run updated_at: %w", err)
	}
	startedAt, err := parseOptionalTime(row.StartedAt)
	if err != nil {
		return JobRunRecord{}, fmt.Errorf("parse job run started_at: %w", err)
	}
	finishedAt, err := parseOptionalTime(row.FinishedAt)
	if err != nil {
		return JobRunRecord{}, fmt.Errorf("parse job run finished_at: %w", err)
	}

	return JobRunRecord{
		ID:                row.ID,
		JobType:           row.JobType,
		Status:            row.Status,
		TargetType:        row.TargetType,
		TargetID:          nullStringToPtr(row.TargetID),
		TargetName:        row.TargetName,
		DedupeKey:         row.DedupeKey,
		TriggerSource:     row.TriggerSource,
		TriggeredByUserID: nullStringToPtr(row.TriggeredByUserID),
		TriggeredByName:   row.TriggeredByName,
		ScheduleID:        nullStringToPtr(row.ScheduleID),
		ScheduleName:      row.ScheduleName,
		PayloadJSON:       row.PayloadJson,
		SummaryJSON:       row.SummaryJson,
		ErrorMessage:      row.ErrorMessage,
		ProgressCompleted: int(row.ProgressCompleted),
		ProgressTotal:     int(row.ProgressTotal),
		QueuedAt:          queuedAt,
		StartedAt:         startedAt,
		FinishedAt:        finishedAt,
		CreatedAt:         createdAt,
		UpdatedAt:         updatedAt,
	}, nil
}

func mapJobLogRow(row sqlc.JobLog) (JobLogRecord, error) {
	createdAt, err := time.Parse(time.RFC3339Nano, row.CreatedAt)
	if err != nil {
		return JobLogRecord{}, fmt.Errorf("parse job log created_at: %w", err)
	}
	return JobLogRecord{
		ID:         row.ID,
		RunID:      row.RunID,
		Level:      row.Level,
		Message:    row.Message,
		FieldsJSON: row.FieldsJson,
		CreatedAt:  createdAt,
	}, nil
}

func mapJobScheduleRow(row sqlc.JobSchedule) (JobScheduleRecord, error) {
	createdAt, err := time.Parse(time.RFC3339Nano, row.CreatedAt)
	if err != nil {
		return JobScheduleRecord{}, fmt.Errorf("parse job schedule created_at: %w", err)
	}
	updatedAt, err := time.Parse(time.RFC3339Nano, row.UpdatedAt)
	if err != nil {
		return JobScheduleRecord{}, fmt.Errorf("parse job schedule updated_at: %w", err)
	}
	lastRunAt, err := parseOptionalTime(row.LastRunAt)
	if err != nil {
		return JobScheduleRecord{}, fmt.Errorf("parse job schedule last_run_at: %w", err)
	}
	nextRunAt, err := parseOptionalTime(row.NextRunAt)
	if err != nil {
		return JobScheduleRecord{}, fmt.Errorf("parse job schedule next_run_at: %w", err)
	}

	return JobScheduleRecord{
		ID:          row.ID,
		Name:        row.Name,
		JobType:     row.JobType,
		TargetKey:   row.TargetKey,
		CronExpr:    row.CronExpr,
		PayloadJSON: row.PayloadJson,
		Enabled:     row.Enabled != 0,
		LastRunAt:   lastRunAt,
		NextRunAt:   nextRunAt,
		CreatedAt:   createdAt,
		UpdatedAt:   updatedAt,
	}, nil
}

func parseOptionalTime(ns sql.NullString) (*time.Time, error) {
	if !ns.Valid || ns.String == "" {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339Nano, ns.String)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func nullStringToPtr(ns sql.NullString) *string {
	if !ns.Valid || ns.String == "" {
		return nil
	}
	s := ns.String
	return &s
}

func nullableRFC3339SecondPtr(t *time.Time) sql.NullString {
	if t == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: t.UTC().Truncate(time.Second).Format(time.RFC3339), Valid: true}
}
