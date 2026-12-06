package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"homa/internal/auth"
	"homa/internal/discovery"
)

// ListDiscoveryProvidersResponse wraps all compiled-in Discovery Providers.
type ListDiscoveryProvidersResponse struct {
	Providers []discovery.ScanProviderDescriptor `json:"providers" doc:"Compiled-in discovery providers and their capabilities"`
}

type listDiscoveryProvidersOutput struct {
	Body ListDiscoveryProvidersResponse
}

// ListScanProfilesResponse wraps all configured scan profiles.
type ListScanProfilesResponse struct {
	Profiles []discovery.ScanProfile `json:"profiles" doc:"Configured network scan profiles"`
}

type listScanProfilesOutput struct {
	Body ListScanProfilesResponse
}

type scanProfileIDInput struct {
	ID string `path:"id" doc:"Scan Profile ID"`
}

type scanProfileOutput struct {
	Body discovery.ScanProfile
}

type createScanProfileBody struct {
	Name         string   `json:"name" required:"true" minLength:"1" maxLength:"120" doc:"Unique human-readable profile name"`
	Description  string   `json:"description,omitempty" maxLength:"500" doc:"Optional profile description"`
	ProviderType string   `json:"provider_type,omitempty" doc:"Discovery provider type (defaults to pure_go_active)"`
	SubnetIDs    []string `json:"subnet_ids,omitempty" doc:"Inventory subnet IDs to scan"`
	CIDRs        []string `json:"cidrs,omitempty" doc:"Explicit CIDR prefixes or single host IPs to scan"`
	Ports        *[]int   `json:"ports,omitempty" doc:"TCP ports to probe (defaults to curated homelab port set when omitted; pass [] for ping-only)"`
	ICMPPing     *bool    `json:"icmp_ping,omitempty" doc:"Whether ICMP Ping host discovery is enabled (defaults to true)"`
	Concurrency  *int     `json:"concurrency,omitempty" minimum:"1" maximum:"512" doc:"Maximum concurrent probes (default 64)"`
	TimeoutMs    *int     `json:"timeout_ms,omitempty" minimum:"100" maximum:"15000" doc:"Per-probe timeout in milliseconds (default 1500)"`
	CronExpr     string   `json:"cron_expr,omitempty" maxLength:"120" doc:"Optional 5-field cron schedule (empty for manual-only)"`
	Enabled      *bool    `json:"enabled,omitempty" doc:"Whether profile and cron schedule are enabled (defaults to true)"`
}

type createScanProfileRequest struct {
	Body createScanProfileBody
}

type updateScanProfileBody struct {
	Name         *string   `json:"name,omitempty" minLength:"1" maxLength:"120" doc:"Updated profile name"`
	Description  *string   `json:"description,omitempty" maxLength:"500" doc:"Updated profile description"`
	ProviderType *string   `json:"provider_type,omitempty" doc:"Updated discovery provider type"`
	SubnetIDs    *[]string `json:"subnet_ids,omitempty" doc:"Replacement list of inventory subnet IDs"`
	CIDRs        *[]string `json:"cidrs,omitempty" doc:"Replacement list of explicit CIDRs"`
	Ports        *[]int    `json:"ports,omitempty" doc:"Replacement list of TCP ports"`
	ICMPPing     *bool     `json:"icmp_ping,omitempty" doc:"Updated ICMP Ping host discovery setting"`
	Concurrency  *int      `json:"concurrency,omitempty" minimum:"1" maximum:"512" doc:"Updated worker concurrency"`
	TimeoutMs    *int      `json:"timeout_ms,omitempty" minimum:"100" maximum:"15000" doc:"Updated per-probe timeout in milliseconds"`
	CronExpr     *string   `json:"cron_expr,omitempty" maxLength:"120" doc:"Updated 5-field cron schedule (empty string clears schedule)"`
	Enabled      *bool     `json:"enabled,omitempty" doc:"Updated enabled state"`
}

type updateScanProfileRequest struct {
	ID   string `path:"id" doc:"Scan Profile ID"`
	Body updateScanProfileBody
}

type triggerScanOutput struct {
	Body discovery.TriggerScanResult
}

type listScanRunsInput struct {
	ProfileID string `query:"profile_id" doc:"Optional filter by Scan Profile ID"`
	Status    string `query:"status" enum:",queued,running,succeeded,failed,interrupted" doc:"Optional filter by run status"`
	Page      int    `query:"page" default:"1" minimum:"1" doc:"1-indexed page number"`
	PageSize  int    `query:"page_size" default:"25" minimum:"1" maximum:"100" doc:"Items per page"`
}

