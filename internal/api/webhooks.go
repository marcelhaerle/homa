package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"homa/internal/auth"
	"homa/internal/webhooks"
)

type listWebhooksOutput struct {
	Body webhooks.WebhookListResponse
}

type webhookIDInput struct {
	ID string `path:"id" doc:"Webhook ID"`
}

type webhookOutput struct {
	Body webhooks.Webhook
}

type createWebhookBody struct {
	Name           string   `json:"name" required:"true" minLength:"1" maxLength:"120" doc:"Unique human-readable webhook name"`
	URL            string   `json:"url" required:"true" minLength:"1" maxLength:"2048" doc:"Destination HTTP or HTTPS endpoint URL"`
	PayloadFormat  string   `json:"payload_format,omitempty" default:"generic_json" enum:"generic_json,ntfy,discord,gotify" doc:"Payload format (generic_json, ntfy, discord, gotify)"`
	Events         []string `json:"events" required:"true" minItems:"1" doc:"Subscribed event types (discovery.new_items, automation.drift_detected, automation.apply_succeeded, automation.apply_failed, check.unhealthy, check.recovered)"`
	AuthHeaderName string   `json:"auth_header_name,omitempty" maxLength:"80" doc:"Optional custom HTTP header name carrying the secret (e.g. Authorization, X-Webhook-Token)"`
	Secret         string   `json:"secret,omitempty" maxLength:"4096" doc:"Optional write-only secret or auth token encrypted at rest with AES-256-GCM"`
	Enabled        *bool    `json:"enabled,omitempty" doc:"Whether deliveries are enabled (defaults to true)"`
	TimeoutSeconds *int     `json:"timeout_seconds,omitempty" minimum:"1" maximum:"30" doc:"Per-attempt HTTP delivery timeout in seconds (1-30, default 10)"`
	MaxRetries     *int     `json:"max_retries,omitempty" minimum:"0" maximum:"5" doc:"Maximum retry attempts on transient failure (0-5, default 3)"`
}

type createWebhookRequest struct {
	Body createWebhookBody
}

type updateWebhookBody struct {
	Name           *string  `json:"name,omitempty" minLength:"1" maxLength:"120" doc:"Updated webhook name"`
	URL            *string  `json:"url,omitempty" minLength:"1" maxLength:"2048" doc:"Updated destination URL"`
	PayloadFormat  *string  `json:"payload_format,omitempty" enum:"generic_json,ntfy,discord,gotify" doc:"Updated payload format"`
	Events         []string `json:"events,omitempty" doc:"Updated subscribed event types"`
	AuthHeaderName *string  `json:"auth_header_name,omitempty" maxLength:"80" doc:"Updated optional auth header name (empty string restores format default)"`
	Secret         *string  `json:"secret,omitempty" maxLength:"4096" doc:"Replacement write-only secret (omit to keep existing encrypted secret)"`
	ClearSecret    bool     `json:"clear_secret,omitempty" doc:"Set true to remove the stored secret"`
	Enabled        *bool    `json:"enabled,omitempty" doc:"Enable or disable event deliveries"`
	TimeoutSeconds *int     `json:"timeout_seconds,omitempty" minimum:"1" maximum:"30" doc:"Updated per-attempt timeout in seconds (1-30)"`
	MaxRetries     *int     `json:"max_retries,omitempty" minimum:"0" maximum:"5" doc:"Updated maximum retry attempts (0-5)"`
}

type updateWebhookRequest struct {
	ID   string `path:"id" doc:"Webhook ID"`
	Body updateWebhookBody
}

type webhookDeliveryOutput struct {
	Body webhooks.WebhookDelivery
}

type listWebhookDeliveriesInput struct {
	ID       string `path:"id" doc:"Webhook ID"`
	Page     int    `query:"page" default:"1" minimum:"1" doc:"1-indexed page number"`
	PageSize int    `query:"page_size" default:"20" minimum:"1" maximum:"100" doc:"Items per page"`
}

type listWebhookDeliveriesOutput struct {
	Body webhooks.WebhookDeliveryListResult
}

