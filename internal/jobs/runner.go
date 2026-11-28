package jobs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"homa/internal/db"
)

const (
	// StatusQueued indicates the job run is persisted and waiting for an available worker.
	StatusQueued = "queued"
	// StatusRunning indicates a worker is actively executing the job run.
	StatusRunning = "running"
	// StatusSucceeded indicates the job run finished cleanly.
	StatusSucceeded = "succeeded"
	// StatusFailed indicates the job run terminated with an error.
	StatusFailed = "failed"
	// StatusInterrupted indicates the job run was still running across an unclean server restart.
	StatusInterrupted = "interrupted"

	// TriggerManual indicates an operator explicitly triggered the run via UI or API.
	TriggerManual = "manual"
	// TriggerSchedule indicates the in-process cron scheduler triggered the run.
	TriggerSchedule = "schedule"
	// TriggerAutoSync indicates an inventory change triggered an Auto-Sync run.
	TriggerAutoSync = "auto_sync"
	// TriggerSystem indicates an internal system trigger.
	TriggerSystem = "system"

	// LogLevelDebug marks verbose diagnostic entries.
	LogLevelDebug = "debug"
	// LogLevelInfo marks standard execution milestones.
	LogLevelInfo = "info"
	// LogLevelWarn marks non-fatal warnings and startup recovery notes.
	LogLevelWarn = "warn"
	// LogLevelError marks execution failures.
	LogLevelError = "error"

	defaultWorkerCount       = 4
	defaultQueueBuffer       = 256
	defaultSchedulerInterval = 15 * time.Second
	defaultPageSize          = 25
	maxPageSize              = 100
)

var (
	// ErrNotFound indicates a requested job run or schedule does not exist.
	ErrNotFound = errors.New("job resource not found")
	// ErrConflict indicates a unique constraint violation (such as duplicate schedule name).
	ErrConflict = errors.New("job resource conflict")
	// ErrOverlap indicates an active run already exists for the same target/profile dedupe key.
	ErrOverlap = errors.New("an active job run is already queued or running for this target")
	// ErrValidation indicates invalid caller-supplied job or schedule parameters.
	ErrValidation = errors.New("validation failed")
)

// JobRun represents the public audit view of a background job execution.
type JobRun struct {
	ID                string         `json:"id" doc:"Unique job run identifier"`
	JobType           string         `json:"job_type" doc:"Registered job type (e.g. automation_plan, automation_apply, network_scan, target_connectivity_check)"`
	Status            string         `json:"status" doc:"Lifecycle status (queued, running, succeeded, failed, interrupted)"`
	TargetType        string         `json:"target_type,omitempty" doc:"Optional target entity category (e.g. automation_target, scan_profile)"`
	TargetID          *string        `json:"target_id,omitempty" doc:"Optional target entity ID"`
	TargetName        string         `json:"target_name,omitempty" doc:"Human-readable target or profile name"`
	TriggerSource     string         `json:"trigger_source" doc:"How this run was initiated (manual, schedule, auto_sync, system)"`
	TriggeredByUserID *string        `json:"triggered_by_user_id,omitempty" doc:"User ID who triggered the run, when manual"`
	TriggeredByName   string         `json:"triggered_by_name,omitempty" doc:"Display name of triggering user or actor"`
	ScheduleID        *string        `json:"schedule_id,omitempty" doc:"Schedule ID when triggered by cron scheduler"`
	ScheduleName      string         `json:"schedule_name,omitempty" doc:"Schedule name when triggered by cron scheduler"`
	Summary           map[string]any `json:"summary,omitempty" doc:"Structured execution summary emitted upon completion"`
	ErrorMessage      string         `json:"error_message,omitempty" doc:"Failure or interruption summary when status is failed/interrupted"`
	ProgressCompleted int            `json:"progress_completed" doc:"Completed progress units"`
	ProgressTotal     int            `json:"progress_total" doc:"Total expected progress units (0 if indeterminate)"`
	QueuedAt          time.Time      `json:"queued_at" doc:"UTC timestamp when the run was queued"`
	StartedAt         *time.Time     `json:"started_at,omitempty" doc:"UTC timestamp when execution began"`
	FinishedAt        *time.Time     `json:"finished_at,omitempty" doc:"UTC timestamp when execution ended"`
	CreatedAt         time.Time      `json:"created_at" doc:"UTC creation timestamp"`
	UpdatedAt         time.Time      `json:"updated_at" doc:"UTC last-updated timestamp"`
}

// JobLogEntry represents a persisted structured log line for a job run.
type JobLogEntry struct {
	ID        int64          `json:"id" doc:"Monotonic log sequence identifier"`
	RunID     string         `json:"run_id" doc:"Parent job run identifier"`
	Level     string         `json:"level" doc:"Severity level (debug, info, warn, error)"`
	Message   string         `json:"message" doc:"Human-readable log message"`
	Fields    map[string]any `json:"fields,omitempty" doc:"Optional structured metadata"`
	CreatedAt time.Time      `json:"created_at" doc:"UTC timestamp when the log entry was emitted"`
}

