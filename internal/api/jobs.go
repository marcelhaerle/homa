package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"

	"homa/internal/auth"
	"homa/internal/checks"
	"homa/internal/jobs"
)

const sseKeepaliveInterval = 25 * time.Second

type listJobsInput struct {
	JobType       string `query:"job_type" doc:"Filter runs by job type"`
	Status        string `query:"status" enum:",queued,running,succeeded,failed,interrupted" doc:"Filter runs by lifecycle status"`
	TriggerSource string `query:"trigger_source" enum:",manual,schedule,auto_sync,system" doc:"Filter runs by trigger source"`
	TargetID      string `query:"target_id" doc:"Filter runs by target or profile ID"`
	Search        string `query:"search" doc:"Case-insensitive search across run ID, type, target, actor, schedule, or error"`
	SortBy        string `query:"sort_by" default:"created_at" enum:"created_at,started_at,finished_at,status,job_type" doc:"Column to sort by"`
	SortDir       string `query:"sort_dir" default:"desc" enum:"asc,desc" doc:"Sort direction"`
	Page          int    `query:"page" default:"1" minimum:"1" doc:"1-indexed page number"`
	PageSize      int    `query:"page_size" default:"25" minimum:"1" maximum:"100" doc:"Items per page"`
}

type listJobsOutput struct {
	Body jobs.JobRunListResult
}

type activeJobsOutput struct {
	Body jobs.ActiveJobsSummary
}

type jobRunIDInput struct {
	ID         string `path:"id" doc:"Job Run ID"`
	AfterLogID int64  `query:"after_log_id" default:"0" minimum:"0" doc:"Optional log sequence ID cursor to fetch only newer log lines"`
}

type jobRunDetailOutput struct {
	Body jobs.JobRunDetail
}

type enqueueJobBody struct {
	JobType      string         `json:"job_type" required:"true" minLength:"1" maxLength:"80" doc:"Registered job type to execute"`
	TargetType   string         `json:"target_type,omitempty" doc:"Optional target entity type"`
	TargetID     *string        `json:"target_id,omitempty" doc:"Optional target entity ID"`
	TargetName   string         `json:"target_name,omitempty" doc:"Human-readable target or profile label"`
	DedupeKey    string         `json:"dedupe_key,omitempty" doc:"Optional deduplication key preventing overlapping runs"`
	AllowOverlap bool           `json:"allow_overlap,omitempty" doc:"Allow queuing even if an active run exists for dedupe_key"`
	Payload      map[string]any `json:"payload,omitempty" doc:"Optional JSON payload passed to the job handler"`
}

type enqueueJobRequest struct {
	Body enqueueJobBody
}

type enqueueJobOutput struct {
	Body jobs.JobRun
}

// ListJobSchedulesResponse wraps all configured recurring cron schedules.
type ListJobSchedulesResponse struct {
	Schedules []jobs.JobSchedule `json:"schedules" doc:"Configured recurring cron schedules"`
}

type listJobSchedulesOutput struct {
	Body ListJobSchedulesResponse
}

type createJobScheduleBody struct {
	Name      string         `json:"name" required:"true" minLength:"1" maxLength:"120" doc:"Unique human-readable schedule name"`
	JobType   string         `json:"job_type" required:"true" minLength:"1" maxLength:"80" doc:"Job type triggered by this schedule"`
	TargetKey string         `json:"target_key" required:"true" minLength:"1" maxLength:"160" doc:"Deduplication key preventing overlapping executions for the same target/profile"`
	CronExpr  string         `json:"cron_expr" required:"true" minLength:"9" maxLength:"120" doc:"Standard 5-field cron expression (minute hour dom month dow)"`
	Payload   map[string]any `json:"payload,omitempty" doc:"Optional JSON payload passed to scheduled job runs"`
	Enabled   *bool          `json:"enabled,omitempty" doc:"Whether schedule evaluation is enabled (defaults to true)"`
}

type createJobScheduleRequest struct {
	Body createJobScheduleBody
}

type updateJobScheduleBody struct {
	Name      *string        `json:"name,omitempty" minLength:"1" maxLength:"120" doc:"Updated schedule name"`
	JobType   *string        `json:"job_type,omitempty" minLength:"1" maxLength:"80" doc:"Updated job type"`
	TargetKey *string        `json:"target_key,omitempty" minLength:"1" maxLength:"160" doc:"Updated deduplication key"`
	CronExpr  *string        `json:"cron_expr,omitempty" minLength:"9" maxLength:"120" doc:"Updated 5-field cron expression"`
	Payload   map[string]any `json:"payload,omitempty" doc:"Updated JSON payload"`
	Enabled   *bool          `json:"enabled,omitempty" doc:"Updated enabled state"`
}

