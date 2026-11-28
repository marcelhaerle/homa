package automation

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	defaultProviderTimeoutSeconds = 10
	maxProviderTimeoutSeconds     = 120
	maxTestResponseBytes          = 1 << 20
)

// TechnitiumProvider integrates Homa with Technitium DNS Server's HTTP REST API.
type TechnitiumProvider struct {
	baseClient *http.Client
}

// NewTechnitiumProvider creates a Technitium DNS automation provider.
func NewTechnitiumProvider(httpClient *http.Client) *TechnitiumProvider {
	return &TechnitiumProvider{
		baseClient: httpClient,
	}
}

// Descriptor returns metadata and configuration/secret schema for Technitium DNS.
func (p *TechnitiumProvider) Descriptor() ProviderDescriptor {
	return ProviderDescriptor{
		Type:             ProviderTypeTechnitiumDNS,
		DisplayName:      "Technitium DNS",
		Category:         CategoryDNS,
		Description:      "Manage authoritative DNS records via Technitium DNS Server's HTTP REST API while preserving unmanaged entries.",
		SupportsAutoSync: true,
		ConfigFields: []ConfigFieldSchema{
			{
				Key:         "base_url",
				Label:       "Server Base URL",
				Type:        "url",
				Required:    true,
				Placeholder: "http://10.0.10.2:5380",
				Description: "HTTP or HTTPS base URL of your Technitium DNS Server admin console.",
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
				Placeholder: "Enter Technitium API token",
				Description: "Non-expiring API token created in Technitium DNS (Administration → Sessions).",
			},
		},
	}
}

// ValidateConfig validates Technitium DNS target configuration and required credentials.
func (p *TechnitiumProvider) ValidateConfig(config map[string]any, configuredSecrets map[string]bool) error {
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
		return fmt.Errorf("%w: api_token secret is required for Technitium DNS targets", ErrValidation)
	}
	return nil
}

// TestConnection performs a read-only Technitium zones listing call to verify reachability
// and API token authentication without mutating remote DNS state.
func (p *TechnitiumProvider) TestConnection(ctx context.Context, target TargetRuntime) (ConnectionTestResult, error) {
	finish := newConnectionTestFinish()

	baseURLRaw, err := requiredStringConfig(target.Config, "base_url")
	if err != nil {
		return finish(false, err.Error(), nil), nil
	}
	token := strings.TrimSpace(target.Secrets["api_token"])
	if token == "" {
		return finish(false, "API token is missing for this Technitium DNS target.", nil), nil
	}

	skipVerify, _ := optionalBoolConfig(target.Config, "insecure_skip_verify")
	timeoutSec, _ := optionalTimeoutConfig(target.Config, "timeout_seconds")

	parsedBase, err := url.Parse(strings.TrimRight(baseURLRaw, "/"))
	if err != nil {
		return finish(false, "Invalid Technitium base_url.", nil), nil
	}
	endpoint := *parsedBase
	endpoint.Path = strings.TrimRight(parsedBase.Path, "/") + "/api/zones/list"
	q := endpoint.Query()
	q.Set("token", token)
	endpoint.RawQuery = q.Encode()

	client := buildHTTPClient(p.baseClient, time.Duration(timeoutSec)*time.Second, skipVerify)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return finish(false, "Failed to construct Technitium connectivity request.", nil), nil
	}
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return finish(false, fmt.Sprintf("Failed to reach Technitium DNS at %s: %s", parsedBase.Host, sanitizeHTTPError(err, token)), nil), nil
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxTestResponseBytes))
	if err != nil {
		return finish(false, "Connected to Technitium DNS, but failed to read response body.", nil), nil
	}

	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return finish(false, fmt.Sprintf("Technitium DNS rejected authentication (HTTP %d).", resp.StatusCode), map[string]string{
			"http_status": strconv.Itoa(resp.StatusCode),
		}), nil
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return finish(false, fmt.Sprintf("Technitium DNS returned unexpected HTTP status %d.", resp.StatusCode), map[string]string{
			"http_status": strconv.Itoa(resp.StatusCode),
		}), nil
	}

	var envelope struct {
		Status       string `json:"status"`
		ErrorMessage string `json:"errorMessage"`
		Response     struct {
			Zones []json.RawMessage `json:"zones"`
		} `json:"response"`
	}
	if err := json.Unmarshal(bodyBytes, &envelope); err != nil {
		return finish(false, "Technitium DNS responded with invalid JSON; verify the server URL points to Technitium's HTTP API.", map[string]string{
			"http_status": strconv.Itoa(resp.StatusCode),
		}), nil
	}

	switch strings.ToLower(strings.TrimSpace(envelope.Status)) {
	case "ok":
		zoneCount := len(envelope.Response.Zones)
		return finish(
			true,
			fmt.Sprintf("Connected to Technitium DNS (%d zones visible).", zoneCount),
			map[string]string{
				"endpoint":    parsedBase.Host,
				"zones_count": strconv.Itoa(zoneCount),
			},
		), nil
	case "invalid-token":
		msg := strings.TrimSpace(envelope.ErrorMessage)
		if msg == "" {
			msg = "Invalid API token."
		}
		return finish(false, fmt.Sprintf("Authentication failed: %s", msg), map[string]string{
			"api_status": envelope.Status,
		}), nil
	default:
		msg := strings.TrimSpace(envelope.ErrorMessage)
		if msg == "" {
			msg = fmt.Sprintf("API returned status %q.", envelope.Status)
		}
		return finish(false, fmt.Sprintf("Technitium DNS API error: %s", msg), map[string]string{
			"api_status": envelope.Status,
		}), nil
	}
}