// JobRunDetail pairs a job run's metadata with its persisted audit log lines.
type JobRunDetail struct {
	Run  JobRun        `json:"run" doc:"Job run metadata and status"`
	Logs []JobLogEntry `json:"logs" doc:"Persisted structured log entries ordered oldest-first"`
}

// JobRunListResult holds a paginated, filtered page of job runs.
type JobRunListResult struct {
	Items      []JobRun `json:"items" doc:"Job runs on the requested page"`
	Total      int      `json:"total" doc:"Total matching runs across all pages"`
	Page       int      `json:"page" doc:"Current 1-indexed page number"`
	PageSize   int      `json:"page_size" doc:"Number of runs per page"`
	TotalPages int      `json:"total_pages" doc:"Total number of pages"`
	JobTypes   []string `json:"job_types" doc:"Distinct job types present in history and registered handlers"`
}

// ActiveJobsSummary summarizes currently queued and running background executions.
type ActiveJobsSummary struct {
	Running    int      `json:"running" doc:"Number of actively running jobs"`
	Queued     int      `json:"queued" doc:"Number of queued jobs waiting for a worker"`
	ActiveRuns []JobRun `json:"active_runs" doc:"Currently active queued or running jobs"`
}

// JobSchedule represents a recurring SQLite-backed cron schedule.
type JobSchedule struct {
	ID        string         `json:"id" doc:"Unique schedule identifier"`
	Name      string         `json:"name" doc:"Human-readable unique schedule name"`
	JobType   string         `json:"job_type" doc:"Registered job type executed by this schedule"`
	TargetKey string         `json:"target_key" doc:"Deduplication key preventing overlapping runs for the same target/profile"`
	CronExpr  string         `json:"cron_expr" doc:"Standard 5-field cron expression (minute hour dom month dow)"`
	Payload   map[string]any `json:"payload" doc:"JSON payload delivered to the job handler"`
	Enabled   bool           `json:"enabled" doc:"Whether this schedule is actively evaluated"`
	LastRunAt *time.Time     `json:"last_run_at,omitempty" doc:"UTC timestamp of most recent scheduled dispatch"`
	NextRunAt *time.Time     `json:"next_run_at,omitempty" doc:"UTC timestamp of next scheduled evaluation"`
	CreatedAt time.Time      `json:"created_at" doc:"UTC creation timestamp"`
	UpdatedAt time.Time      `json:"updated_at" doc:"UTC last-updated timestamp"`
}

// ListRunsInput configures filtering, sorting, and pagination for Job History.
type ListRunsInput struct {
	JobType       string
	Status        string
	TriggerSource string
	TargetID      string
	Search        string
	SortBy        string
	SortDir       string
	Page          int
	PageSize      int
}

// EnqueueInput describes a new background job run to persist and dispatch.
type EnqueueInput struct {
	JobType           string
	TargetType        string
	TargetID          *string
	TargetName        string
	DedupeKey         string
	AllowOverlap      bool
	TriggerSource     string
	TriggeredByUserID *string
	TriggeredByName   string
	ScheduleID        *string
	ScheduleName      string
	Payload           map[string]any
}

// CreateScheduleInput defines parameters to create a recurring cron schedule.
type CreateScheduleInput struct {
	Name      string
	JobType   string
	TargetKey string
	CronExpr  string
	Payload   map[string]any
	Enabled   *bool
}

// UpdateScheduleInput defines partial updates to a recurring cron schedule.
type UpdateScheduleInput struct {
	Name       *string
	JobType    *string
	TargetKey  *string
	CronExpr   *string
	Payload    map[string]any
	SetPayload bool
	Enabled    *bool
}

// HandlerFunc executes a background job run using RunContext for structured logging and progress updates.
// Returning a summary map and nil error marks the run succeeded; returning a non-nil error marks it failed.
type HandlerFunc func(ctx context.Context, rc *RunContext) (map[string]any, error)

// RunContext is handed to each executing HandlerFunc to record structured logs and progress.
type RunContext struct {
	runner  *Runner
	run     JobRun
	payload map[string]any
}

// Run returns a copy of the job run metadata at execution start.
func (rc *RunContext) Run() JobRun {
	return rc.run
}

// Payload returns the decoded job input payload map.
func (rc *RunContext) Payload() map[string]any {
	return rc.payload
}

// Log persists a structured log entry in SQLite and streams it immediately to SSE subscribers.
func (rc *RunContext) Log(ctx context.Context, level, message string, fields map[string]any) error {
	return rc.runner.appendLog(ctx, rc.run.ID, level, message, fields)
}

// SetProgress persists updated completed/total progress counters and streams a progress event.
func (rc *RunContext) SetProgress(ctx context.Context, completed, total int) error {
	return rc.runner.updateProgress(ctx, rc.run.ID, completed, total)
}

// Options configures Runner worker pool concurrency and scheduler polling cadence.
type Options struct {
	WorkerCount       int
	SchedulerInterval time.Duration
	NowFunc           func() time.Time
}

