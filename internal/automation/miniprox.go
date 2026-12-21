package automation

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	miniproxIDPrefix         = "homa-"
	maxMiniproxResponseBytes = 4 << 20 // 4 MiB bounded read for GET /api/v1/routes
)

type miniproxProxyConfig struct {
	Version int             `json:"version"`
	Routes  []miniproxRoute `json:"routes"`
}

type miniproxRoute struct {
	ID          string `json:"id"`
	Host        string `json:"host"`
	UpstreamURL string `json:"upstreamUrl"`
	TLSEnabled  bool   `json:"tlsEnabled"`
	StripPrefix string `json:"stripPrefix,omitempty"`
}

type miniproxErrorResponse struct {
	Error string `json:"error"`
}

// MiniproxProvider integrates Homa with miniprox's Control-Plane HTTP API.
type MiniproxProvider struct {
	baseClient *http.Client
}

// NewMiniproxProvider creates a miniprox reverse-proxy automation provider.
func NewMiniproxProvider(httpClient *http.Client) *MiniproxProvider {
	return &MiniproxProvider{
		baseClient: httpClient,
	}
}

// Descriptor returns metadata and configuration/secret schema for miniprox.
func (p *MiniproxProvider) Descriptor() ProviderDescriptor {
	return ProviderDescriptor{
		Type:             ProviderTypeMiniprox,
		DisplayName:      "miniprox Reverse Proxy",
		Category:         CategoryReverseProxy,
		Description:      "Manage reverse-proxy routes via miniprox's Control-Plane HTTP API while preserving unmanaged routes.",
		SupportsAutoSync: true,
		ConfigFields: []ConfigFieldSchema{
			{
				Key:         "base_url",
				Label:       "Control-Plane Base URL",
				Type:        "url",
				Required:    true,
				Placeholder: "http://10.0.10.4:8080",
				Description: "HTTP or HTTPS base URL of your miniprox Control-Plane API.",
			},
			{
				Key:          "insecure_skip_verify",
				Label:        "Skip TLS Verification",
				Type:         "boolean",
				Required:     false,
				DefaultValue: "false",
				Description:  "Allow self-signed HTTPS certificates on local homelab networks.",
			},
			{
				Key:          "timeout_seconds",
				Label:        "Request Timeout (seconds)",
				Type:         "number",
				Required:     false,
				Placeholder:  "10",
				DefaultValue: "10",
				Description:  "HTTP timeout for API requests (1–120 seconds).",
			},
		},
		SecretFields: []SecretFieldSchema{
			{
				Key:         "api_token",
				Label:       "API Token",
				Multiline:   false,
				Required:    true,
				Placeholder: "Enter miniprox Bearer API token",
				Description: "Bearer token sent in Authorization header for miniprox /api/v1/routes requests.",
			},
		},
	}
}

// ValidateConfig validates miniprox target configuration and required credentials.
func (p *MiniproxProvider) ValidateConfig(config map[string]any, configuredSecrets map[string]bool) error {
	baseURLRaw, err := requiredStringConfig(config, "base_url")
	if err != nil {
		return err
	}
	if err := validateHTTPURL("base_url", baseURLRaw); err != nil {
		return err
	}

	if _, err := optionalBoolConfig(config, "insecure_skip_verify"); err != nil {
		return err
	}
	if _, err := optionalTimeoutConfig(config, "timeout_seconds"); err != nil {
		return err
	}

	if !configuredSecrets["api_token"] {
		return fmt.Errorf("%w: api_token secret is required for miniprox targets", ErrValidation)
	}
	return nil
}

