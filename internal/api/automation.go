package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"homa/internal/auth"
	"homa/internal/automation"
	"homa/internal/jobs"
)

type listAutomationProvidersOutput struct {
	Body automation.ProvidersResponse
}

type listAutomationTargetsInput struct {
	Search       string `query:"search" doc:"Case-insensitive substring search across target name, provider, endpoint/path, or notes"`
	ProviderType string `query:"provider_type" doc:"Filter by registered automation provider type (e.g. technitium_dns, caddy)"`
	Enabled      string `query:"enabled" enum:",true,false" doc:"Filter by enabled state"`
	AutoSync     string `query:"auto_sync" enum:",true,false" doc:"Filter by per-target Auto-Sync state"`
	SortBy       string `query:"sort_by" default:"name" enum:"name,provider_type,enabled,auto_sync,last_test_status,updated_at" doc:"Column to sort by"`
	SortDir      string `query:"sort_dir" default:"asc" enum:"asc,desc" doc:"Sort direction"`
	Page         int    `query:"page" default:"1" minimum:"1" doc:"1-indexed page number"`
	PageSize     int    `query:"page_size" default:"25" minimum:"1" maximum:"100" doc:"Items per page"`
}

type listAutomationTargetsOutput struct {
	Body automation.TargetListResult
}

type createAutomationTargetBody struct {
	Name         string            `json:"name" required:"true" minLength:"1" maxLength:"120" doc:"Unique target name (e.g. technitium-primary, caddy-edge)"`
	ProviderType string            `json:"provider_type" required:"true" minLength:"1" maxLength:"64" doc:"Compiled-in automation provider type (e.g. technitium_dns, caddy)"`
	Config       map[string]any    `json:"config" required:"true" doc:"Provider-specific non-secret configuration"`
	Secrets      map[string]string `json:"secrets,omitempty" doc:"Write-only provider credentials encrypted at rest with AES-256-GCM"`
	Enabled      *bool             `json:"enabled,omitempty" doc:"Whether this target is enabled (defaults to true)"`
	AutoSync     *bool             `json:"auto_sync,omitempty" doc:"Whether inventory updates automatically Plan & Apply to this target (defaults to false)"`
	Notes        string            `json:"notes,omitempty" doc:"Optional Markdown notes"`
}

type createAutomationTargetRequest struct {
	Body createAutomationTargetBody
}

type updateAutomationTargetBody struct {
	Name         *string           `json:"name,omitempty" minLength:"1" maxLength:"120" doc:"Updated target name"`
	Config       map[string]any    `json:"config,omitempty" doc:"Complete replacement non-secret provider configuration"`
	Secrets      map[string]string `json:"secrets,omitempty" doc:"Secrets to set or rotate (omitted or blank keys preserve existing stored credentials)"`
	ClearSecrets []string          `json:"clear_secrets,omitempty" doc:"Optional secret keys to explicitly clear"`
	Enabled      *bool             `json:"enabled,omitempty" doc:"Updated enabled state"`
	AutoSync     *bool             `json:"auto_sync,omitempty" doc:"Updated per-target Auto-Sync toggle"`
	Notes        *string           `json:"notes,omitempty" doc:"Updated Markdown notes"`
}

type updateAutomationTargetRequest struct {
	ID   string `path:"id" doc:"Automation Target ID"`
	Body updateAutomationTargetBody
}

type automationTargetIDInput struct {
	ID string `path:"id" doc:"Automation Target ID"`
}

type automationTargetOutput struct {
	Body automation.Target
}

type testAutomationTargetOutput struct {
	Body automation.ConnectionTestResult
}

type listAutomationPlansInput struct {
	ID       string `path:"id" doc:"Automation Target ID"`
	Page     int    `query:"page" default:"1" minimum:"1" doc:"1-indexed page number"`
	PageSize int    `query:"page_size" default:"20" minimum:"1" maximum:"100" doc:"Items per page"`
}

type listAutomationPlansOutput struct {
	Body automation.PlanListResult
}

type automationPlanIDInput struct {
	PlanID string `path:"planId" doc:"Automation Plan snapshot ID"`
}

type automationPlanOutput struct {
	Body automation.Plan
}

type automationJobRunOutput struct {
	Body jobs.JobRun
}

