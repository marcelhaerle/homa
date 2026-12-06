package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"homa/internal/auth"
	"homa/internal/checks"
)

type listChecksInput struct {
	Search     string `query:"search" doc:"Case-insensitive substring search by Check name, target, or notes"`
	Type       string `query:"type" enum:",http,tcp,dns,icmp,tls" doc:"Filter by Check type"`
	Health     string `query:"health" enum:",unknown,healthy,unhealthy,paused" doc:"Filter by derived Health state"`
	EntityType string `query:"entity_type" doc:"Filter by linked Entity type"`
	EntityID   string `query:"entity_id" doc:"Filter by linked Entity ID"`
	SortBy     string `query:"sort_by" default:"name" enum:"name,type,health,interval_seconds,last_run_at,updated_at" doc:"Column to sort by"`
	SortDir    string `query:"sort_dir" default:"asc" enum:"asc,desc" doc:"Sort direction"`
	Page       int    `query:"page" default:"1" minimum:"1" doc:"1-indexed page number"`
	PageSize   int    `query:"page_size" default:"25" minimum:"1" maximum:"100" doc:"Items per page"`
}

type listChecksOutput struct {
	Body checks.CheckListResult
}

type createCheckBody struct {
	Name                    string                `json:"name" required:"true" minLength:"1" maxLength:"120" doc:"Human-readable Check name"`
	Type                    string                `json:"type" required:"true" doc:"Check probe type (http, tcp, dns, icmp, or tls)"`
	Target                  string                `json:"target" required:"true" minLength:"1" maxLength:"2048" doc:"Probe target (URL for http, host:port for tcp/tls, DNS name for dns, host/IP for icmp)"`
	HTTPMethod              string                `json:"http_method,omitempty" doc:"HTTP request method (for http Checks; defaults to GET)"`
	VerifyTLS               *bool                 `json:"verify_tls,omitempty" doc:"Whether to verify TLS certificates for https:// targets (for http Checks; defaults to true)"`
	HTTPAuth                *checks.HTTPAuthInput `json:"http_auth,omitempty" doc:"Optional write-only encrypted HTTP credentials (Authorization header, Basic Auth, custom headers)"`
	DNSRecordType           string                `json:"dns_record_type,omitempty" doc:"DNS record type to query (for dns Checks; defaults to A)"`
	DNSResolver             string                `json:"dns_resolver,omitempty" doc:"Optional DNS resolver address (host or host:port) for dns Checks"`
	IntervalSeconds         *int                  `json:"interval_seconds,omitempty" doc:"Execution interval in seconds (minimum 10, defaults to 60)"`
	TimeoutSeconds          *int                  `json:"timeout_seconds,omitempty" doc:"Per-run timeout in seconds (defaults to 10)"`
	Conditions              []checks.Condition    `json:"conditions,omitempty" doc:"Typed Conditions that must all pass (AND); defaults to a sensible Condition for the Check type"`
	FailureThreshold        *int                  `json:"failure_threshold,omitempty" doc:"Consecutive failures required to flip Health to unhealthy (defaults to 3)"`
	SuccessThreshold        *int                  `json:"success_threshold,omitempty" doc:"Consecutive successes required to flip Health back to healthy (defaults to 2)"`
	ReminderIntervalSeconds *int                  `json:"reminder_interval_seconds,omitempty" doc:"Optional repeat interval in seconds for check.unhealthy reminders while Unhealthy (0 = off)"`
	Enabled                 *bool                 `json:"enabled,omitempty" doc:"Whether the runner executes this Check (defaults to true)"`
	SnoozeUntil             *time.Time            `json:"snooze_until,omitempty" doc:"Optional UTC timestamp until which this Check is snoozed"`
	EntityType              string                `json:"entity_type,omitempty" doc:"Optional linked Entity type"`
	EntityID                string                `json:"entity_id,omitempty" doc:"Optional linked Entity ID"`
	Notes                   string                `json:"notes,omitempty" doc:"Markdown documentation Notes"`
}