// TestConnection performs a read-only GET /api/v1/routes call to verify reachability
// and Bearer token authentication without mutating remote miniprox state.
func (p *MiniproxProvider) TestConnection(ctx context.Context, target TargetRuntime) (ConnectionTestResult, error) {
	finish := newConnectionTestFinish()

	baseURLRaw, err := requiredStringConfig(target.Config, "base_url")
	if err != nil {
		return finish(false, err.Error(), nil), nil
	}
	if err := validateHTTPURL("base_url", baseURLRaw); err != nil {
		return finish(false, err.Error(), nil), nil
	}
	token := strings.TrimSpace(target.Secrets["api_token"])
	if token == "" {
		return finish(false, "API token is missing for this miniprox target.", nil), nil
	}

	skipVerify, _ := optionalBoolConfig(target.Config, "insecure_skip_verify")
	timeoutSec, err := optionalTimeoutConfig(target.Config, "timeout_seconds")
	if err != nil {
		timeoutSec = defaultProviderTimeoutSeconds
	}

	parsedBase, err := url.Parse(strings.TrimRight(baseURLRaw, "/"))
	if err != nil {
		return finish(false, "Invalid miniprox base_url.", nil), nil
	}
	endpoint := *parsedBase
	endpoint.Path = strings.TrimRight(parsedBase.Path, "/") + "/api/v1/routes"

	client := buildHTTPClient(p.baseClient, time.Duration(timeoutSec)*time.Second, skipVerify)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return finish(false, "Failed to construct miniprox connectivity request.", nil), nil
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return finish(false, fmt.Sprintf("Failed to reach miniprox at %s: %s", parsedBase.Host, sanitizeHTTPError(err, token)), nil), nil
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxTestResponseBytes))
	if err != nil {
		return finish(false, "Connected to miniprox, but failed to read response body.", nil), nil
	}

	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return finish(false, formatMiniproxHTTPError(
			fmt.Sprintf("miniprox rejected authentication (HTTP %d)", resp.StatusCode),
			bodyBytes,
			token,
		), map[string]string{
			"http_status": strconv.Itoa(resp.StatusCode),
		}), nil
	}

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return finish(false, formatMiniproxHTTPError(
			fmt.Sprintf("miniprox returned unexpected HTTP status %d", resp.StatusCode),
			bodyBytes,
			token,
		), map[string]string{
			"http_status": strconv.Itoa(resp.StatusCode),
		}), nil
	}

	var cfg miniproxProxyConfig
	if err := json.Unmarshal(bodyBytes, &cfg); err != nil {
		return finish(false, "miniprox responded with invalid JSON; verify the base URL points to miniprox's Control-Plane API.", map[string]string{
			"http_status": strconv.Itoa(resp.StatusCode),
		}), nil
	}

	routeCount := len(cfg.Routes)
	return finish(
		true,
		fmt.Sprintf("Connected to miniprox Reverse Proxy (%d routes visible).", routeCount),
		map[string]string{
			"endpoint":     parsedBase.Host,
			"routes_count": strconv.Itoa(routeCount),
		},
	), nil
}

// RenderDesiredState converts the reverse_proxy inventory snapshot into validated, deterministic
// miniprox routes with IDs prefixed by "homa-". Disabled routes and routes with no resolved
// upstream are skipped, matching Caddy's behavior.
func (p *MiniproxProvider) RenderDesiredState(_ context.Context, _ TargetRuntime, snapshot InventorySnapshot) (DesiredState, error) {
	rawRoutes := extractMapSlice(snapshot.Data, "routes")
	routes := make([]miniproxRoute, 0, len(rawRoutes))

	for _, raw := range rawRoutes {
		enabled, _ := optionalBoolConfig(raw, "enabled")
		if !enabled {
			continue
		}

		upstream := strings.TrimSpace(stringFromMap(raw, "upstream"))
		if upstream == "" {
			continue
		}

		hostname := normalizeMiniproxHost(stringFromMap(raw, "hostname"))
		routeID := strings.TrimSpace(stringFromMap(raw, "route_id"))
		if routeID == "" {
			return DesiredState{}, fmt.Errorf("%w: proxy route %q is missing route_id", ErrValidation, hostname)
		}
		if hostname == "" {
			return DesiredState{}, fmt.Errorf("%w: proxy route %q is missing hostname", ErrValidation, routeID)
		}

		tlsMode := strings.ToLower(strings.TrimSpace(stringFromMap(raw, "tls_mode")))
		var tlsEnabled bool
		switch tlsMode {
		case "auto":
			tlsEnabled = true
		case "off":
			tlsEnabled = false
		default:
			return DesiredState{}, fmt.Errorf(
				"%w: proxy route %q uses unsupported tls_mode %q for miniprox (supported: auto, off)",
				ErrValidation, hostname, tlsMode,
			)
		}

		customDirectives := strings.TrimSpace(stringFromMap(raw, "custom_directives"))
		if customDirectives != "" {
			return DesiredState{}, fmt.Errorf(
				"%w: proxy route %q has non-empty custom_directives, which are not supported by miniprox",
				ErrValidation, hostname,
			)
		}

		if err := validateMiniproxUpstream(hostname, upstream); err != nil {
			return DesiredState{}, err
		}

		routes = append(routes, miniproxRoute{
			ID:          miniproxIDPrefix + routeID,
			Host:        hostname,
			UpstreamURL: upstream,
			TLSEnabled:  tlsEnabled,
		})
	}

	sortMiniproxRoutes(routes)

	resources := make([]map[string]any, 0, len(routes))
	for _, r := range routes {
		resources = append(resources, r.toResourceMap())
	}

	checksum := computeCanonicalChecksum(map[string]any{
		"format": "miniprox_routes",
		"routes": routes,
	})

	return DesiredState{
		Format:    "miniprox_routes",
		Resources: resources,
		Checksum:  checksum,
		Metadata: map[string]any{
			"route_count": len(routes),
		},
	}, nil
}

