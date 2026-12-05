package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"homa/internal/auth"
	"homa/internal/checks"
)

type listChecksInput struct {
	Search   string `query:"search" doc:"Case-insensitive substring search by Check name, target, or notes"`
	Type     string `query:"type" enum:",http,tcp,dns,icmp,tls" doc:"Filter by Check type"`
	Health   string `query:"health" enum:",unknown,healthy,unhealthy" doc:"Filter by derived Health state"`
	SortBy   string `query:"sort_by" default:"name" enum:"name,type,health,interval_seconds,last_run_at,updated_at" doc:"Column to sort by"`
	SortDir  string `query:"sort_dir" default:"asc" enum:"asc,desc" doc:"Sort direction"`
	Page     int    `query:"page" default:"1" minimum:"1" doc:"1-indexed page number"`
	PageSize int    `query:"page_size" default:"25" minimum:"1" maximum:"100" doc:"Items per page"`
}

type listChecksOutput struct {
	Body checks.CheckListResult
}

type createCheckBody struct {
	Name                    string                `json:"name" required:"true" minLength:"1" maxLength:"120" doc:"Human-readable Check name"`
	Type                    string                `json:"type" required:"true" doc:"Check probe type (http, tcp, dns, icmp, or tls)"`
	Target                  string                `json:"target" required:"true" minLength:"1" maxLength:"2048" doc:"Probe target (URL for http, host:port for tcp/tls, DNS name for dns, host/IP for icmp)"`
	HTTPMethod              string                `json:"http_method,omitempty" doc:"HTTP request method (for http Checks; defaults to GET)"`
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
			Search:   input.Search,
			Type:     input.Type,
			Health:   input.Health,
			SortBy:   input.SortBy,
			SortDir:  input.SortDir,
			Page:     input.Page,
			PageSize: input.PageSize,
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
			HTTPAuth:      input.Body.HTTPAuth,
			DNSRecordType: input.Body.DNSRecordType,
			DNSResolver:   input.Body.DNSResolver,
			Conditions:    input.Body.Conditions,
			Enabled:       input.Body.Enabled,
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
		Description: "Returns persisted Health state transitions and no-data gaps (such as Homa downtime) for a Check.",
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
}

func mapCheckError(err error) error {
	switch {
	case errors.Is(err, checks.ErrNotFound):
		return huma.Error404NotFound("check not found")
	case errors.Is(err, checks.ErrInvalidInput):
		return huma.Error422UnprocessableEntity(err.Error())
	case errors.Is(err, checks.ErrVaultUnavailable):
		return huma.Error400BadRequest(err.Error())
	default:
		return huma.Error500InternalServerError("check request failed", err)
	}
}