type createCheckRequest struct {
	Body createCheckBody
}

type updateCheckBody struct {
	Name                    *string               `json:"name,omitempty" minLength:"1" maxLength:"120" doc:"Updated Check name"`
	Type                    *string               `json:"type,omitempty" doc:"Updated Check probe type (http, tcp, dns, icmp, or tls)"`
	Target                  *string               `json:"target,omitempty" minLength:"1" maxLength:"2048" doc:"Updated probe target"`
	HTTPMethod              *string               `json:"http_method,omitempty" doc:"Updated HTTP request method"`
	VerifyTLS               *bool                 `json:"verify_tls,omitempty" doc:"Updated TLS certificate verification flag for https:// targets (for http Checks)"`
	HTTPAuth                *checks.HTTPAuthInput `json:"http_auth,omitempty" doc:"Optional write-only encrypted HTTP credentials update (omitted or blank fields keep stored values)"`
	DNSRecordType           *string               `json:"dns_record_type,omitempty" doc:"Updated DNS record type (for dns Checks)"`
	DNSResolver             *string               `json:"dns_resolver,omitempty" doc:"Updated DNS resolver address (for dns Checks; empty string uses system resolver)"`
	IntervalSeconds         *int                  `json:"interval_seconds,omitempty" doc:"Updated execution interval in seconds (minimum 10)"`
	TimeoutSeconds          *int                  `json:"timeout_seconds,omitempty" doc:"Updated per-run timeout in seconds"`
	Conditions              *[]checks.Condition   `json:"conditions,omitempty" doc:"Complete replacement list of Conditions"`
	FailureThreshold        *int                  `json:"failure_threshold,omitempty" doc:"Updated consecutive failure threshold"`
	SuccessThreshold        *int                  `json:"success_threshold,omitempty" doc:"Updated consecutive success threshold"`
	ReminderIntervalSeconds *int                  `json:"reminder_interval_seconds,omitempty" doc:"Updated repeat interval in seconds for check.unhealthy reminders while Unhealthy (0 = off)"`
	Enabled                 *bool                 `json:"enabled,omitempty" doc:"Updated enabled flag"`
	SnoozeUntil             *time.Time            `json:"snooze_until,omitempty" doc:"Set or extend snooze-until UTC timestamp (must be in the future)"`
	ClearSnooze             bool                  `json:"clear_snooze,omitempty" doc:"Set true to clear an active snooze immediately"`
	EntityType              *string               `json:"entity_type,omitempty" doc:"Updated linked Entity type"`
	EntityID                *string               `json:"entity_id,omitempty" doc:"Updated linked Entity ID"`
	ClearOrphaned           bool                  `json:"clear_orphaned,omitempty" doc:"Set true to clear the orphaned flag after acknowledging a deleted linked Entity"`
	Notes                   *string               `json:"notes,omitempty" doc:"Updated Markdown documentation Notes"`
}

type updateCheckRequest struct {
	ID   string `path:"id" doc:"Check ID"`
	Body updateCheckBody
}

type checkIDInput struct {
	ID string `path:"id" doc:"Check ID"`
}

type checkOutput struct {
	Body checks.Check
}

type runCheckOutput struct {
	Body checks.RunCheckOutput
}

type listCheckResultsInput struct {
	ID     string `path:"id" doc:"Check ID"`
	Limit  int    `query:"limit" default:"50" minimum:"1" maximum:"200" doc:"Maximum Check Results to return"`
	Offset int    `query:"offset" default:"0" minimum:"0" doc:"Offset for pagination"`
}

type listCheckResultsOutput struct {
	Body checks.CheckResultListResult
}

type getCheckHistoryInput struct {
	ID    string `path:"id" doc:"Check ID"`
	Limit int    `query:"limit" default:"50" minimum:"1" maximum:"200" doc:"Maximum transitions and gaps to return"`
}

type getCheckHistoryOutput struct {
	Body checks.CheckHistoryResult
}