// InspectRemoteState calls GET /api/v1/routes with Bearer authentication, partitions routes
// into Homa-managed ("homa-*") and unmanaged entries, preserves remote version in Metadata,
// and computes RemoteState.Checksum over the entire canonical remote ProxyConfig.
func (p *MiniproxProvider) InspectRemoteState(ctx context.Context, target TargetRuntime) (RemoteState, error) {
	cfg, err := p.fetchProxyConfig(ctx, target)
	if err != nil {
		return RemoteState{}, err
	}

	managed := make([]map[string]any, 0)
	unmanaged := make([]map[string]any, 0)
	normalizedAll := make([]miniproxRoute, 0, len(cfg.Routes))

	for _, raw := range cfg.Routes {
		norm := raw
		norm.Host = normalizeMiniproxHost(raw.Host)
		normalizedAll = append(normalizedAll, norm)

		if isMiniproxManagedID(raw.ID) {
			managed = append(managed, norm.toResourceMap())
		} else {
			unmanaged = append(unmanaged, norm.toResourceMap())
		}
	}

	sortMiniproxRoutes(normalizedAll)

	checksum := computeCanonicalChecksum(map[string]any{
		"version": cfg.Version,
		"routes":  normalizedAll,
	})

	return RemoteState{
		Format:             "miniprox_routes",
		Resources:          managed,
		UnmanagedResources: unmanaged,
		Checksum:           checksum,
		FetchedAt:          time.Now().UTC(),
		Metadata: map[string]any{
			"version": cfg.Version,
		},
	}, nil
}