type updateJobScheduleRequest struct {
	ID   string `path:"id" doc:"Schedule ID"`
	Body updateJobScheduleBody
}

type jobScheduleIDInput struct {
	ID string `path:"id" doc:"Schedule ID"`
}

type jobScheduleOutput struct {
	Body jobs.JobSchedule
}

func registerJobRoutes(router chi.Router, humaAPI huma.API, authSvc *auth.Service, runner *jobs.Runner, checksSvc *checks.Service) {
	if runner == nil {
		return
	}

	huma.Register(humaAPI, huma.Operation{
		OperationID: "list-jobs",
		Method:      http.MethodGet,
		Path:        "/api/v1/jobs",
		Summary:     "List job runs",
		Description: "Returns paginated, filtered, sorted background job audit history.",
		Tags:        []string{"Jobs"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(ctx context.Context, input *listJobsInput) (*listJobsOutput, error) {
		res, err := runner.ListRuns(ctx, jobs.ListRunsInput{
			JobType:       input.JobType,
			Status:        input.Status,
			TriggerSource: input.TriggerSource,
			TargetID:      input.TargetID,
			Search:        input.Search,
			SortBy:        input.SortBy,
			SortDir:       input.SortDir,
			Page:          input.Page,
			PageSize:      input.PageSize,
		})
		if err != nil {
			return nil, mapJobsError(err)
		}
		return &listJobsOutput{Body: res}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "get-active-jobs-summary",
		Method:      http.MethodGet,
		Path:        "/api/v1/jobs/active",
		Summary:     "Get active jobs summary",
		Description: "Returns counts and summaries of currently queued and running background jobs.",
		Tags:        []string{"Jobs"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(ctx context.Context, _ *struct{}) (*activeJobsOutput, error) {
		summary, err := runner.ActiveSummary(ctx)
		if err != nil {
			return nil, mapJobsError(err)
		}
		return &activeJobsOutput{Body: summary}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID:   "enqueue-job",
		Method:        http.MethodPost,
		Path:          "/api/v1/jobs",
		Summary:       "Enqueue a background job",
		Description:   "Persists a queued job run attributed to the current operator and dispatches it to the in-process worker pool.",
		Tags:          []string{"Jobs"},
		DefaultStatus: http.StatusAccepted,
		Security:      protectedSecurity(auth.ScopeAutomation),
		Middlewares:   huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeAutomation)},
	}, func(ctx context.Context, input *enqueueJobRequest) (*enqueueJobOutput, error) {
		var userID *string
		actorName := ""
		if principal, ok := PrincipalFromContext(ctx); ok {
			uid := principal.User.ID
			userID = &uid
			actorName = principal.User.DisplayName
			if actorName == "" {
				actorName = principal.User.Email
			}
		}

		run, err := runner.Enqueue(ctx, jobs.EnqueueInput{
			JobType:           input.Body.JobType,
			TargetType:        input.Body.TargetType,
			TargetID:          input.Body.TargetID,
			TargetName:        input.Body.TargetName,
			DedupeKey:         input.Body.DedupeKey,
			AllowOverlap:      input.Body.AllowOverlap,
			TriggerSource:     jobs.TriggerManual,
			TriggeredByUserID: userID,
			TriggeredByName:   actorName,
			Payload:           input.Body.Payload,
		})
		if err != nil {
			return nil, mapJobsError(err)
		}
		return &enqueueJobOutput{Body: run}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "list-job-schedules",
		Method:      http.MethodGet,
		Path:        "/api/v1/jobs/schedules",
		Summary:     "List recurring job schedules",
		Description: "Returns all SQLite-backed cron schedules evaluated by the in-process scheduler.",
		Tags:        []string{"Jobs"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(ctx context.Context, _ *struct{}) (*listJobSchedulesOutput, error) {
		schedules, err := runner.ListSchedules(ctx)
		if err != nil {
			return nil, mapJobsError(err)
		}
		out := &listJobSchedulesOutput{}
		out.Body.Schedules = schedules
		return out, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID:   "create-job-schedule",
		Method:        http.MethodPost,
		Path:          "/api/v1/jobs/schedules",
		Summary:       "Create recurring job schedule",
		Description:   "Creates a SQLite-backed 5-field cron schedule with overlap protection by target_key.",
		Tags:          []string{"Jobs"},
		DefaultStatus: http.StatusCreated,
		Security:      protectedSecurity(auth.ScopeAutomation),
		Middlewares:   huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeAutomation)},
	}, func(ctx context.Context, input *createJobScheduleRequest) (*jobScheduleOutput, error) {
		sched, err := runner.CreateSchedule(ctx, jobs.CreateScheduleInput{
			Name:      input.Body.Name,
			JobType:   input.Body.JobType,
			TargetKey: input.Body.TargetKey,
			CronExpr:  input.Body.CronExpr,
			Payload:   input.Body.Payload,
			Enabled:   input.Body.Enabled,
		})
		if err != nil {
			return nil, mapJobsError(err)
		}
		return &jobScheduleOutput{Body: sched}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "update-job-schedule",
		Method:      http.MethodPatch,
		Path:        "/api/v1/jobs/schedules/{id}",
		Summary:     "Update recurring job schedule",
		Description: "Updates cron expression, enabled state, target key, or payload for a schedule.",
		Tags:        []string{"Jobs"},
		Security:    protectedSecurity(auth.ScopeAutomation),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeAutomation)},
	}, func(ctx context.Context, input *updateJobScheduleRequest) (*jobScheduleOutput, error) {
		sched, err := runner.UpdateSchedule(ctx, input.ID, jobs.UpdateScheduleInput{
			Name:       input.Body.Name,
			JobType:    input.Body.JobType,
			TargetKey:  input.Body.TargetKey,
			CronExpr:   input.Body.CronExpr,
			Payload:    input.Body.Payload,
			SetPayload: input.Body.Payload != nil,
			Enabled:    input.Body.Enabled,
		})
		if err != nil {
			return nil, mapJobsError(err)
		}
		return &jobScheduleOutput{Body: sched}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID:   "delete-job-schedule",
		Method:        http.MethodDelete,
		Path:          "/api/v1/jobs/schedules/{id}",
		Summary:       "Delete recurring job schedule",
		Description:   "Permanently removes a recurring cron schedule.",
		Tags:          []string{"Jobs"},
		DefaultStatus: http.StatusNoContent,
		Security:      protectedSecurity(auth.ScopeAutomation),
		Middlewares:   huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeAutomation)},
	}, func(ctx context.Context, input *jobScheduleIDInput) (*struct{}, error) {
		if err := runner.DeleteSchedule(ctx, input.ID); err != nil {
			return nil, mapJobsError(err)
		}
		return nil, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "get-job",
		Method:      http.MethodGet,
		Path:        "/api/v1/jobs/{id}",
		Summary:     "Get job run detail and logs",
		Description: "Returns job run audit metadata along with persisted structured log lines.",
		Tags:        []string{"Jobs"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(ctx context.Context, input *jobRunIDInput) (*jobRunDetailOutput, error) {
		detail, err := runner.GetRunDetail(ctx, input.ID, input.AfterLogID)
		if err != nil {
			return nil, mapJobsError(err)
		}
		return &jobRunDetailOutput{Body: detail}, nil
	})

	// Authenticated Server-Sent Events (SSE) endpoints mounted directly on Chi.
	router.Get("/api/v1/jobs/events", handleGlobalJobsSSE(authSvc, runner, checksSvc))
	router.Get("/api/v1/jobs/{id}/events", handleJobRunSSE(authSvc, runner))
}