func registerWebhookRoutes(humaAPI huma.API, authSvc *auth.Service, webhookSvc *webhooks.Service) {
	if webhookSvc == nil {
		return
	}

	huma.Register(humaAPI, huma.Operation{
		OperationID: "list-webhooks",
		Method:      http.MethodGet,
		Path:        "/api/v1/webhooks",
		Summary:     "List outgoing webhooks",
		Description: "Returns all configured outgoing HTTP webhooks with write-only masked secret status and vault readiness.",
		Tags:        []string{"Webhooks"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(ctx context.Context, _ *struct{}) (*listWebhooksOutput, error) {
		res, err := webhookSvc.List(ctx)
		if err != nil {
			return nil, mapWebhookError(err)
		}
		return &listWebhooksOutput{Body: res}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID:   "create-webhook",
		Method:        http.MethodPost,
		Path:          "/api/v1/webhooks",
		Summary:       "Create outgoing webhook",
		Description:   "Creates an outgoing HTTP webhook subscription with optional AES-256-GCM encrypted secret/auth header.",
		Tags:          []string{"Webhooks"},
		DefaultStatus: http.StatusCreated,
		Security:      protectedSecurity(auth.ScopeAdmin),
		Middlewares:   huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeAdmin)},
	}, func(ctx context.Context, input *createWebhookRequest) (*webhookOutput, error) {
		created, err := webhookSvc.Create(ctx, webhooks.CreateWebhookInput{
			Name:           input.Body.Name,
			URL:            input.Body.URL,
			PayloadFormat:  input.Body.PayloadFormat,
			Events:         input.Body.Events,
			AuthHeaderName: input.Body.AuthHeaderName,
			Secret:         input.Body.Secret,
			Enabled:        input.Body.Enabled,
			TimeoutSeconds: input.Body.TimeoutSeconds,
			MaxRetries:     input.Body.MaxRetries,
		})
		if err != nil {
			return nil, mapWebhookError(err)
		}
		return &webhookOutput{Body: created}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "get-webhook",
		Method:      http.MethodGet,
		Path:        "/api/v1/webhooks/{id}",
		Summary:     "Get outgoing webhook",
		Description: "Returns a single outgoing webhook subscription with masked secret status.",
		Tags:        []string{"Webhooks"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(ctx context.Context, input *webhookIDInput) (*webhookOutput, error) {
		item, err := webhookSvc.Get(ctx, input.ID)
		if err != nil {
			return nil, mapWebhookError(err)
		}
		return &webhookOutput{Body: item}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "update-webhook",
		Method:      http.MethodPatch,
		Path:        "/api/v1/webhooks/{id}",
		Summary:     "Update outgoing webhook",
		Description: "Updates webhook URL, payload format, subscribed events, enabled state, or encrypted secret.",
		Tags:        []string{"Webhooks"},
		Security:    protectedSecurity(auth.ScopeAdmin),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeAdmin)},
	}, func(ctx context.Context, input *updateWebhookRequest) (*webhookOutput, error) {
		updated, err := webhookSvc.Update(ctx, input.ID, webhooks.UpdateWebhookInput{
			Name:           input.Body.Name,
			URL:            input.Body.URL,
			PayloadFormat:  input.Body.PayloadFormat,
			Events:         input.Body.Events,
			SetEvents:      input.Body.Events != nil,
			AuthHeaderName: input.Body.AuthHeaderName,
			Secret:         input.Body.Secret,
			ClearSecret:    input.Body.ClearSecret,
			Enabled:        input.Body.Enabled,
			TimeoutSeconds: input.Body.TimeoutSeconds,
			MaxRetries:     input.Body.MaxRetries,
		})
		if err != nil {
			return nil, mapWebhookError(err)
		}
		return &webhookOutput{Body: updated}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID:   "delete-webhook",
		Method:        http.MethodDelete,
		Path:          "/api/v1/webhooks/{id}",
		Summary:       "Delete outgoing webhook",
		Description:   "Permanently deletes an outgoing webhook subscription and its delivery history.",
		Tags:          []string{"Webhooks"},
		DefaultStatus: http.StatusNoContent,
		Security:      protectedSecurity(auth.ScopeAdmin),
		Middlewares:   huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeAdmin)},
	}, func(ctx context.Context, input *webhookIDInput) (*struct{}, error) {
		if err := webhookSvc.Delete(ctx, input.ID); err != nil {
			return nil, mapWebhookError(err)
		}
		return nil, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "test-webhook",
		Method:      http.MethodPost,
		Path:        "/api/v1/webhooks/{id}/test",
		Summary:     "Test-fire outgoing webhook",
		Description: "Sends a single bounded-timeout test notification to the webhook endpoint and records the outcome in delivery history.",
		Tags:        []string{"Webhooks"},
		Security:    protectedSecurity(auth.ScopeAdmin),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeAdmin)},
	}, func(ctx context.Context, input *webhookIDInput) (*webhookDeliveryOutput, error) {
		delivery, err := webhookSvc.TestFire(ctx, input.ID)
		if err != nil {
			return nil, mapWebhookError(err)
		}
		return &webhookDeliveryOutput{Body: delivery}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "list-webhook-deliveries",
		Method:      http.MethodGet,
		Path:        "/api/v1/webhooks/{id}/deliveries",
		Summary:     "List deliveries for a webhook",
		Description: "Returns paginated delivery audit history for a specific outgoing webhook.",
		Tags:        []string{"Webhooks"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(ctx context.Context, input *listWebhookDeliveriesInput) (*listWebhookDeliveriesOutput, error) {
		res, err := webhookSvc.ListDeliveries(ctx, input.ID, input.Page, input.PageSize)
		if err != nil {
			return nil, mapWebhookError(err)
		}
		return &listWebhookDeliveriesOutput{Body: res}, nil
	})
}

func mapWebhookError(err error) error {
	switch {
	case errors.Is(err, webhooks.ErrNotFound):
		return huma.Error404NotFound(err.Error())
	case errors.Is(err, webhooks.ErrConflict):
		return huma.Error409Conflict(err.Error())
	case errors.Is(err, webhooks.ErrValidation):
		return huma.Error422UnprocessableEntity(err.Error())
	case errors.Is(err, webhooks.ErrVaultUnavailable):
		return huma.Error400BadRequest(err.Error())
	default:
		return huma.Error500InternalServerError("webhook operation failed", err)
	}
}