// ComputePlan compares desired Homa-managed routes against remote "homa-*" routes.
// It rejects case-insensitive hostname collisions with unmanaged remote routes,
// matches managed pairs by miniprox route ID first (falling back to case-insensitive
// host), and flags external drift when remote "homa-*" routes diverge from last_applied.
func (p *MiniproxProvider) ComputePlan(_ context.Context, target TargetRuntime, desired DesiredState, remote RemoteState) (PlanResult, error) {
	desiredRoutes := miniproxRoutesFromMaps(desired.Resources)
	remoteManaged := miniproxRoutesFromMaps(remote.Resources)
	remoteUnmanaged := miniproxRoutesFromMaps(remote.UnmanagedResources)

	unmanagedByHost := make(map[string]miniproxRoute, len(remoteUnmanaged))
	for _, ur := range remoteUnmanaged {
		unmanagedByHost[normalizeMiniproxHost(ur.Host)] = ur
	}
	for _, dr := range desiredRoutes {
		dh := normalizeMiniproxHost(dr.Host)
		if ur, collides := unmanagedByHost[dh]; collides {
			return PlanResult{}, fmt.Errorf(
				"%w: proxy route hostname %q conflicts with unmanaged miniprox route %q",
				ErrConflict, dh, ur.ID,
			)
		}
	}

	lastAppliedRoutes := miniproxRoutesFromMaps(extractMapSlice(target.Scope, "last_applied"))
	lastAppliedByID := make(map[string]miniproxRoute, len(lastAppliedRoutes))
	for _, lr := range lastAppliedRoutes {
		lastAppliedByID[lr.ID] = lr
	}

	// Index remote Homa-managed routes by ID and lowercase host for matching.
	matchedRemote := make([]bool, len(remoteManaged))
	remoteByID := make(map[string]int, len(remoteManaged))
	for i, rr := range remoteManaged {
		remoteByID[rr.ID] = i
	}

	var changes []ResourceChange
	var summary PlanSummary

	for _, dr := range desiredRoutes {
		matchIdx := -1
		if idx, ok := remoteByID[dr.ID]; ok && !matchedRemote[idx] {
			matchIdx = idx
		} else {
			desiredHost := normalizeMiniproxHost(dr.Host)
			for i, rr := range remoteManaged {
				if matchedRemote[i] {
					continue
				}
				if normalizeMiniproxHost(rr.Host) == desiredHost {
					matchIdx = i
					break
				}
			}
		}

		if matchIdx == -1 {
			summary.Creates++
			_, externallyDeleted := lastAppliedByID[dr.ID]
			createSummary := fmt.Sprintf("Create route %s → %s (TLS: %s)", dr.Host, dr.UpstreamURL, miniproxTLSMode(dr.TLSEnabled))
			if externallyDeleted {
				summary.Drifts++
				createSummary = fmt.Sprintf("Drift: recreate externally deleted route %s → %s (TLS: %s)", dr.Host, dr.UpstreamURL, miniproxTLSMode(dr.TLSEnabled))
			}
			changes = append(changes, ResourceChange{
				Action:        ActionCreate,
				ResourceType:  "proxy_route",
				ResourceKey:   dr.Host,
				Summary:       createSummary,
				After:         dr.toResourceMap(),
				ExternalDrift: externallyDeleted,
			})
			continue
		}

		matchedRemote[matchIdx] = true
		rr := remoteManaged[matchIdx]

		if miniproxRoutesEqual(dr, rr) {
			summary.NoOps++
			changes = append(changes, ResourceChange{
				Action:       ActionNoOp,
				ResourceType: "proxy_route",
				ResourceKey:  dr.Host,
				Summary:      fmt.Sprintf("Route %s is in sync", dr.Host),
				Before:       rr.toResourceMap(),
				After:        dr.toResourceMap(),
			})
			continue
		}

		summary.Updates++
		resourceKey := dr.Host
		if normalizeMiniproxHost(rr.Host) != normalizeMiniproxHost(dr.Host) {
			resourceKey = dr.ID
		}
		lastApplied, hadPrev := lastAppliedByID[dr.ID]
		isDrift := rr.StripPrefix != "" || (hadPrev && !miniproxRoutesEqual(lastApplied, rr))
		updateSummary := formatMiniproxUpdateSummary(rr, dr)
		if isDrift {
			summary.Drifts++
			updateSummary = "Drift: " + updateSummary
		}
		changes = append(changes, ResourceChange{
			Action:        ActionUpdate,
			ResourceType:  "proxy_route",
			ResourceKey:   resourceKey,
			Summary:       updateSummary,
			Before:        rr.toResourceMap(),
			After:         dr.toResourceMap(),
			ExternalDrift: isDrift,
		})
	}

	for i, rr := range remoteManaged {
		if matchedRemote[i] {
			continue
		}
		summary.Deletes++
		changes = append(changes, ResourceChange{
			Action:       ActionDelete,
			ResourceType: "proxy_route",
			ResourceKey:  rr.Host,
			Summary:      fmt.Sprintf("Delete route %s (%s)", rr.Host, rr.UpstreamURL),
			Before:       rr.toResourceMap(),
		})
	}

	unmanagedChanges := make([]ResourceChange, 0, len(remoteUnmanaged))
	for _, ur := range remoteUnmanaged {
		summary.Unmanaged++
		unmanagedChanges = append(unmanagedChanges, ResourceChange{
			Action:       ActionUnmanaged,
			ResourceType: "proxy_route",
			ResourceKey:  ur.Host,
			Summary:      fmt.Sprintf("Unmanaged route %s → %s (ID: %s)", ur.Host, ur.UpstreamURL, ur.ID),
			Before:       ur.toResourceMap(),
		})
	}

	if changes == nil {
		changes = []ResourceChange{}
	}

	return PlanResult{
		Changes:         changes,
		Unmanaged:       unmanagedChanges,
		HasChanges:      summary.Creates > 0 || summary.Updates > 0 || summary.Deletes > 0,
		HasDrift:        summary.Drifts > 0,
		DesiredChecksum: desired.Checksum,
		RemoteChecksum:  remote.Checksum,
		Summary:         summary,
	}, nil
}