func handleGlobalJobsSSE(authSvc *auth.Service, runner *jobs.Runner, checksSvc *checks.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, status, msg := authenticateHTTPRequest(r.Context(), authSvc, r, auth.ScopeRead); status != http.StatusOK {
			writeSSEAuthError(w, status, msg)
			return
		}

		flusher, ok := prepareSSEHeaders(w)
		if !ok {
			http.Error(w, "streaming unsupported", http.StatusInternalServerError)
			return
		}

		events, unsubscribe := runner.Broker().SubscribeAll()
		defer unsubscribe()

		var checkEvents <-chan checks.HealthChangeEvent
		if checksSvc != nil {
			ch, unsubChecks := checksSvc.SubscribeHealthChanges()
			defer unsubChecks()
			checkEvents = ch
		}

		if summary, err := runner.ActiveSummary(r.Context()); err == nil {
			writeSSEFrame(w, flusher, "active", "", summary)
		}

		keepalive := time.NewTicker(sseKeepaliveInterval)
		defer keepalive.Stop()

		for {
			select {
			case <-r.Context().Done():
				return
			case <-runner.Broker().Done():
				return
			case <-keepalive.C:
				_, _ = fmt.Fprint(w, ": keepalive\n\n")
				flusher.Flush()
			case ev := <-events:
				if ev.Run != nil {
					writeSSEFrame(w, flusher, string(ev.Type), "", ev.Run)
				}
			case ev := <-checkEvents:
				writeSSEFrame(w, flusher, "check_health", "", ev)
			}
		}
	}
}