type bulkEntityChecksPauseBody struct {
	Action      string     `json:"action" required:"true" enum:"pause,snooze,resume" doc:"Bulk action to apply to all Checks of this Entity (pause, snooze, or resume)"`
	SnoozeUntil *time.Time `json:"snooze_until,omitempty" doc:"Required when action is snooze; UTC timestamp until which Checks are snoozed"`
}

type bulkEntityChecksPauseRequest struct {
	EntityType string `path:"entity_type" doc:"Linked Entity type (node, service, dns_record, proxy_route, etc.)"`
	EntityID   string `path:"entity_id" doc:"Linked Entity identifier"`
	Body       bulkEntityChecksPauseBody
}

type bulkEntityChecksPauseOutput struct {
	Body checks.BulkEntityChecksPauseResult
}

type listCheckSuggestionsInput struct {
	EntityType string `query:"entity_type" doc:"Optional Entity type filter (node, service, dns_record, proxy_route, etc.)"`
	EntityID   string `query:"entity_id" doc:"Optional Entity ID filter (requires entity_type)"`
	Ignored    bool   `query:"ignored" default:"false" doc:"When true, list only Ignored Suggestions; when false (default), list active Suggestions"`
}

type listCheckSuggestionsOutput struct {
	Body checks.CheckSuggestionListResult
}

type suggestionKeyBody struct {
	EntityType    string `json:"entity_type" required:"true" minLength:"1" doc:"Entity type (node, service, dns_record, proxy_route)"`
	EntityID      string `json:"entity_id" required:"true" minLength:"1" doc:"Entity identifier"`
	Type          string `json:"type" required:"true" minLength:"1" doc:"Suggested Check type (http, tcp, dns, icmp, or tls)"`
	Target        string `json:"target" required:"true" minLength:"1" maxLength:"2048" doc:"Suggested Check target"`
	DNSRecordType string `json:"dns_record_type,omitempty" doc:"Suggested DNS record type (for dns Checks; empty when not applicable)"`
}

type suggestionKeyRequest struct {
	Body suggestionKeyBody
}

func (b suggestionKeyBody) toInput() checks.SuggestionKeyInput {
	return checks.SuggestionKeyInput{
		EntityType:    b.EntityType,
		EntityID:      b.EntityID,
		Type:          b.Type,
		Target:        b.Target,
		DNSRecordType: b.DNSRecordType,
	}
}

type getEntityHealthInput struct {
	EntityType string `path:"entity_type" doc:"Entity type (node, service, dns_record, proxy_route, etc.)"`
	EntityID   string `path:"entity_id" doc:"Entity identifier"`
}

type getEntityHealthOutput struct {
	Body checks.EntityHealthSummary
}

type checkRetentionOutput struct {
	Body checks.RetentionSettings
}

type updateCheckRetentionBody struct {
	RawRetentionHours   *int  `json:"raw_retention_hours,omitempty" doc:"Number of hours to keep raw Check Results (default 48)"`
	RollupRetentionDays *int  `json:"rollup_retention_days,omitempty" doc:"Number of days to keep hourly rollups (default 90)"`
	RollupsEnabled      *bool `json:"rollups_enabled,omitempty" doc:"Whether raw Check Results are rolled up into hourly aggregates (default true)"`
}

type updateCheckRetentionRequest struct {
	Body updateCheckRetentionBody
}

type runCheckRetentionOutput struct {
	Body checks.RetentionRunResult
}

type getCheckMetricsInput struct {
	ID     string `path:"id" doc:"Check ID"`
	Window string `query:"window" default:"24h" enum:"24h,7d,30d" doc:"Latency series window (24h, 7d, or 30d)"`
}

type getCheckMetricsOutput struct {
	Body checks.CheckMetrics
}