// ApplyPlan executes a single atomic PUT /api/v1/routes containing preserved unmanaged routes
// and the desired Homa-managed routes, preserving remote version (defaulting to 1 if 0).
// When the plan has no actionable changes, ApplyPlan skips mutation immediately.
func (p *MiniproxProvider) ApplyPlan(ctx context.Context, target TargetRuntime, plan PlanResult, emit func(ProgressEvent)) (ApplyResult, error) {
	actionable := make([]ResourceChange, 0)
	desiredManaged := make([]miniproxRoute, 0)

	for _, ch := range plan.Changes {
		switch ch.Action {
		case ActionCreate, ActionUpdate:
			actionable = append(actionable, ch)
			if ch.After != nil {
				desiredManaged = append(desiredManaged, miniproxRouteFromMap(ch.After))
			}
		case ActionDelete:
			actionable = append(actionable, ch)
		case ActionNoOp:
			if ch.After != nil {
				desiredManaged = append(desiredManaged, miniproxRouteFromMap(ch.After))
			}
		}
	}

	if len(actionable) == 0 {
		emitProgress(emit, "info", "", "No route changes to apply; skipping PUT /api/v1/routes.", 0, 0)
		return ApplyResult{
			Applied:        0,
			Failed:         0,
			Changes:        []ResourceChange{},
			RemoteChecksum: plan.RemoteChecksum,
		}, nil
	}

	emitProgress(emit, "info", "", "Fetching current miniprox configuration before atomic PUT.", 0, len(actionable))
	currentCfg, err := p.fetchProxyConfig(ctx, target)
	if err != nil {
		return ApplyResult{Failed: len(actionable)}, err
	}

	merged := make([]miniproxRoute, 0, len(currentCfg.Routes)+len(desiredManaged))
	for _, r := range currentCfg.Routes {
		if !isMiniproxManagedID(r.ID) {
			merged = append(merged, r)
		}
	}
	merged = append(merged, desiredManaged...)
	sortMiniproxRoutes(merged)

	targetVersion := currentCfg.Version
	if targetVersion == 0 {
		targetVersion = 1
	}

	payload := miniproxProxyConfig{
		Version: targetVersion,
		Routes:  merged,
	}

	emitProgress(
		emit,
		"info",
		"",
		fmt.Sprintf("Sending atomic PUT /api/v1/routes (%d total routes, version %d).", len(merged), targetVersion),
		0,
		len(actionable),
	)

	if err := p.putProxyConfig(ctx, target, payload); err != nil {
		emitProgress(emit, "error", "", err.Error(), 0, len(actionable))
		return ApplyResult{Failed: len(actionable)}, err
	}

	emitProgress(
		emit,
		"info",
		"",
		fmt.Sprintf("Applied %d route change(s) atomically via PUT /api/v1/routes.", len(actionable)),
		len(actionable),
		len(actionable),
	)

	return ApplyResult{
		Applied: len(actionable),
		Failed:  0,
		Changes: actionable,
	}, nil
}