// Runner coordinates the SQLite-backed in-process worker pool, cron scheduler, and live SSE broker.
type Runner struct {
	repo              db.JobRepository
	broker            *Broker
	workerCount       int
	schedulerInterval time.Duration
	nowFunc           func() time.Time

	handlersMu sync.RWMutex
	handlers   map[string]HandlerFunc
	onComplete []func(JobRun)

	queue chan string

	lifecycleMu sync.Mutex
	started     bool
	runCtx      context.Context
	cancel      context.CancelFunc
	wg          sync.WaitGroup
}

// NewRunner constructs a Runner wired to a JobRepository.
func NewRunner(repo db.JobRepository, opts Options) *Runner {
	workers := opts.WorkerCount
	if workers < 1 {
		workers = defaultWorkerCount
	}
	interval := opts.SchedulerInterval
	if interval <= 0 {
		interval = defaultSchedulerInterval
	}
	nowFn := opts.NowFunc
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	return &Runner{
		repo:              repo,
		broker:            NewBroker(),
		workerCount:       workers,
		schedulerInterval: interval,
		nowFunc:           nowFn,
		handlers:          make(map[string]HandlerFunc),
		queue:             make(chan string, defaultQueueBuffer),
	}
}

// Broker exposes the SSE pub/sub broker for streaming endpoints and subscriber inspection.
func (r *Runner) Broker() *Broker {
	return r.broker
}

// RegisterHandler associates a job type string with an execution handler.
func (r *Runner) RegisterHandler(jobType string, handler HandlerFunc) {
	r.handlersMu.Lock()
	defer r.handlersMu.Unlock()
	r.handlers[strings.TrimSpace(jobType)] = handler
}

// OnRunComplete registers a callback invoked after a job run reaches terminal status in SQLite.
func (r *Runner) OnRunComplete(fn func(JobRun)) {
	if fn == nil {
		return
	}
	r.handlersMu.Lock()
	defer r.handlersMu.Unlock()
	r.onComplete = append(r.onComplete, fn)
}