func registerCheckRoutes(humaAPI huma.API, authSvc *auth.Service, checkSvc *checks.Service) {
	huma.Register(humaAPI, huma.Operation{
		OperationID: "list-checks",
		Method:      http.MethodGet,
		Path:        "/api/v1/checks",
		Summary:     "List Checks",
		Description: "Returns a filtered, sorted, paginated list of monitoring Checks with their current Health and last result summary.",
		Tags:        []string{"Checks"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(ctx context.Context, input *listChecksInput) (*listChecksOutput, error) {
		res, err := checkSvc.ListChecks(ctx, checks.ListChecksInput{
			Search:     input.Search,
			Type:       input.Type,
			Health:     input.Health,
			EntityType: input.EntityType,
			EntityID:   input.EntityID,
			SortBy:     input.SortBy,
			SortDir:    input.SortDir,
			Page:       input.Page,
			PageSize:   input.PageSize,
		})
		if err != nil {
			return nil, mapCheckError(err)
		}
		return &listChecksOutput{Body: res}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID:   "create-check",
		Method:        http.MethodPost,
		Path:          "/api/v1/checks",
		Summary:       "Create Check",
		Description:   "Creates a new HTTP(S), TCP, DNS, ICMP, or TLS-certificate monitoring Check Entity with typed Conditions and schedules it on the built-in runner.",
		Tags:          []string{"Checks"},
		DefaultStatus: http.StatusCreated,
		Security:      protectedSecurity(auth.ScopeWrite),
		Middlewares:   huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeWrite)},
	}, func(ctx context.Context, input *createCheckRequest) (*checkOutput, error) {
		in := checks.CreateCheckInput{
			Name:          input.Body.Name,
			Type:          input.Body.Type,
			Target:        input.Body.Target,
			HTTPMethod:    input.Body.HTTPMethod,
			VerifyTLS:     input.Body.VerifyTLS,
			HTTPAuth:      input.Body.HTTPAuth,
			DNSRecordType: input.Body.DNSRecordType,
			DNSResolver:   input.Body.DNSResolver,
			Conditions:    input.Body.Conditions,
			Enabled:       input.Body.Enabled,
			SnoozeUntil:   input.Body.SnoozeUntil,
			EntityType:    input.Body.EntityType,
			EntityID:      input.Body.EntityID,
			Notes:         input.Body.Notes,
		}
		if input.Body.IntervalSeconds != nil {
			if *input.Body.IntervalSeconds <= 0 {
				return nil, huma.Error422UnprocessableEntity("interval_seconds must be at least 10 seconds")
			}
			in.IntervalSeconds = *input.Body.IntervalSeconds
		}
		if input.Body.TimeoutSeconds != nil {
			if *input.Body.TimeoutSeconds <= 0 {
				return nil, huma.Error422UnprocessableEntity("timeout_seconds must be at least 1 second")
			}
			in.TimeoutSeconds = *input.Body.TimeoutSeconds
		}
		if input.Body.FailureThreshold != nil {
			if *input.Body.FailureThreshold <= 0 {
				return nil, huma.Error422UnprocessableEntity("failure_threshold must be at least 1")
			}
			in.FailureThreshold = *input.Body.FailureThreshold
		}
		if input.Body.SuccessThreshold != nil {
			if *input.Body.SuccessThreshold <= 0 {
				return nil, huma.Error422UnprocessableEntity("success_threshold must be at least 1")
			}
			in.SuccessThreshold = *input.Body.SuccessThreshold
		}
		if input.Body.ReminderIntervalSeconds != nil {
			in.ReminderIntervalSeconds = *input.Body.ReminderIntervalSeconds
		}

		chk, err := checkSvc.CreateCheck(ctx, in)
		if err != nil {
			return nil, mapCheckError(err)
		}
		return &checkOutput{Body: chk}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "get-check",
		Method:      http.MethodGet,
		Path:        "/api/v1/checks/{id}",
		Summary:     "Get Check detail",
		Description: "Returns full configuration, Conditions, derived Health, consecutive counters, last result summary, and Notes for a Check.",
		Tags:        []string{"Checks"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(ctx context.Context, input *checkIDInput) (*checkOutput, error) {
		chk, err := checkSvc.GetCheck(ctx, input.ID)
		if err != nil {
			return nil, mapCheckError(err)
		}
		return &checkOutput{Body: chk}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "update-check",
		Method:      http.MethodPatch,
		Path:        "/api/v1/checks/{id}",
		Summary:     "Update Check",
		Description: "Updates a Check's configuration, Conditions, thresholds, enabled flag, or Markdown Notes.",
		Tags:        []string{"Checks"},
		Security:    protectedSecurity(auth.ScopeWrite),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeWrite)},
	}, func(ctx context.Context, input *updateCheckRequest) (*checkOutput, error) {
		chk, err := checkSvc.UpdateCheck(ctx, input.ID, checks.UpdateCheckInput{
			Name:                    input.Body.Name,
			Type:                    input.Body.Type,
			Target:                  input.Body.Target,
			HTTPMethod:              input.Body.HTTPMethod,
			VerifyTLS:               input.Body.VerifyTLS,
			HTTPAuth:                input.Body.HTTPAuth,
			DNSRecordType:           input.Body.DNSRecordType,
			DNSResolver:             input.Body.DNSResolver,
			IntervalSeconds:         input.Body.IntervalSeconds,
			TimeoutSeconds:          input.Body.TimeoutSeconds,
			Conditions:              input.Body.Conditions,
			FailureThreshold:        input.Body.FailureThreshold,
			SuccessThreshold:        input.Body.SuccessThreshold,
			ReminderIntervalSeconds: input.Body.ReminderIntervalSeconds,
			Enabled:                 input.Body.Enabled,
			SnoozeUntil:             input.Body.SnoozeUntil,
			ClearSnooze:             input.Body.ClearSnooze,
			EntityType:              input.Body.EntityType,
			EntityID:                input.Body.EntityID,
			ClearOrphaned:           input.Body.ClearOrphaned,
			Notes:                   input.Body.Notes,
		})
		if err != nil {
			return nil, mapCheckError(err)
		}
		return &checkOutput{Body: chk}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID:   "delete-check",
		Method:        http.MethodDelete,
		Path:          "/api/v1/checks/{id}",
		Summary:       "Delete Check",
		Description:   "Stops the Check's runner loop and deletes the Check and its recorded results and history.",
		Tags:          []string{"Checks"},
		DefaultStatus: http.StatusNoContent,
		Security:      protectedSecurity(auth.ScopeWrite),
		Middlewares:   huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeWrite)},
	}, func(ctx context.Context, input *checkIDInput) (*struct{}, error) {
		if err := checkSvc.DeleteCheck(ctx, input.ID); err != nil {
			return nil, mapCheckError(err)
		}
		return nil, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "run-check-now",
		Method:      http.MethodPost,
		Path:        "/api/v1/checks/{id}/run",
		Summary:     "Run Check now",
		Description: "Executes the Check immediately without overlapping any in-flight run, records the Check Result, and updates Health.",
		Tags:        []string{"Checks"},
		Security:    protectedSecurity(auth.ScopeWrite),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeWrite)},
	}, func(ctx context.Context, input *checkIDInput) (*runCheckOutput, error) {
		out, err := checkSvc.RunNow(ctx, input.ID)
		if err != nil {
			return nil, mapCheckError(err)
		}
		return &runCheckOutput{Body: out}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "list-check-results",
		Method:      http.MethodGet,
		Path:        "/api/v1/checks/{id}/results",
		Summary:     "List Check Results",
		Description: "Returns recent Check Results for a Check, newest first.",
		Tags:        []string{"Checks"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(ctx context.Context, input *listCheckResultsInput) (*listCheckResultsOutput, error) {
		res, err := checkSvc.ListResults(ctx, input.ID, input.Limit, input.Offset)
		if err != nil {
			return nil, mapCheckError(err)
		}
		return &listCheckResultsOutput{Body: res}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "get-check-history",
		Method:      http.MethodGet,
		Path:        "/api/v1/checks/{id}/history",
		Summary:     "Get Check state history",
		Description: "Returns persisted Health state transitions and no-data gaps (such as Homa downtime or paused periods) for a Check.",
		Tags:        []string{"Checks"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(ctx context.Context, input *getCheckHistoryInput) (*getCheckHistoryOutput, error) {
		res, err := checkSvc.GetHistory(ctx, input.ID, input.Limit)
		if err != nil {
			return nil, mapCheckError(err)
		}
		return &getCheckHistoryOutput{Body: res}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "get-check-metrics",
		Method:      http.MethodGet,
		Path:        "/api/v1/checks/{id}/metrics",
		Summary:     "Get Check uptime and latency metrics",
		Description: "Returns 24h, 7d, and 30d uptime percentages (combining raw results and hourly rollups while excluding gap periods) and response-time sparkline points.",
		Tags:        []string{"Checks"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(ctx context.Context, input *getCheckMetricsInput) (*getCheckMetricsOutput, error) {
		res, err := checkSvc.GetCheckMetrics(ctx, input.ID, input.Window)
		if err != nil {
			return nil, mapCheckError(err)
		}
		return &getCheckMetricsOutput{Body: res}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "bulk-pause-entity-checks",
		Method:      http.MethodPost,
		Path:        "/api/v1/entities/{entity_type}/{entity_id}/checks/pause",
		Summary:     "Bulk pause, snooze, or resume Entity Checks",
		Description: "Pauses, snoozes until a future time, or resumes all Checks linked to an Entity in a single action.",
		Tags:        []string{"Checks"},
		Security:    protectedSecurity(auth.ScopeWrite),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeWrite)},
	}, func(ctx context.Context, input *bulkEntityChecksPauseRequest) (*bulkEntityChecksPauseOutput, error) {
		res, err := checkSvc.BulkEntityChecksPause(ctx, checks.BulkEntityChecksPauseInput{
			EntityType:  input.EntityType,
			EntityID:    input.EntityID,
			Action:      checks.BulkPauseAction(input.Body.Action),
			SnoozeUntil: input.Body.SnoozeUntil,
		})
		if err != nil {
			return nil, mapCheckError(err)
		}
		return &bulkEntityChecksPauseOutput{Body: res}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "list-check-suggestions",
		Method:      http.MethodGet,
		Path:        "/api/v1/checks/suggestions",
		Summary:     "List suggested Checks",
		Description: "Computes on-demand suggested Checks across the inventory (or for one Entity), omitting suggestions already covered by an existing Check. Pass ignored=true to list Ignored Suggestions instead of active Suggestions.",
		Tags:        []string{"Checks"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(ctx context.Context, input *listCheckSuggestionsInput) (*listCheckSuggestionsOutput, error) {
		res, err := checkSvc.ListSuggestions(ctx, input.EntityType, input.EntityID, input.Ignored)
		if err != nil {
			return nil, mapCheckError(err)
		}
		return &listCheckSuggestionsOutput{Body: res}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID:   "ignore-check-suggestion",
		Method:        http.MethodPost,
		Path:          "/api/v1/checks/suggestions/ignore",
		Summary:       "Ignore a Suggestion",
		Description:   "Marks a Suggestion as ignored so it is hidden from active Suggestion lists and Entity Health summaries until restored. Idempotent.",
		Tags:          []string{"Checks"},
		DefaultStatus: http.StatusNoContent,
		Security:      protectedSecurity(auth.ScopeWrite),
		Middlewares:   huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeWrite)},
	}, func(ctx context.Context, input *suggestionKeyRequest) (*struct{}, error) {
		if err := checkSvc.IgnoreSuggestion(ctx, input.Body.toInput()); err != nil {
			return nil, mapCheckError(err)
		}
		return nil, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID:   "restore-check-suggestion",
		Method:        http.MethodDelete,
		Path:          "/api/v1/checks/suggestions/ignore",
		Summary:       "Restore an Ignored Suggestion",
		Description:   "Restores an Ignored Suggestion so it reappears in active Suggestion lists (unless already covered by a Check). Idempotent.",
		Tags:          []string{"Checks"},
		DefaultStatus: http.StatusNoContent,
		Security:      protectedSecurity(auth.ScopeWrite),
		Middlewares:   huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeWrite)},
	}, func(ctx context.Context, input *suggestionKeyRequest) (*struct{}, error) {
		if err := checkSvc.RestoreSuggestion(ctx, input.Body.toInput()); err != nil {
			return nil, mapCheckError(err)
		}
		return nil, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "get-entity-health",
		Method:      http.MethodGet,
		Path:        "/api/v1/entities/{entity_type}/{entity_id}/health",
		Summary:     "Get Entity Health and linked Checks",
		Description: "Returns derived Health (worst of enabled linked Checks, non-cascading), linked Checks with drift hints, and on-demand suggested Checks for an Entity.",
		Tags:        []string{"Checks"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(ctx context.Context, input *getEntityHealthInput) (*getEntityHealthOutput, error) {
		res, err := checkSvc.GetEntityHealth(ctx, input.EntityType, input.EntityID)
		if err != nil {
			return nil, mapCheckError(err)
		}
		return &getEntityHealthOutput{Body: res}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "get-check-retention",
		Method:      http.MethodGet,
		Path:        "/api/v1/checks/retention",
		Summary:     "Get Check Result retention settings",
		Description: "Returns operator retention settings for raw Check Results and hourly rollups (defaults 48h raw, 90d rollups).",
		Tags:        []string{"Checks"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(ctx context.Context, _ *struct{}) (*checkRetentionOutput, error) {
		res, err := checkSvc.GetRetentionSettings(ctx)
		if err != nil {
			return nil, mapCheckError(err)
		}
		return &checkRetentionOutput{Body: res}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "update-check-retention",
		Method:      http.MethodPatch,
		Path:        "/api/v1/checks/retention",
		Summary:     "Update Check Result retention settings",
		Description: "Updates the raw Check Result retention window (hours), hourly rollup retention window (days), and whether hourly rollups are enabled.",
		Tags:        []string{"Checks"},
		Security:    protectedSecurity(auth.ScopeWrite),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeWrite)},
	}, func(ctx context.Context, input *updateCheckRetentionRequest) (*checkRetentionOutput, error) {
		res, err := checkSvc.UpdateRetentionSettings(ctx, checks.UpdateRetentionSettingsInput{
			RawRetentionHours:   input.Body.RawRetentionHours,
			RollupRetentionDays: input.Body.RollupRetentionDays,
			RollupsEnabled:      input.Body.RollupsEnabled,
		})
		if err != nil {
			return nil, mapCheckError(err)
		}
		return &checkRetentionOutput{Body: res}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "run-check-retention",
		Method:      http.MethodPost,
		Path:        "/api/v1/checks/retention/run",
		Summary:     "Run Check Result rollup and pruning now",
		Description: "Immediately rolls up completed hours of raw Check Results into hourly aggregates (when enabled) and prunes expired raw results and rollups.",
		Tags:        []string{"Checks"},
		Security:    protectedSecurity(auth.ScopeWrite),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeWrite)},
	}, func(ctx context.Context, _ *struct{}) (*runCheckRetentionOutput, error) {
		res, err := checkSvc.RunRetentionMaintenance(ctx)
		if err != nil {
			return nil, mapCheckError(err)
		}
		return &runCheckRetentionOutput{Body: res}, nil
	})
}

func mapCheckError(err error) error {
	switch {
	case errors.Is(err, checks.ErrNotFound):
		return huma.Error404NotFound("check not found")
	case errors.Is(err, checks.ErrInvalidInput):
		return huma.Error422UnprocessableEntity(err.Error())
	case errors.Is(err, checks.ErrVaultUnavailable):
		return huma.Error400BadRequest(err.Error())
	case errors.Is(err, checks.ErrCheckPaused):
		return huma.Error409Conflict(err.Error())
	default:
		return huma.Error500InternalServerError("check request failed", err)
	}
}