func (p *MiniproxProvider) fetchProxyConfig(ctx context.Context, target TargetRuntime) (miniproxProxyConfig, error) {
	endpoint, token, client, err := p.buildRequestParams(target)
	if err != nil {
		return miniproxProxyConfig{}, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return miniproxProxyConfig{}, fmt.Errorf("build miniprox GET request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return miniproxProxyConfig{}, fmt.Errorf("reach miniprox at %s: %s", endpoint.Host, sanitizeHTTPError(err, token))
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxMiniproxResponseBytes))
	if err != nil {
		return miniproxProxyConfig{}, fmt.Errorf("read miniprox GET response: %w", err)
	}

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return miniproxProxyConfig{}, fmt.Errorf("%s", formatMiniproxHTTPError(
			fmt.Sprintf("miniprox GET /api/v1/routes returned HTTP %d", resp.StatusCode),
			bodyBytes,
			token,
		))
	}

	var cfg miniproxProxyConfig
	if err := json.Unmarshal(bodyBytes, &cfg); err != nil {
		return miniproxProxyConfig{}, fmt.Errorf("decode miniprox ProxyConfig JSON: %w", err)
	}
	if cfg.Routes == nil {
		cfg.Routes = []miniproxRoute{}
	}
	return cfg, nil
}

func (p *MiniproxProvider) putProxyConfig(ctx context.Context, target TargetRuntime, cfg miniproxProxyConfig) error {
	endpoint, token, client, err := p.buildRequestParams(target)
	if err != nil {
		return err
	}

	body, err := json.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("marshal miniprox ProxyConfig: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPut, endpoint.String(), bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("build miniprox PUT request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("send miniprox PUT /api/v1/routes to %s: %s", endpoint.Host, sanitizeHTTPError(err, token))
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxTestResponseBytes))
	if err != nil {
		return fmt.Errorf("read miniprox PUT response: %w", err)
	}

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("%s", formatMiniproxHTTPError(
			fmt.Sprintf("miniprox PUT /api/v1/routes returned HTTP %d", resp.StatusCode),
			bodyBytes,
			token,
		))
	}
	return nil
}

func (p *MiniproxProvider) buildRequestParams(target TargetRuntime) (url.URL, string, *http.Client, error) {
	baseURLRaw, err := requiredStringConfig(target.Config, "base_url")
	if err != nil {
		return url.URL{}, "", nil, err
	}
	if err := validateHTTPURL("base_url", baseURLRaw); err != nil {
		return url.URL{}, "", nil, err
	}
	token := strings.TrimSpace(target.Secrets["api_token"])
	if token == "" {
		return url.URL{}, "", nil, fmt.Errorf("%w: api_token secret is required for miniprox targets", ErrValidation)
	}

	skipVerify, _ := optionalBoolConfig(target.Config, "insecure_skip_verify")
	timeoutSec, err := optionalTimeoutConfig(target.Config, "timeout_seconds")
	if err != nil {
		timeoutSec = defaultProviderTimeoutSeconds
	}

	parsedBase, err := url.Parse(strings.TrimRight(baseURLRaw, "/"))
	if err != nil {
		return url.URL{}, "", nil, fmt.Errorf("%w: invalid miniprox base_url", ErrValidation)
	}
	endpoint := *parsedBase
	endpoint.Path = strings.TrimRight(parsedBase.Path, "/") + "/api/v1/routes"

	client := buildHTTPClient(p.baseClient, time.Duration(timeoutSec)*time.Second, skipVerify)
	return endpoint, token, client, nil
}

func validateMiniproxUpstream(hostname, raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return fmt.Errorf("%w: proxy route %q has invalid upstreamUrl %q (must be a valid http or https URL)", ErrValidation, hostname, raw)
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return fmt.Errorf("%w: proxy route %q has unsupported upstreamUrl scheme %q (must be http or https)", ErrValidation, hostname, parsed.Scheme)
	}
	if parsed.User != nil {
		return fmt.Errorf("%w: proxy route %q has upstreamUrl with embedded credentials, which are not allowed by miniprox", ErrValidation, hostname)
	}
	return nil
}

func normalizeMiniproxHost(raw string) string {
	return strings.ToLower(strings.TrimSuffix(strings.TrimSpace(raw), "."))
}