func handleJobRunSSE(authSvc *auth.Service, runner *jobs.Runner) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, status, msg := authenticateHTTPRequest(r.Context(), authSvc, r, auth.ScopeRead); status != http.StatusOK {
			writeSSEAuthError(w, status, msg)
			return
		}

		runID := strings.TrimSpace(chi.URLParam(r, "id"))
		afterLogID := parseLastEventLogID(r)

		// Subscribe BEFORE reading stored logs so no live lines emitted between replay and subscribe are missed.
		events, unsubscribe := runner.Broker().SubscribeRun(runID)
		defer unsubscribe()

		detail, err := runner.GetRunDetail(r.Context(), runID, afterLogID)
		if err != nil {
			if errors.Is(err, jobs.ErrNotFound) {
				writeJSONError(w, http.StatusNotFound, "Not Found", err.Error())
				return
			}
			writeJSONError(w, http.StatusInternalServerError, "Internal Server Error", "failed to load job run")
			return
		}

		flusher, ok := prepareSSEHeaders(w)
		if !ok {
			http.Error(w, "streaming unsupported", http.StatusInternalServerError)
			return
		}

		writeSSEFrame(w, flusher, string(jobs.EventSnapshot), "", detail.Run)
		lastRunUpdatedAt := detail.Run.UpdatedAt

		lastSentLogID := afterLogID
		for _, entry := range detail.Logs {
			writeSSEFrame(w, flusher, string(jobs.EventLog), strconv.FormatInt(entry.ID, 10), entry)
			if entry.ID > lastSentLogID {
				lastSentLogID = entry.ID
			}
		}

		keepalive := time.NewTicker(sseKeepaliveInterval)
		defer keepalive.Stop()

		for {
			select {
			case <-r.Context().Done():
				return
			case <-runner.Broker().Done():
				return
			case <-keepalive.C:
				_, _ = fmt.Fprint(w, ": keepalive\n\n")
				flusher.Flush()
			case ev := <-events:
				switch ev.Type {
				case jobs.EventLog:
					if ev.Log != nil && ev.Log.ID > lastSentLogID {
						writeSSEFrame(w, flusher, string(jobs.EventLog), strconv.FormatInt(ev.Log.ID, 10), ev.Log)
						lastSentLogID = ev.Log.ID
					}
				case jobs.EventProgress, jobs.EventStatus:
					if ev.Run != nil && !ev.Run.UpdatedAt.Before(lastRunUpdatedAt) {
						lastRunUpdatedAt = ev.Run.UpdatedAt
						writeSSEFrame(w, flusher, string(ev.Type), "", ev.Run)
					}
				}
			}
		}
	}
}

func prepareSSEHeaders(w http.ResponseWriter) (http.Flusher, bool) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		return nil, false
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()
	return flusher, true
}

func writeSSEFrame(w http.ResponseWriter, flusher http.Flusher, eventName, eventID string, payload any) {
	data, err := json.Marshal(payload)
	if err != nil {
		return
	}
	if eventID != "" {
		_, _ = fmt.Fprintf(w, "id: %s\n", eventID)
	}
	_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", eventName, data)
	flusher.Flush()
}

func parseLastEventLogID(r *http.Request) int64 {
	raw := strings.TrimSpace(r.Header.Get("Last-Event-ID"))
	if raw == "" {
		raw = strings.TrimSpace(r.URL.Query().Get("after_log_id"))
	}
	if raw == "" {
		return 0
	}
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || v < 0 {
		return 0
	}
	return v
}

func writeSSEAuthError(w http.ResponseWriter, status int, msg string) {
	if status == http.StatusUnauthorized {
		w.Header().Set("WWW-Authenticate", `Bearer realm="Homa"`)
	}
	writeJSONError(w, status, http.StatusText(status), msg)
}

func writeJSONError(w http.ResponseWriter, status int, title, detail string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"status": status,
		"title":  title,
		"detail": detail,
	})
}

func mapJobsError(err error) error {
	switch {
	case errors.Is(err, jobs.ErrNotFound):
		return huma.Error404NotFound(err.Error())
	case errors.Is(err, jobs.ErrConflict), errors.Is(err, jobs.ErrOverlap):
		return huma.Error409Conflict(err.Error())
	case errors.Is(err, jobs.ErrValidation):
		return huma.Error422UnprocessableEntity(err.Error())
	default:
		return huma.Error500InternalServerError("job operation failed", err)
	}
}