func registerAutomationRoutes(humaAPI huma.API, authSvc *auth.Service, autoSvc *automation.Service) {
	if autoSvc == nil {
		return
	}

	huma.Register(humaAPI, huma.Operation{
		OperationID: "list-automation-providers",
		Method:      http.MethodGet,
		Path:        "/api/v1/automation/providers",
		Summary:     "List compiled-in automation providers",
		Description: "Returns descriptors for all compiled-in automation providers along with secrets vault readiness.",
		Tags:        []string{"Automation"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(_ context.Context, _ *struct{}) (*listAutomationProvidersOutput, error) {
		return &listAutomationProvidersOutput{Body: autoSvc.Providers()}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "list-automation-targets",
		Method:      http.MethodGet,
		Path:        "/api/v1/automation/targets",
		Summary:     "List automation targets",
		Description: "Returns a filtered, sorted, paginated list of automation targets with write-only masked credential metadata.",
		Tags:        []string{"Automation"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(ctx context.Context, input *listAutomationTargetsInput) (*listAutomationTargetsOutput, error) {
		enabled, err := parseOptionalBoolQuery(input.Enabled)
		if err != nil {
			return nil, huma.Error422UnprocessableEntity("invalid enabled query parameter")
		}
		autoSync, err := parseOptionalBoolQuery(input.AutoSync)
		if err != nil {
			return nil, huma.Error422UnprocessableEntity("invalid auto_sync query parameter")
		}
		res, err := autoSvc.ListTargets(ctx, automation.ListTargetsInput{
			Search:       input.Search,
			ProviderType: input.ProviderType,
			Enabled:      enabled,
			AutoSync:     autoSync,
			SortBy:       input.SortBy,
			SortDir:      input.SortDir,
			Page:         input.Page,
			PageSize:     input.PageSize,
		})
		if err != nil {
			return nil, mapAutomationError(err)
		}
		return &listAutomationTargetsOutput{Body: res}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID:   "create-automation-target",
		Method:        http.MethodPost,
		Path:          "/api/v1/automation/targets",
		Summary:       "Create automation target",
		Description:   "Creates a new automation target, encrypting supplied credentials at rest in SQLite using AES-256-GCM.",
		Tags:          []string{"Automation"},
		DefaultStatus: http.StatusCreated,
		Security:      protectedSecurity(auth.ScopeAutomation),
		Middlewares:   huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeAutomation)},
	}, func(ctx context.Context, input *createAutomationTargetRequest) (*automationTargetOutput, error) {
		target, err := autoSvc.CreateTarget(ctx, automation.CreateTargetInput{
			Name:         input.Body.Name,
			ProviderType: input.Body.ProviderType,
			Config:       input.Body.Config,
			Secrets:      input.Body.Secrets,
			Enabled:      input.Body.Enabled,
			AutoSync:     input.Body.AutoSync,
			Notes:        input.Body.Notes,
		})
		if err != nil {
			return nil, mapAutomationError(err)
		}
		return &automationTargetOutput{Body: target}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "get-automation-target",
		Method:      http.MethodGet,
		Path:        "/api/v1/automation/targets/{id}",
		Summary:     "Get automation target",
		Description: "Returns an automation target configuration with write-only masked secret statuses.",
		Tags:        []string{"Automation"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(ctx context.Context, input *automationTargetIDInput) (*automationTargetOutput, error) {
		target, err := autoSvc.GetTarget(ctx, input.ID)
		if err != nil {
			return nil, mapAutomationError(err)
		}
		return &automationTargetOutput{Body: target}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "update-automation-target",
		Method:      http.MethodPatch,
		Path:        "/api/v1/automation/targets/{id}",
		Summary:     "Update automation target",
		Description: "Updates target configuration, enabled state, or Auto-Sync without re-entering stored credentials, or rotates/clears specific secrets.",
		Tags:        []string{"Automation"},
		Security:    protectedSecurity(auth.ScopeAutomation),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeAutomation)},
	}, func(ctx context.Context, input *updateAutomationTargetRequest) (*automationTargetOutput, error) {
		target, err := autoSvc.UpdateTarget(ctx, input.ID, automation.UpdateTargetInput{
			Name:         input.Body.Name,
			Config:       input.Body.Config,
			ReplaceCfg:   input.Body.Config != nil,
			Secrets:      input.Body.Secrets,
			ClearSecrets: input.Body.ClearSecrets,
			Enabled:      input.Body.Enabled,
			AutoSync:     input.Body.AutoSync,
			Notes:        input.Body.Notes,
		})
		if err != nil {
			return nil, mapAutomationError(err)
		}
		return &automationTargetOutput{Body: target}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID:   "delete-automation-target",
		Method:        http.MethodDelete,
		Path:          "/api/v1/automation/targets/{id}",
		Summary:       "Delete automation target",
		Description:   "Deletes an automation target and permanently removes all associated encrypted credentials.",
		Tags:          []string{"Automation"},
		DefaultStatus: http.StatusNoContent,
		Security:      protectedSecurity(auth.ScopeAutomation),
		Middlewares:   huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeAutomation)},
	}, func(ctx context.Context, input *automationTargetIDInput) (*struct{}, error) {
		if err := autoSvc.DeleteTarget(ctx, input.ID); err != nil {
			return nil, mapAutomationError(err)
		}
		return nil, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "test-automation-target",
		Method:      http.MethodPost,
		Path:        "/api/v1/automation/targets/{id}/test",
		Summary:     "Test automation target connection",
		Description: "Runs a non-mutating reachability and authentication check against the configured automation target.",
		Tags:        []string{"Automation"},
		Security:    protectedSecurity(auth.ScopeAutomation),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeAutomation)},
	}, func(ctx context.Context, input *automationTargetIDInput) (*testAutomationTargetOutput, error) {
		res, err := autoSvc.TestConnection(ctx, input.ID)
		if err != nil {
			return nil, mapAutomationError(err)
		}
		return &testAutomationTargetOutput{Body: res}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID:   "plan-automation-target",
		Method:        http.MethodPost,
		Path:          "/api/v1/automation/targets/{id}/plan",
		Summary:       "Run Plan on automation target",
		Description:   "Enqueues an asynchronous Plan job that inspects live remote state, compares it against Homa desired state, and persists an immutable diff snapshot without mutating remote infrastructure.",
		Tags:          []string{"Automation"},
		DefaultStatus: http.StatusAccepted,
		Security:      protectedSecurity(auth.ScopeAutomation),
		Middlewares:   huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeAutomation)},
	}, func(ctx context.Context, input *automationTargetIDInput) (*automationJobRunOutput, error) {
		run, err := autoSvc.TriggerPlan(ctx, input.ID, actorFromContext(ctx))
		if err != nil {
			return nil, mapAutomationError(err)
		}
		return &automationJobRunOutput{Body: run}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "list-automation-plans",
		Method:      http.MethodGet,
		Path:        "/api/v1/automation/targets/{id}/plans",
		Summary:     "List Plan snapshots for an automation target",
		Description: "Returns persisted immutable Plan snapshots for an automation target ordered newest first.",
		Tags:        []string{"Automation"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(ctx context.Context, input *listAutomationPlansInput) (*listAutomationPlansOutput, error) {
		res, err := autoSvc.ListPlans(ctx, input.ID, input.Page, input.PageSize)
		if err != nil {
			return nil, mapAutomationError(err)
		}
		return &listAutomationPlansOutput{Body: res}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "get-automation-plan",
		Method:      http.MethodGet,
		Path:        "/api/v1/automation/plans/{planId}",
		Summary:     "Get Plan snapshot detail",
		Description: "Returns an immutable Plan snapshot including structured resource diffs, unmanaged entries, drift flags, and apply outcome.",
		Tags:        []string{"Automation"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(ctx context.Context, input *automationPlanIDInput) (*automationPlanOutput, error) {
		plan, err := autoSvc.GetPlan(ctx, input.PlanID)
		if err != nil {
			return nil, mapAutomationError(err)
		}
		return &automationPlanOutput{Body: plan}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID:   "apply-automation-plan",
		Method:        http.MethodPost,
		Path:          "/api/v1/automation/plans/{planId}/apply",
		Summary:       "Apply a reviewed Plan snapshot",
		Description:   "Verifies that neither Homa desired state nor live remote state changed since planning, rejects stale plans with 409 Conflict, and otherwise enqueues an asynchronous Apply job streaming live SSE execution logs.",
		Tags:          []string{"Automation"},
		DefaultStatus: http.StatusAccepted,
		Security:      protectedSecurity(auth.ScopeAutomation),
		Middlewares:   huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeAutomation)},
	}, func(ctx context.Context, input *automationPlanIDInput) (*automationJobRunOutput, error) {
		run, err := autoSvc.TriggerApply(ctx, input.PlanID, actorFromContext(ctx))
		if err != nil {
			return nil, mapAutomationError(err)
		}
		return &automationJobRunOutput{Body: run}, nil
	})
}

func actorFromContext(ctx context.Context) automation.Actor {
	principal, ok := PrincipalFromContext(ctx)
	if !ok {
		return automation.Actor{}
	}
	uid := principal.User.ID
	name := principal.User.DisplayName
	if name == "" {
		name = principal.User.Email
	}
	return automation.Actor{
		UserID: &uid,
		Name:   name,
	}
}

func mapAutomationError(err error) error {
	switch {
	case errors.Is(err, automation.ErrNotFound):
		return huma.Error404NotFound(err.Error())
	case errors.Is(err, automation.ErrConflict), errors.Is(err, automation.ErrPlanStale), errors.Is(err, automation.ErrJobOverlap):
		return huma.Error409Conflict(err.Error())
	case errors.Is(err, automation.ErrValidation), errors.Is(err, automation.ErrTargetDisabled), errors.Is(err, automation.ErrNotImplemented):
		return huma.Error422UnprocessableEntity(err.Error())
	case errors.Is(err, automation.ErrVaultUnavailable):
		return huma.Error503ServiceUnavailable(err.Error())
	default:
		return huma.Error500InternalServerError("automation operation failed", err)
	}
}
