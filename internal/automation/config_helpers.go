package automation

import (
	"errors"
	"fmt"
	"math"
	"net/url"
	"strings"
	"time"
)

var (
	// ErrNotFound indicates a requested automation target does not exist.
	ErrNotFound = errors.New("automation target not found")
	// ErrConflict indicates a unique constraint violation (such as duplicate target name).
	ErrConflict = errors.New("automation target conflict")
	// ErrValidation indicates caller-supplied target configuration or secret input is invalid.
	ErrValidation = errors.New("validation failed")
	// ErrVaultUnavailable indicates the AES-256-GCM secrets vault is missing or has an invalid master key.
	ErrVaultUnavailable = errors.New("secrets vault unavailable")
	// ErrPlanStale indicates desired or remote state changed after a plan was created.
	ErrPlanStale = errors.New("plan is stale")
	// ErrTargetDisabled indicates an automation target is disabled and cannot run Plan or Apply.
	ErrTargetDisabled = errors.New("automation target is disabled")
	// ErrJobOverlap indicates another Plan or Apply job is already active for this target.
	ErrJobOverlap = errors.New("an active automation job is already running for this target")
)

func requiredStringConfig(cfg map[string]any, key string) (string, error) {
	if cfg == nil {
		return "", fmt.Errorf("%w: %s is required", ErrValidation, key)
	}
	raw, exists := cfg[key]
	if !exists || raw == nil {
		return "", fmt.Errorf("%w: %s is required", ErrValidation, key)
	}
	s, ok := raw.(string)
	if !ok {
		return "", fmt.Errorf("%w: %s must be a string", ErrValidation, key)
	}
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return "", fmt.Errorf("%w: %s is required", ErrValidation, key)
	}
	return trimmed, nil
}

func optionalStringConfig(cfg map[string]any, key string) (string, error) {
	if cfg == nil {
		return "", nil
	}
	raw, exists := cfg[key]
	if !exists || raw == nil {
		return "", nil
	}
	s, ok := raw.(string)
	if !ok {
		return "", fmt.Errorf("%w: %s must be a string", ErrValidation, key)
	}
	return strings.TrimSpace(s), nil
}

func optionalBoolConfig(cfg map[string]any, key string) (bool, error) {
	if cfg == nil {
		return false, nil
	}
	raw, exists := cfg[key]
	if !exists || raw == nil {
		return false, nil
	}
	b, ok := raw.(bool)
	if !ok {
		return false, fmt.Errorf("%w: %s must be a boolean", ErrValidation, key)
	}
	return b, nil
}

func optionalIntConfig(cfg map[string]any, key string, fallback int) (int, error) {
	if cfg == nil {
		return fallback, nil
	}
	raw, exists := cfg[key]
	if !exists || raw == nil {
		return fallback, nil
	}
	switch v := raw.(type) {
	case int:
		return v, nil
	case int64:
		return int(v), nil
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) || math.Trunc(v) != v {
			return 0, fmt.Errorf("%w: %s must be an integer", ErrValidation, key)
		}
		return int(v), nil
	default:
		return 0, fmt.Errorf("%w: %s must be an integer", ErrValidation, key)
	}
}

func optionalTimeoutConfig(cfg map[string]any, key string) (int, error) {
	timeoutSec, err := optionalIntConfig(cfg, key, defaultProviderTimeoutSeconds)
	if err != nil {
		return 0, err
	}
	if timeoutSec < 1 || timeoutSec > maxProviderTimeoutSeconds {
		return 0, fmt.Errorf("%w: %s must be between 1 and %d seconds", ErrValidation, key, maxProviderTimeoutSeconds)
	}
	return timeoutSec, nil
}

func validateHTTPURL(fieldName, raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return fmt.Errorf("%w: %s must be a valid http or https URL", ErrValidation, fieldName)
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return fmt.Errorf("%w: %s must use http or https scheme", ErrValidation, fieldName)
	}
	return nil
}

func newConnectionTestFinish() func(ok bool, message string, details map[string]string) ConnectionTestResult {
	started := time.Now().UTC()
	return func(ok bool, message string, details map[string]string) ConnectionTestResult {
		return ConnectionTestResult{
			OK:        ok,
			Message:   message,
			LatencyMS: time.Since(started).Milliseconds(),
			Details:   details,
			CheckedAt: time.Now().UTC(),
		}
	}
}