// RenderDesiredState implements DesiredStateRenderer (full Technitium planning arrives in Ticket 10).
func (p *TechnitiumProvider) RenderDesiredState(_ context.Context, _ TargetRuntime, _ InventorySnapshot) (DesiredState, error) {
	return DesiredState{}, ErrNotImplemented
}

// InspectRemoteState implements RemoteStateInspector (full Technitium inspection arrives in Ticket 10).
func (p *TechnitiumProvider) InspectRemoteState(_ context.Context, _ TargetRuntime) (RemoteState, error) {
	return RemoteState{}, ErrNotImplemented
}

// ComputePlan implements PlanCalculator (full Technitium diffing arrives in Ticket 10).
func (p *TechnitiumProvider) ComputePlan(_ context.Context, _ TargetRuntime, _ DesiredState, _ RemoteState) (PlanResult, error) {
	return PlanResult{}, ErrNotImplemented
}

// ApplyPlan implements ApplyExecutor (full Technitium apply arrives in Ticket 10).
func (p *TechnitiumProvider) ApplyPlan(_ context.Context, _ TargetRuntime, _ PlanResult, _ func(ProgressEvent)) (ApplyResult, error) {
	return ApplyResult{}, ErrNotImplemented
}

func buildHTTPClient(base *http.Client, timeout time.Duration, skipVerify bool) *http.Client {
	if timeout <= 0 {
		timeout = defaultProviderTimeoutSeconds * time.Second
	}

	var transport http.RoundTripper
	if base != nil && base.Transport != nil {
		if ht, ok := base.Transport.(*http.Transport); ok {
			cloned := ht.Clone()
			if skipVerify {
				if cloned.TLSClientConfig == nil {
					cloned.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
				}
				cloned.TLSClientConfig.InsecureSkipVerify = true // #nosec G402 -- explicit opt-in for homelab self-signed certs
			}
			transport = cloned
		} else {
			transport = base.Transport
		}
	} else {
		cloned := http.DefaultTransport.(*http.Transport).Clone()
		if skipVerify {
			cloned.TLSClientConfig = &tls.Config{
				MinVersion:         tls.VersionTLS12,
				InsecureSkipVerify: true, // #nosec G402 -- explicit opt-in for homelab self-signed certs
			}
		}
		transport = cloned
	}

	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
	}
}

func sanitizeHTTPError(err error, secret string) string {
	var msg string
	var urlErr *url.Error
	if errors.As(err, &urlErr) && urlErr.Err != nil {
		msg = urlErr.Err.Error()
	} else {
		msg = err.Error()
	}
	if secret != "" {
		msg = strings.ReplaceAll(msg, secret, "[redacted]")
		if escaped := url.QueryEscape(secret); escaped != "" && escaped != secret {
			msg = strings.ReplaceAll(msg, escaped, "[redacted]")
		}
	}
	return msg
}