// RegisteredJobTypes returns all currently registered job type identifiers sorted alphabetically.
func (r *Runner) RegisteredJobTypes() []string {
	r.handlersMu.RLock()
	defer r.handlersMu.RUnlock()
	out := make([]string, 0, len(r.handlers))
	for k := range r.handlers {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// RecoverInterrupted transitions any persisted runs left in `running` state to `interrupted`
// with an audit log note. Called automatically by Start and also callable directly on startup.
func (r *Runner) RecoverInterrupted(ctx context.Context) ([]JobRun, error) {
	if r.repo == nil {
		return nil, nil
	}
	records, err := r.repo.RecoverInterruptedRuns(ctx, r.nowFunc())
	if err != nil {
		return nil, err
	}
	runs := make([]JobRun, 0, len(records))
	for _, rec := range records {
		run := toJobRun(rec)
		runs = append(runs, run)
		r.broker.Publish(StreamEvent{
			Type:  EventStatus,
			RunID: run.ID,
			Run:   &run,
		})
	}
	return runs, nil
}

// Start recovers interrupted runs, re-dispatches persisted queued runs, and starts worker
// goroutines plus the in-process cron scheduler loop.
func (r *Runner) Start(ctx context.Context) error {
	r.lifecycleMu.Lock()
	if r.started {
		r.lifecycleMu.Unlock()
		return nil
	}

	if _, err := r.RecoverInterrupted(ctx); err != nil {
		r.lifecycleMu.Unlock()
		return fmt.Errorf("recover interrupted job runs: %w", err)
	}

	queued, err := r.repo.ListJobRunsByStatus(ctx, StatusQueued)
	if err != nil {
		r.lifecycleMu.Unlock()
		return fmt.Errorf("load queued job runs on startup: %w", err)
	}

	runCtx, cancel := context.WithCancel(ctx)
	r.runCtx = runCtx
	r.cancel = cancel
	r.started = true
	r.wg.Add(r.workerCount + 1)
	r.lifecycleMu.Unlock()

	for i := 0; i < r.workerCount; i++ {
		go r.workerLoop(runCtx)
	}

	go r.schedulerLoop(runCtx)

	for _, rec := range queued {
		r.dispatchID(rec.ID)
	}
	return nil
}

// Stop signals all worker, scheduler, and SSE streams to exit and waits for clean completion.
func (r *Runner) Stop() {
	r.broker.Close()

	r.lifecycleMu.Lock()
	if !r.started {
		r.lifecycleMu.Unlock()
		return
	}
	cancel := r.cancel
	r.started = false
	r.lifecycleMu.Unlock()

	if cancel != nil {
		cancel()
	}
	r.wg.Wait()
}

// Enqueue persists a new queued job run in SQLite and dispatches it to the worker pool.
func (r *Runner) Enqueue(ctx context.Context, in EnqueueInput) (JobRun, error) {
	jobType := strings.TrimSpace(in.JobType)
	if jobType == "" {
		return JobRun{}, fmt.Errorf("%w: job_type is required", ErrValidation)
	}
	if _, ok := r.lookupHandler(jobType); !ok {
		return JobRun{}, fmt.Errorf("%w: unregistered job_type %q", ErrValidation, jobType)
	}

	triggerSource := strings.TrimSpace(in.TriggerSource)
	if triggerSource == "" {
		triggerSource = TriggerManual
	}
	switch triggerSource {
	case TriggerManual, TriggerSchedule, TriggerAutoSync, TriggerSystem:
	default:
		return JobRun{}, fmt.Errorf("%w: invalid trigger_source %q", ErrValidation, triggerSource)
	}

	payloadMap := in.Payload
	if payloadMap == nil {
		payloadMap = map[string]any{}
	}
	payloadBytes, err := json.Marshal(payloadMap)
	if err != nil {
		return JobRun{}, fmt.Errorf("marshal job payload: %w", err)
	}

	now := r.nowFunc()
	rec := db.JobRunRecord{
		ID:                uuid.NewString(),
		JobType:           jobType,
		Status:            StatusQueued,
		TargetType:        strings.TrimSpace(in.TargetType),
		TargetID:          trimOptionalPtr(in.TargetID),
		TargetName:        strings.TrimSpace(in.TargetName),
		DedupeKey:         strings.TrimSpace(in.DedupeKey),
		TriggerSource:     triggerSource,
		TriggeredByUserID: trimOptionalPtr(in.TriggeredByUserID),
		TriggeredByName:   strings.TrimSpace(in.TriggeredByName),
		ScheduleID:        trimOptionalPtr(in.ScheduleID),
		ScheduleName:      strings.TrimSpace(in.ScheduleName),
		PayloadJSON:       string(payloadBytes),
		SummaryJSON:       "{}",
		ErrorMessage:      "",
		ProgressCompleted: 0,
		ProgressTotal:     0,
		QueuedAt:          now,
		CreatedAt:         now,
		UpdatedAt:         now,
	}

	created, err := r.repo.CreateJobRun(ctx, rec, !in.AllowOverlap)
	if err != nil {
		if errors.Is(err, db.ErrJobOverlap) {
			return JobRun{}, ErrOverlap
		}
		return JobRun{}, err
	}

	run := toJobRun(created)
	r.broker.Publish(StreamEvent{
		Type:  EventStatus,
		RunID: run.ID,
		Run:   &run,
	})

	r.dispatchID(run.ID)
	return run, nil
}

// TickScheduler evaluates all enabled cron schedules due at or before now, prevents overlapping
// runs per target_key, dispatches due jobs, and advances each schedule's next_run_at.
func (r *Runner) TickScheduler(ctx context.Context, now time.Time) (int, error) {
	nowUTC := now.UTC()
	due, err := r.repo.ListDueJobSchedules(ctx, nowUTC)
	if err != nil {
		return 0, err
	}

	triggered := 0
	for _, sched := range due {
		parsed, parseErr := ParseCron(sched.CronExpr)
		if parseErr != nil {
			slog.Warn("skipping schedule with invalid cron expression", "schedule_id", sched.ID, "error", parseErr)
			continue
		}
		nextTime, nextErr := parsed.Next(nowUTC)
		if nextErr != nil {
			slog.Warn("failed to compute next cron trigger", "schedule_id", sched.ID, "error", nextErr)
			continue
		}

		payload := decodeJSONMap(sched.PayloadJSON)
		schedID := sched.ID
		targetName := sched.TargetKey
		if nameVal, ok := payload["target_name"].(string); ok && strings.TrimSpace(nameVal) != "" {
			targetName = strings.TrimSpace(nameVal)
		}
		var targetID *string
		if tid, ok := payload["target_id"].(string); ok && strings.TrimSpace(tid) != "" {
			trimmed := strings.TrimSpace(tid)
			targetID = &trimmed
		}
		targetType := ""
		if tt, ok := payload["target_type"].(string); ok {
			targetType = strings.TrimSpace(tt)
		}

		_, enqErr := r.Enqueue(ctx, EnqueueInput{
			JobType:         sched.JobType,
			TargetType:      targetType,
			TargetID:        targetID,
			TargetName:      targetName,
			DedupeKey:       sched.TargetKey,
			AllowOverlap:    false,
			TriggerSource:   TriggerSchedule,
			TriggeredByName: sched.Name,
			ScheduleID:      &schedID,
			ScheduleName:    sched.Name,
			Payload:         payload,
		})

		lastRun := sched.LastRunAt
		if enqErr == nil {
			triggered++
			t := nowUTC
			lastRun = &t
		} else if !errors.Is(enqErr, ErrOverlap) {
			slog.Warn("scheduled job dispatch failed", "schedule_id", sched.ID, "error", enqErr)
		}

		nextPtr := nextTime
		if _, updErr := r.repo.UpdateJobScheduleRunTimes(ctx, sched.ID, lastRun, &nextPtr, nowUTC); updErr != nil {
			slog.Warn("failed to advance schedule next_run_at", "schedule_id", sched.ID, "error", updErr)
		}
	}

	return triggered, nil
}

// ListRuns returns filtered, sorted, paginated Job History runs.
func (r *Runner) ListRuns(ctx context.Context, in ListRunsInput) (JobRunListResult, error) {
	rows, err := r.repo.ListAllJobRuns(ctx)
	if err != nil {
		return JobRunListResult{}, err
	}

	typeSet := make(map[string]struct{})
	for _, jt := range r.RegisteredJobTypes() {
		typeSet[jt] = struct{}{}
	}

	jobTypeFilter := strings.TrimSpace(in.JobType)
	statusFilter := strings.TrimSpace(in.Status)
	triggerFilter := strings.TrimSpace(in.TriggerSource)
	targetIDFilter := strings.TrimSpace(in.TargetID)
	search := strings.ToLower(strings.TrimSpace(in.Search))

	filtered := make([]JobRun, 0, len(rows))
	for _, row := range rows {
		typeSet[row.JobType] = struct{}{}
		run := toJobRun(row)

		if jobTypeFilter != "" && run.JobType != jobTypeFilter {
			continue
		}
		if statusFilter != "" && run.Status != statusFilter {
			continue
		}
		if triggerFilter != "" && run.TriggerSource != triggerFilter {
			continue
		}
		if targetIDFilter != "" && (run.TargetID == nil || *run.TargetID != targetIDFilter) {
			continue
		}
		if search != "" && !matchesJobSearch(run, search) {
			continue
		}
		filtered = append(filtered, run)
	}

	sortJobRuns(filtered, in.SortBy, in.SortDir)

	jobTypes := make([]string, 0, len(typeSet))
	for jt := range typeSet {
		jobTypes = append(jobTypes, jt)
	}
	sort.Strings(jobTypes)

	page := in.Page
	if page < 1 {
		page = 1
	}
	pageSize := in.PageSize
	if pageSize < 1 {
		pageSize = defaultPageSize
	}
	if pageSize > maxPageSize {
		pageSize = maxPageSize
	}

	total := len(filtered)
	totalPages := 0
	if total > 0 {
		totalPages = (total + pageSize - 1) / pageSize
	}

	start := (page - 1) * pageSize
	if start >= total {
		return JobRunListResult{
			Items:      []JobRun{},
			Total:      total,
			Page:       page,
			PageSize:   pageSize,
			TotalPages: totalPages,
			JobTypes:   jobTypes,
		}, nil
	}
	end := min(start+pageSize, total)

	return JobRunListResult{
		Items:      filtered[start:end],
		Total:      total,
		Page:       page,
		PageSize:   pageSize,
		TotalPages: totalPages,
		JobTypes:   jobTypes,
	}, nil
}

// ActiveSummary returns counts and metadata for currently queued and running jobs.
func (r *Runner) ActiveSummary(ctx context.Context) (ActiveJobsSummary, error) {
	runningRows, err := r.repo.ListJobRunsByStatus(ctx, StatusRunning)
	if err != nil {
		return ActiveJobsSummary{}, err
	}
	queuedRows, err := r.repo.ListJobRunsByStatus(ctx, StatusQueued)
	if err != nil {
		return ActiveJobsSummary{}, err
	}

	active := make([]JobRun, 0, len(runningRows)+len(queuedRows))
	for _, row := range runningRows {
		active = append(active, toJobRun(row))
	}
	for _, row := range queuedRows {
		active = append(active, toJobRun(row))
	}

	return ActiveJobsSummary{
		Running:    len(runningRows),
		Queued:     len(queuedRows),
		ActiveRuns: active,
	}, nil
}

// GetRunDetail returns a job run and all persisted log entries after afterLogID.
func (r *Runner) GetRunDetail(ctx context.Context, id string, afterLogID int64) (JobRunDetail, error) {
	rec, err := r.repo.GetJobRunByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return JobRunDetail{}, ErrNotFound
		}
		return JobRunDetail{}, err
	}
	logRows, err := r.repo.ListJobLogs(ctx, id, afterLogID)
	if err != nil {
		return JobRunDetail{}, err
	}
	logs := make([]JobLogEntry, 0, len(logRows))
	for _, row := range logRows {
		logs = append(logs, toJobLogEntry(row))
	}
	return JobRunDetail{
		Run:  toJobRun(rec),
		Logs: logs,
	}, nil
}