type listScanRunsOutput struct {
	Body discovery.ScanRunListResult
}

type scanRunIDInput struct {
	ID string `path:"id" doc:"Scan Run ID"`
}

type scanRunDetailOutput struct {
	Body discovery.ScanRunDetail
}

func registerDiscoveryRoutes(humaAPI huma.API, authSvc *auth.Service, svc *discovery.Service) {
	if svc == nil {
		return
	}

	huma.Register(humaAPI, huma.Operation{
		OperationID: "list-discovery-providers",
		Method:      http.MethodGet,
		Path:        "/api/v1/discovery/providers",
		Summary:     "List discovery providers",
		Description: "Returns compiled-in Discovery Providers, their capabilities, and default homelab port presets.",
		Tags:        []string{"Discovery"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(_ context.Context, _ *struct{}) (*listDiscoveryProvidersOutput, error) {
		out := &listDiscoveryProvidersOutput{}
		out.Body.Providers = svc.ListProviders()
		return out, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "list-scan-profiles",
		Method:      http.MethodGet,
		Path:        "/api/v1/discovery/profiles",
		Summary:     "List scan profiles",
		Description: "Returns all configured scan profiles with resolved inventory subnets, cron schedule info, and latest run status.",
		Tags:        []string{"Discovery"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(ctx context.Context, _ *struct{}) (*listScanProfilesOutput, error) {
		profiles, err := svc.ListProfiles(ctx)
		if err != nil {
			return nil, mapDiscoveryError(err)
		}
		out := &listScanProfilesOutput{}
		out.Body.Profiles = profiles
		return out, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID:   "create-scan-profile",
		Method:        http.MethodPost,
		Path:          "/api/v1/discovery/profiles",
		Summary:       "Create scan profile",
		Description:   "Creates a scan profile targeting one or more inventory subnets or explicit CIDRs with optional cron scheduling.",
		Tags:          []string{"Discovery"},
		DefaultStatus: http.StatusCreated,
		Security:      protectedSecurity(auth.ScopeWrite),
		Middlewares:   huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeWrite)},
	}, func(ctx context.Context, input *createScanProfileRequest) (*scanProfileOutput, error) {
		createIn := discovery.CreateProfileInput{
			Name:         input.Body.Name,
			Description:  input.Body.Description,
			ProviderType: input.Body.ProviderType,
			SubnetIDs:    input.Body.SubnetIDs,
			CIDRs:        input.Body.CIDRs,
			ICMPPing:     input.Body.ICMPPing,
			Concurrency:  input.Body.Concurrency,
			TimeoutMs:    input.Body.TimeoutMs,
			CronExpr:     input.Body.CronExpr,
			Enabled:      input.Body.Enabled,
		}
		if input.Body.Ports != nil {
			createIn.Ports = *input.Body.Ports
			createIn.SetPorts = true
		}
		profile, err := svc.CreateProfile(ctx, createIn)
		if err != nil {
			return nil, mapDiscoveryError(err)
		}
		return &scanProfileOutput{Body: profile}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "get-scan-profile",
		Method:      http.MethodGet,
		Path:        "/api/v1/discovery/profiles/{id}",
		Summary:     "Get scan profile",
		Description: "Returns a single scan profile by ID.",
		Tags:        []string{"Discovery"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(ctx context.Context, input *scanProfileIDInput) (*scanProfileOutput, error) {
		profile, err := svc.GetProfile(ctx, input.ID)
		if err != nil {
			return nil, mapDiscoveryError(err)
		}
		return &scanProfileOutput{Body: profile}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "update-scan-profile",
		Method:      http.MethodPatch,
		Path:        "/api/v1/discovery/profiles/{id}",
		Summary:     "Update scan profile",
		Description: "Updates targets, ports, concurrency, timeout, enabled state, or cron schedule for a scan profile.",
		Tags:        []string{"Discovery"},
		Security:    protectedSecurity(auth.ScopeWrite),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeWrite)},
	}, func(ctx context.Context, input *updateScanProfileRequest) (*scanProfileOutput, error) {
		upd := discovery.UpdateProfileInput{
			Name:         input.Body.Name,
			Description:  input.Body.Description,
			ProviderType: input.Body.ProviderType,
			ICMPPing:     input.Body.ICMPPing,
			Concurrency:  input.Body.Concurrency,
			TimeoutMs:    input.Body.TimeoutMs,
			CronExpr:     input.Body.CronExpr,
			Enabled:      input.Body.Enabled,
		}
		if input.Body.SubnetIDs != nil {
			upd.SubnetIDs = *input.Body.SubnetIDs
			upd.SetSubnets = true
		}
		if input.Body.CIDRs != nil {
			upd.CIDRs = *input.Body.CIDRs
			upd.SetCIDRs = true
		}
		if input.Body.Ports != nil {
			upd.Ports = *input.Body.Ports
			upd.SetPorts = true
		}

		profile, err := svc.UpdateProfile(ctx, input.ID, upd)
		if err != nil {
			return nil, mapDiscoveryError(err)
		}
		return &scanProfileOutput{Body: profile}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID:   "delete-scan-profile",
		Method:        http.MethodDelete,
		Path:          "/api/v1/discovery/profiles/{id}",
		Summary:       "Delete scan profile",
		Description:   "Deletes a scan profile along with its linked cron schedule and run history.",
		Tags:          []string{"Discovery"},
		DefaultStatus: http.StatusNoContent,
		Security:      protectedSecurity(auth.ScopeWrite),
		Middlewares:   huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeWrite)},
	}, func(ctx context.Context, input *scanProfileIDInput) (*struct{}, error) {
		if err := svc.DeleteProfile(ctx, input.ID); err != nil {
			return nil, mapDiscoveryError(err)
		}
		return nil, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID:   "trigger-scan-profile",
		Method:        http.MethodPost,
		Path:          "/api/v1/discovery/profiles/{id}/run",
		Summary:       "Trigger on-demand network scan",
		Description:   "Enqueues an immediate network scan for the profile and returns both the scan run and background job run for SSE streaming.",
		Tags:          []string{"Discovery"},
		DefaultStatus: http.StatusAccepted,
		Security:      protectedSecurity(auth.ScopeWrite),
		Middlewares:   huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeWrite)},
	}, func(ctx context.Context, input *scanProfileIDInput) (*triggerScanOutput, error) {
		actor := discovery.Actor{}
		if principal, ok := PrincipalFromContext(ctx); ok {
			uid := principal.User.ID
			actor.UserID = &uid
			actor.Name = principal.User.DisplayName
			if actor.Name == "" {
				actor.Name = principal.User.Email
			}
		}

		res, err := svc.TriggerScan(ctx, input.ID, actor)
		if err != nil {
			return nil, mapDiscoveryError(err)
		}
		return &triggerScanOutput{Body: res}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "list-scan-runs",
		Method:      http.MethodGet,
		Path:        "/api/v1/discovery/runs",
		Summary:     "List scan runs",
		Description: "Returns paginated scan execution history with host/port counters and discovery modes.",
		Tags:        []string{"Discovery"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(ctx context.Context, input *listScanRunsInput) (*listScanRunsOutput, error) {
		res, err := svc.ListRuns(ctx, discovery.ListRunsInput{
			ProfileID: input.ProfileID,
			Status:    input.Status,
			Page:      input.Page,
			PageSize:  input.PageSize,
		})
		if err != nil {
			return nil, mapDiscoveryError(err)
		}
		return &listScanRunsOutput{Body: res}, nil
	})

	huma.Register(humaAPI, huma.Operation{
		OperationID: "get-scan-run",
		Method:      http.MethodGet,
		Path:        "/api/v1/discovery/runs/{id}",
		Summary:     "Get scan run detail and findings",
		Description: "Returns a persisted scan run along with all normalized host, port, TLS SAN, and application fingerprint findings.",
		Tags:        []string{"Discovery"},
		Security:    protectedSecurity(auth.ScopeRead),
		Middlewares: huma.Middlewares{requireAuthMiddleware(humaAPI, authSvc, auth.ScopeRead)},
	}, func(ctx context.Context, input *scanRunIDInput) (*scanRunDetailOutput, error) {
		detail, err := svc.GetRunDetail(ctx, input.ID)
		if err != nil {
			return nil, mapDiscoveryError(err)
		}
		return &scanRunDetailOutput{Body: detail}, nil
	})

	registerDiscoveryInboxRoutes(humaAPI, authSvc, svc)
}

func mapDiscoveryError(err error) error {
	switch {
	case errors.Is(err, discovery.ErrNotFound):
		return huma.Error404NotFound(err.Error())
	case errors.Is(err, discovery.ErrConflict), errors.Is(err, discovery.ErrJobOverlap), errors.Is(err, discovery.ErrProfileDisabled):
		return huma.Error409Conflict(err.Error())
	case errors.Is(err, discovery.ErrValidation):
		return huma.Error422UnprocessableEntity(err.Error())
	default:
		return huma.Error500InternalServerError("discovery operation failed", err)
	}
}
