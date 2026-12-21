package automation

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type miniproxProxyConfig struct {
	Version int               `json:"version"`
	Routes  []json.RawMessage `json:"routes"`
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

// RenderDesiredState is stubbed until Ticket 02 implements miniprox route planning and sync.
func (p *MiniproxProvider) RenderDesiredState(_ context.Context, _ TargetRuntime, _ InventorySnapshot) (DesiredState, error) {
	return DesiredState{}, ErrNotImplemented
}

// InspectRemoteState is stubbed until Ticket 02 implements miniprox route planning and sync.
func (p *MiniproxProvider) InspectRemoteState(_ context.Context, _ TargetRuntime) (RemoteState, error) {
	return RemoteState{}, ErrNotImplemented
}

// ComputePlan is stubbed until Ticket 02 implements miniprox route planning and sync.
func (p *MiniproxProvider) ComputePlan(_ context.Context, _ TargetRuntime, _ DesiredState, _ RemoteState) (PlanResult, error) {
	return PlanResult{}, ErrNotImplemented
}

// ApplyPlan is stubbed until Ticket 02 implements miniprox route planning and sync.
func (p *MiniproxProvider) ApplyPlan(_ context.Context, _ TargetRuntime, _ PlanResult, _ func(ProgressEvent)) (ApplyResult, error) {
	return ApplyResult{}, ErrNotImplemented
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