// ListSchedules returns all persisted recurring schedules.
func (r *Runner) ListSchedules(ctx context.Context) ([]JobSchedule, error) {
	rows, err := r.repo.ListAllJobSchedules(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]JobSchedule, 0, len(rows))
	for _, row := range rows {
		out = append(out, toJobSchedule(row))
	}
	return out, nil
}

// CreateSchedule validates a 5-field cron expression and persists a new schedule.
func (r *Runner) CreateSchedule(ctx context.Context, in CreateScheduleInput) (JobSchedule, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return JobSchedule{}, fmt.Errorf("%w: schedule name is required", ErrValidation)
	}
	jobType := strings.TrimSpace(in.JobType)
	if jobType == "" {
		return JobSchedule{}, fmt.Errorf("%w: job_type is required", ErrValidation)
	}
	targetKey := strings.TrimSpace(in.TargetKey)
	if targetKey == "" {
		return JobSchedule{}, fmt.Errorf("%w: target_key is required", ErrValidation)
	}
	cronExpr := strings.TrimSpace(in.CronExpr)
	parsed, err := ParseCron(cronExpr)
	if err != nil {
		return JobSchedule{}, err
	}

	now := r.nowFunc()
	nextRun, err := parsed.Next(now)
	if err != nil {
		return JobSchedule{}, err
	}

	payload := in.Payload
	if payload == nil {
		payload = map[string]any{}
	}
	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		return JobSchedule{}, fmt.Errorf("marshal schedule payload: %w", err)
	}

	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}

	var nextPtr *time.Time
	if enabled {
		nextPtr = &nextRun
	}

	created, err := r.repo.CreateJobSchedule(ctx, db.JobScheduleRecord{
		ID:          uuid.NewString(),
		Name:        name,
		JobType:     jobType,
		TargetKey:   targetKey,
		CronExpr:    cronExpr,
		PayloadJSON: string(payloadBytes),
		Enabled:     enabled,
		NextRunAt:   nextPtr,
		CreatedAt:   now,
		UpdatedAt:   now,
	})
	if err != nil {
		if errors.Is(err, db.ErrConflict) {
			return JobSchedule{}, fmt.Errorf("%w: schedule named %q already exists", ErrConflict, name)
		}
		return JobSchedule{}, err
	}
	return toJobSchedule(created), nil
}