func isMiniproxManagedID(id string) bool {
	return strings.HasPrefix(id, miniproxIDPrefix)
}

func miniproxTLSMode(tlsEnabled bool) string {
	if tlsEnabled {
		return "auto"
	}
	return "off"
}

func (r miniproxRoute) toResourceMap() map[string]any {
	m := map[string]any{
		"miniprox_id": r.ID,
		"hostname":    r.Host,
		"upstream":    r.UpstreamURL,
		"tls_mode":    miniproxTLSMode(r.TLSEnabled),
	}
	if strings.HasPrefix(r.ID, miniproxIDPrefix) {
		m["route_id"] = strings.TrimPrefix(r.ID, miniproxIDPrefix)
	}
	if r.StripPrefix != "" {
		m["strip_prefix"] = r.StripPrefix
	}
	return m
}

func miniproxRouteFromMap(m map[string]any) miniproxRoute {
	id := strings.TrimSpace(stringFromMap(m, "miniprox_id"))
	if id == "" {
		if routeID := strings.TrimSpace(stringFromMap(m, "route_id")); routeID != "" {
			id = miniproxIDPrefix + routeID
		}
	}
	tlsMode := strings.ToLower(strings.TrimSpace(stringFromMap(m, "tls_mode")))
	return miniproxRoute{
		ID:          id,
		Host:        normalizeMiniproxHost(stringFromMap(m, "hostname")),
		UpstreamURL: strings.TrimSpace(stringFromMap(m, "upstream")),
		TLSEnabled:  tlsMode == "auto",
		StripPrefix: strings.TrimSpace(stringFromMap(m, "strip_prefix")),
	}
}

func miniproxRoutesFromMaps(items []map[string]any) []miniproxRoute {
	routes := make([]miniproxRoute, 0, len(items))
	for _, m := range items {
		routes = append(routes, miniproxRouteFromMap(m))
	}
	sortMiniproxRoutes(routes)
	return routes
}

func miniproxRoutesEqual(desired, remote miniproxRoute) bool {
	return normalizeMiniproxHost(desired.Host) == normalizeMiniproxHost(remote.Host) &&
		desired.UpstreamURL == remote.UpstreamURL &&
		desired.TLSEnabled == remote.TLSEnabled &&
		desired.StripPrefix == remote.StripPrefix
}

func sortMiniproxRoutes(routes []miniproxRoute) {
	sort.Slice(routes, func(i, j int) bool {
		if routes[i].ID != routes[j].ID {
			return routes[i].ID < routes[j].ID
		}
		return routes[i].Host < routes[j].Host
	})
}

func formatMiniproxUpdateSummary(before, after miniproxRoute) string {
	if normalizeMiniproxHost(before.Host) != normalizeMiniproxHost(after.Host) {
		return fmt.Sprintf(
			"Rename route %s → %s (%s, TLS: %s)",
			before.Host, after.Host, after.UpstreamURL, miniproxTLSMode(after.TLSEnabled),
		)
	}
	if before.StripPrefix != after.StripPrefix {
		return fmt.Sprintf(
			"Update route %s: remove external stripPrefix %q (%s, TLS: %s)",
			after.Host, before.StripPrefix, after.UpstreamURL, miniproxTLSMode(after.TLSEnabled),
		)
	}
	return fmt.Sprintf(
		"Update route %s: %s (TLS: %s) → %s (TLS: %s)",
		after.Host,
		before.UpstreamURL, miniproxTLSMode(before.TLSEnabled),
		after.UpstreamURL, miniproxTLSMode(after.TLSEnabled),
	)
}

func formatMiniproxHTTPError(prefix string, body []byte, token string) string {
	detail := extractMiniproxError(body, token)
	if detail != "" {
		return fmt.Sprintf("%s: %s", prefix, detail)
	}
	return prefix + "."
}

func extractMiniproxError(body []byte, token string) string {
	var errResp miniproxErrorResponse
	if err := json.Unmarshal(body, &errResp); err != nil {
		return ""
	}
	msg := strings.TrimSpace(errResp.Error)
	if msg == "" {
		return ""
	}
	return redactSecret(msg, token)
}