// UpdateSchedule partially updates a recurring cron schedule.
func (r *Runner) UpdateSchedule(ctx context.Context, id string, in UpdateScheduleInput) (JobSchedule, error) {
	existing, err := r.repo.GetJobScheduleByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return JobSchedule{}, ErrNotFound
		}
		return JobSchedule{}, err
	}

	name := existing.Name
	if in.Name != nil {
		trimmed := strings.TrimSpace(*in.Name)
		if trimmed == "" {
			return JobSchedule{}, fmt.Errorf("%w: schedule name cannot be empty", ErrValidation)
		}
		name = trimmed
	}
	jobType := existing.JobType
	if in.JobType != nil {
		trimmed := strings.TrimSpace(*in.JobType)
		if trimmed == "" {
			return JobSchedule{}, fmt.Errorf("%w: job_type cannot be empty", ErrValidation)
		}
		jobType = trimmed
	}
	targetKey := existing.TargetKey
	if in.TargetKey != nil {
		trimmed := strings.TrimSpace(*in.TargetKey)
		if trimmed == "" {
			return JobSchedule{}, fmt.Errorf("%w: target_key cannot be empty", ErrValidation)
		}
		targetKey = trimmed
	}
	cronExpr := existing.CronExpr
	cronChanged := false
	if in.CronExpr != nil {
		cronExpr = strings.TrimSpace(*in.CronExpr)
		cronChanged = cronExpr != existing.CronExpr
	}
	parsed, err := ParseCron(cronExpr)
	if err != nil {
		return JobSchedule{}, err
	}

	payloadJSON := existing.PayloadJSON
	if in.SetPayload {
		p := in.Payload
		if p == nil {
			p = map[string]any{}
		}
		b, mErr := json.Marshal(p)
		if mErr != nil {
			return JobSchedule{}, fmt.Errorf("marshal schedule payload: %w", mErr)
		}
		payloadJSON = string(b)
	}

	enabled := existing.Enabled
	if in.Enabled != nil {
		enabled = *in.Enabled
	}

	now := r.nowFunc()
	nextRunAt := existing.NextRunAt
	if !enabled {
		nextRunAt = nil
	} else if cronChanged || !existing.Enabled || nextRunAt == nil {
		nextTime, nextErr := parsed.Next(now)
		if nextErr != nil {
			return JobSchedule{}, nextErr
		}
		nextRunAt = &nextTime
	}

	updated, err := r.repo.UpdateJobSchedule(ctx, db.JobScheduleRecord{
		ID:          existing.ID,
		Name:        name,
		JobType:     jobType,
		TargetKey:   targetKey,
		CronExpr:    cronExpr,
		PayloadJSON: payloadJSON,
		Enabled:     enabled,
		LastRunAt:   existing.LastRunAt,
		NextRunAt:   nextRunAt,
		CreatedAt:   existing.CreatedAt,
		UpdatedAt:   now,
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return JobSchedule{}, ErrNotFound
		}
		if errors.Is(err, db.ErrConflict) {
			return JobSchedule{}, fmt.Errorf("%w: schedule named %q already exists", ErrConflict, name)
		}
		return JobSchedule{}, err
	}
	return toJobSchedule(updated), nil
}

// DeleteSchedule removes a recurring schedule by ID.
func (r *Runner) DeleteSchedule(ctx context.Context, id string) error {
	deleted, err := r.repo.DeleteJobSchedule(ctx, id)
	if err != nil {
		return err
	}
	if !deleted {
		return ErrNotFound
	}
	return nil
}

func (r *Runner) dispatchID(runID string) {
	r.lifecycleMu.Lock()
	runCtx := r.runCtx
	r.lifecycleMu.Unlock()

	if runCtx == nil {
		select {
		case r.queue <- runID:
		default:
		}
		return
	}

	select {
	case r.queue <- runID:
	case <-runCtx.Done():
	default:
		// If channel is full, dispatch using the runner's lifecycle context (never a short-lived HTTP request ctx).
		go func() {
			select {
			case r.queue <- runID:
			case <-runCtx.Done():
			}
		}()
	}
}

func (r *Runner) workerLoop(ctx context.Context) {
	defer r.wg.Done()
	for {
		select {
		case <-ctx.Done():
			return
		case runID := <-r.queue:
			r.executeRun(ctx, runID)
		}
	}
}

func (r *Runner) schedulerLoop(ctx context.Context) {
	defer r.wg.Done()
	ticker := time.NewTicker(r.schedulerInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if _, err := r.TickScheduler(ctx, r.nowFunc()); err != nil && ctx.Err() == nil {
				slog.Warn("cron scheduler tick failed", "error", err)
			}
		}
	}
}

func (r *Runner) executeRun(ctx context.Context, runID string) {
	startedAt := r.nowFunc()
	rec, claimed, err := r.repo.MarkJobRunRunning(ctx, runID, startedAt)
	if err != nil || !claimed {
		return
	}

	run := toJobRun(rec)
	r.broker.Publish(StreamEvent{
		Type:  EventStatus,
		RunID: run.ID,
		Run:   &run,
	})
	_ = r.appendLog(ctx, run.ID, LogLevelInfo, fmt.Sprintf("Started %s job run.", run.JobType), nil)

	handler, ok := r.lookupHandler(run.JobType)
	if !ok {
		errMsg := fmt.Sprintf("no handler registered for job type %q", run.JobType)
		r.finishRun(ctx, run.ID, StatusFailed, nil, errMsg)
		return
	}

	rc := &RunContext{
		runner:  r,
		run:     run,
		payload: decodeJSONMap(rec.PayloadJSON),
	}

	var (
		summary map[string]any
		runErr  error
	)
	func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				runErr = fmt.Errorf("job handler panicked: %v", recovered)
			}
		}()
		summary, runErr = handler(ctx, rc)
	}()

	if runErr != nil {
		r.finishRun(ctx, run.ID, StatusFailed, summary, runErr.Error())
		return
	}
	r.finishRun(ctx, run.ID, StatusSucceeded, summary, "")
}

func (r *Runner) finishRun(ctx context.Context, runID, status string, summary map[string]any, errorMessage string) {
	// Use a detached short context if the parent runner context was canceled mid-shutdown.
	dbCtx := ctx
	if dbCtx.Err() != nil {
		var cancel context.CancelFunc
		dbCtx, cancel = context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
	}

	if summary == nil {
		summary = map[string]any{}
	}
	summaryBytes, err := json.Marshal(summary)
	if err != nil {
		summaryBytes = []byte("{}")
	}

	if status == StatusFailed {
		_ = r.appendLog(dbCtx, runID, LogLevelError, fmt.Sprintf("Job failed: %s", errorMessage), nil)
	} else {
		_ = r.appendLog(dbCtx, runID, LogLevelInfo, "Job completed successfully.", summary)
	}

	completed, err := r.repo.CompleteJobRun(dbCtx, runID, status, string(summaryBytes), errorMessage, r.nowFunc())
	if err != nil {
		slog.Warn("failed to persist terminal job status", "run_id", runID, "status", status, "error", err)
		return
	}

	finalRun := toJobRun(completed)
	r.broker.Publish(StreamEvent{
		Type:  EventStatus,
		RunID: finalRun.ID,
		Run:   &finalRun,
	})

	r.handlersMu.RLock()
	callbacks := make([]func(JobRun), len(r.onComplete))
	copy(callbacks, r.onComplete)
	r.handlersMu.RUnlock()
	for _, cb := range callbacks {
		cb(finalRun)
	}
}

func (r *Runner) appendLog(ctx context.Context, runID, level, message string, fields map[string]any) error {
	lvl := strings.ToLower(strings.TrimSpace(level))
	switch lvl {
	case LogLevelDebug, LogLevelInfo, LogLevelWarn, LogLevelError:
	default:
		lvl = LogLevelInfo
	}
	if fields == nil {
		fields = map[string]any{}
	}
	fieldsBytes, err := json.Marshal(fields)
	if err != nil {
		fieldsBytes = []byte("{}")
	}

	saved, err := r.repo.InsertJobLog(ctx, db.JobLogRecord{
		RunID:      runID,
		Level:      lvl,
		Message:    message,
		FieldsJSON: string(fieldsBytes),
		CreatedAt:  r.nowFunc(),
	})
	if err != nil {
		return err
	}

	entry := toJobLogEntry(saved)
	r.broker.Publish(StreamEvent{
		Type:  EventLog,
		RunID: runID,
		Log:   &entry,
	})
	return nil
}

func (r *Runner) updateProgress(ctx context.Context, runID string, completed, total int) error {
	if completed < 0 {
		completed = 0
	}
	if total < 0 {
		total = 0
	}
	updated, err := r.repo.UpdateJobRunProgress(ctx, runID, completed, total, r.nowFunc())
	if err != nil {
		return err
	}
	run := toJobRun(updated)
	r.broker.Publish(StreamEvent{
		Type:  EventProgress,
		RunID: runID,
		Run:   &run,
	})
	return nil
}

func (r *Runner) lookupHandler(jobType string) (HandlerFunc, bool) {
	r.handlersMu.RLock()
	defer r.handlersMu.RUnlock()
	h, ok := r.handlers[jobType]
	return h, ok
}

func toJobRun(rec db.JobRunRecord) JobRun {
	return JobRun{
		ID:                rec.ID,
		JobType:           rec.JobType,
		Status:            rec.Status,
		TargetType:        rec.TargetType,
		TargetID:          rec.TargetID,
		TargetName:        rec.TargetName,
		TriggerSource:     rec.TriggerSource,
		TriggeredByUserID: rec.TriggeredByUserID,
		TriggeredByName:   rec.TriggeredByName,
		ScheduleID:        rec.ScheduleID,
		ScheduleName:      rec.ScheduleName,
		Summary:           decodeJSONMap(rec.SummaryJSON),
		ErrorMessage:      rec.ErrorMessage,
		ProgressCompleted: rec.ProgressCompleted,
		ProgressTotal:     rec.ProgressTotal,
		QueuedAt:          rec.QueuedAt,
		StartedAt:         rec.StartedAt,
		FinishedAt:        rec.FinishedAt,
		CreatedAt:         rec.CreatedAt,
		UpdatedAt:         rec.UpdatedAt,
	}
}

func toJobLogEntry(rec db.JobLogRecord) JobLogEntry {
	fields := decodeJSONMap(rec.FieldsJSON)
	if len(fields) == 0 {
		fields = nil
	}
	return JobLogEntry{
		ID:        rec.ID,
		RunID:     rec.RunID,
		Level:     rec.Level,
		Message:   rec.Message,
		Fields:    fields,
		CreatedAt: rec.CreatedAt,
	}
}

func toJobSchedule(rec db.JobScheduleRecord) JobSchedule {
	return JobSchedule{
		ID:        rec.ID,
		Name:      rec.Name,
		JobType:   rec.JobType,
		TargetKey: rec.TargetKey,
		CronExpr:  rec.CronExpr,
		Payload:   decodeJSONMap(rec.PayloadJSON),
		Enabled:   rec.Enabled,
		LastRunAt: rec.LastRunAt,
		NextRunAt: rec.NextRunAt,
		CreatedAt: rec.CreatedAt,
		UpdatedAt: rec.UpdatedAt,
	}
}

func decodeJSONMap(raw string) map[string]any {
	if strings.TrimSpace(raw) == "" {
		return map[string]any{}
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(raw), &out); err != nil || out == nil {
		return map[string]any{}
	}
	return out
}

func trimOptionalPtr(v *string) *string {
	if v == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*v)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func matchesJobSearch(run JobRun, query string) bool {
	return strings.Contains(strings.ToLower(run.ID), query) ||
		strings.Contains(strings.ToLower(run.JobType), query) ||
		strings.Contains(strings.ToLower(run.TargetName), query) ||
		strings.Contains(strings.ToLower(run.TriggeredByName), query) ||
		strings.Contains(strings.ToLower(run.ScheduleName), query) ||
		strings.Contains(strings.ToLower(run.ErrorMessage), query)
}

func sortJobRuns(items []JobRun, sortBy, sortDir string) {
	// Default sort is newest-first (created_at desc).
	desc := true
	if sortDir != "" {
		desc = strings.EqualFold(sortDir, "desc")
	}
	sort.Slice(items, func(i, j int) bool {
		a, b := items[i], items[j]
		var cmp int
		switch sortBy {
		case "job_type":
			cmp = strings.Compare(strings.ToLower(a.JobType), strings.ToLower(b.JobType))
		case "status":
			cmp = strings.Compare(strings.ToLower(a.Status), strings.ToLower(b.Status))
		case "started_at":
			cmp = compareTimePtr(a.StartedAt, b.StartedAt)
		case "finished_at":
			cmp = compareTimePtr(a.FinishedAt, b.FinishedAt)
		default:
			cmp = a.CreatedAt.Compare(b.CreatedAt)
		}
		if cmp == 0 {
			cmp = a.CreatedAt.Compare(b.CreatedAt)
		}
		if cmp == 0 {
			cmp = strings.Compare(a.ID, b.ID)
		}
		if desc {
			return cmp > 0
		}
		return cmp < 0
	})
}

func compareTimePtr(a, b *time.Time) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return -1
	case b == nil:
		return 1
	default:
		return a.Compare(*b)
	}
}
