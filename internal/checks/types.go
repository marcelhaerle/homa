package checks

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Domain errors returned by Service.
var (
	ErrNotFound     = errors.New("check not found")
	ErrInvalidInput = errors.New("invalid check input")
)

// CheckType identifies the probe protocol for a Check.
type CheckType string

// Supported Check probe types.
const (
	CheckTypeHTTP CheckType = "http"
	CheckTypeTCP  CheckType = "tcp"
)

// HealthState represents the derived Health of a Check.
type HealthState string

// Supported Check Health states.
const (
	HealthUnknown   HealthState = "unknown"
	HealthHealthy   HealthState = "healthy"
	HealthUnhealthy HealthState = "unhealthy"
)

// Default and bounding values for Check configuration.
const (
	MinIntervalSeconds      = 10
	MaxIntervalSeconds      = 86400
	DefaultIntervalSeconds  = 60
	MinTimeoutSeconds       = 1
	MaxTimeoutSeconds       = 300
	DefaultTimeoutSeconds   = 10
	DefaultFailureThreshold = 3
	DefaultSuccessThreshold = 2
	MaxThreshold            = 100
	MaxNameLength           = 120
	MaxTargetLength         = 2048
)

// GapReasonHomaDowntime marks a no-data gap caused by Homa not running.
const GapReasonHomaDowntime = "homa_downtime"

// Condition is one typed criterion evaluated against a Check run.
// All Conditions on a Check must pass (AND semantics).
type Condition struct {
	Field    string `json:"field" doc:"Condition field (http: status, response_time_ms, body; tcp: connected, response_time_ms)"`
	Operator string `json:"operator" doc:"Comparison operator (eq, ne, lt, lte, gt, gte, contains, not_contains)"`
	Value    string `json:"value" doc:"Expected value (e.g. 200, 2xx, 500, ok, true)"`
}

// ConditionResult captures the evaluation of one Condition during a Check run.
type ConditionResult struct {
	Field    string `json:"field" doc:"Evaluated Condition field"`
	Operator string `json:"operator" doc:"Comparison operator"`
	Expected string `json:"expected" doc:"Configured expected value"`
	Observed string `json:"observed" doc:"Observed value from the probe"`
	Passed   bool   `json:"passed" doc:"Whether this Condition passed"`
}

// Check is a first-class monitoring Entity with its configuration and derived Health.
type Check struct {
	ID                   string      `json:"id" doc:"Unique Check identifier"`
	Name                 string      `json:"name" doc:"Human-readable Check name"`
	Type                 CheckType   `json:"type" doc:"Check probe type (http or tcp)"`
	Target               string      `json:"target" doc:"Probe target (URL for http, host:port for tcp)"`
	HTTPMethod           string      `json:"http_method,omitempty" doc:"HTTP request method (for http Checks)"`
	IntervalSeconds      int         `json:"interval_seconds" doc:"Execution interval in seconds (minimum 10)"`
	TimeoutSeconds       int         `json:"timeout_seconds" doc:"Per-run timeout in seconds"`
	Conditions           []Condition `json:"conditions" doc:"Typed Conditions that must all pass (AND)"`
	FailureThreshold     int         `json:"failure_threshold" doc:"Consecutive failures required to flip Health to unhealthy"`
	SuccessThreshold     int         `json:"success_threshold" doc:"Consecutive successes required to flip Health back to healthy"`
	Enabled              bool        `json:"enabled" doc:"Whether the runner executes this Check"`
	Notes                string      `json:"notes,omitempty" doc:"Markdown documentation Notes"`
	Health               HealthState `json:"health" doc:"Derived Health state (unknown, healthy, unhealthy)"`
	ConsecutiveFailures  int         `json:"consecutive_failures" doc:"Current consecutive failed runs"`
	ConsecutiveSuccesses int         `json:"consecutive_successes" doc:"Current consecutive passing runs"`
	LastRunAt            *time.Time  `json:"last_run_at,omitempty" doc:"Timestamp of the most recent Check run"`
	LastStateChangeAt    *time.Time  `json:"last_state_change_at,omitempty" doc:"Timestamp of the most recent Health transition"`
	LastResponseTimeMS   *int64      `json:"last_response_time_ms,omitempty" doc:"Response time in milliseconds of the most recent run"`
	LastPassed           *bool       `json:"last_passed,omitempty" doc:"Whether the most recent run passed"`
	LastError            string      `json:"last_error,omitempty" doc:"Error message from the most recent run, if any"`
	CreatedAt            time.Time   `json:"created_at" doc:"Creation timestamp"`
	UpdatedAt            time.Time   `json:"updated_at" doc:"Last modification timestamp"`
}

// CheckResult is the recorded outcome of one execution of a Check.
type CheckResult struct {
	ID               string            `json:"id" doc:"Unique Check Result identifier"`
	CheckID          string            `json:"check_id" doc:"Parent Check identifier"`
	CheckedAt        time.Time         `json:"checked_at" doc:"Execution timestamp"`
	Passed           bool              `json:"passed" doc:"Whether all Conditions passed"`
	ResponseTimeMS   int64             `json:"response_time_ms" doc:"Probe response time in milliseconds"`
	StatusCode       *int              `json:"status_code,omitempty" doc:"HTTP status code, if applicable"`
	ErrorMessage     string            `json:"error_message,omitempty" doc:"Transport or timeout error message, if any"`
	ConditionResults []ConditionResult `json:"condition_results" doc:"Per-Condition evaluation results"`
}

// CheckStateTransition records a Health state flip for a Check.
type CheckStateTransition struct {
	ID         string      `json:"id" doc:"Unique state transition identifier"`
	CheckID    string      `json:"check_id" doc:"Parent Check identifier"`
	FromHealth HealthState `json:"from_health" doc:"Previous Health state"`
	ToHealth   HealthState `json:"to_health" doc:"New Health state"`
	OccurredAt time.Time   `json:"occurred_at" doc:"Timestamp when the transition occurred"`
	Reason     string      `json:"reason,omitempty" doc:"Human-readable transition reason"`
}

// CheckGap records a no-data interval such as Homa downtime.
type CheckGap struct {
	ID        string    `json:"id" doc:"Unique gap identifier"`
	CheckID   string    `json:"check_id" doc:"Parent Check identifier"`
	StartedAt time.Time `json:"started_at" doc:"Start of the no-data gap"`
	EndedAt   time.Time `json:"ended_at" doc:"End of the no-data gap"`
	Reason    string    `json:"reason" doc:"Reason for the no-data gap (e.g. homa_downtime)"`
}

// CheckListResult is a paginated list of Checks.
type CheckListResult struct {
	Items    []Check `json:"items" doc:"Checks matching the query"`
	Total    int     `json:"total" doc:"Total matching Checks"`
	Page     int     `json:"page" doc:"Current 1-indexed page number"`
	PageSize int     `json:"page_size" doc:"Items per page"`
}

// CheckResultListResult is a paginated list of Check Results for a Check.
type CheckResultListResult struct {
	Items  []CheckResult `json:"items" doc:"Check Results, newest first"`
	Total  int           `json:"total" doc:"Total recorded Check Results"`
	Limit  int           `json:"limit" doc:"Requested page limit"`
	Offset int           `json:"offset" doc:"Requested offset"`
}

// CheckHistoryResult returns persisted Health state transitions and no-data gaps.
type CheckHistoryResult struct {
	Transitions []CheckStateTransition `json:"transitions" doc:"Health state transitions, newest first"`
	Gaps        []CheckGap             `json:"gaps" doc:"No-data gaps (such as Homa downtime), newest first"`
}

// RunCheckOutput returns the recorded Check Result and updated Check state after a run-now trigger.
type RunCheckOutput struct {
	Check  Check       `json:"check" doc:"Updated Check with latest Health and counters"`
	Result CheckResult `json:"result" doc:"Recorded Check Result from this run"`
}

// SearchCheckHit is a lightweight Check result returned by global search.
type SearchCheckHit struct {
	ID     string      `json:"id" doc:"Unique Check identifier"`
	Name   string      `json:"name" doc:"Check name"`
	Type   CheckType   `json:"type" doc:"Check probe type"`
	Target string      `json:"target" doc:"Probe target"`
	Health HealthState `json:"health" doc:"Derived Health state"`
}

// CreateCheckInput contains fields for creating a new Check.
type CreateCheckInput struct {
	Name             string
	Type             string
	Target           string
	HTTPMethod       string
	IntervalSeconds  int
	TimeoutSeconds   int
	Conditions       []Condition
	FailureThreshold int
	SuccessThreshold int
	Enabled          *bool
	Notes            string
}

// UpdateCheckInput contains optional fields for patching an existing Check.
type UpdateCheckInput struct {
	Name             *string
	Type             *string
	Target           *string
	HTTPMethod       *string
	IntervalSeconds  *int
	TimeoutSeconds   *int
	Conditions       *[]Condition
	FailureThreshold *int
	SuccessThreshold *int
	Enabled          *bool
	Notes            *string
}

// ListChecksInput defines filtering, sorting, and pagination options for listing Checks.
type ListChecksInput struct {
	Search   string
	Type     string
	Health   string
	SortBy   string
	SortDir  string
	Page     int
	PageSize int
}

// DefaultConditions returns the sensible default Condition list for a CheckType.
func DefaultConditions(t CheckType) []Condition {
	switch t {
	case CheckTypeHTTP:
		return []Condition{{Field: "status", Operator: "eq", Value: "2xx"}}
	case CheckTypeTCP:
		return []Condition{{Field: "connected", Operator: "eq", Value: "true"}}
	default:
		return nil
	}
}

var allowedHTTPMethods = map[string]struct{}{
	"GET":     {},
	"HEAD":    {},
	"POST":    {},
	"PUT":     {},
	"PATCH":   {},
	"DELETE":  {},
	"OPTIONS": {},
}

func validateName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", fmt.Errorf("%w: name is required", ErrInvalidInput)
	}
	if len(name) > MaxNameLength {
		return "", fmt.Errorf("%w: name must be at most %d characters", ErrInvalidInput, MaxNameLength)
	}
	return name, nil
}

func validateCheckType(raw string) (CheckType, error) {
	t := CheckType(strings.ToLower(strings.TrimSpace(raw)))
	switch t {
	case CheckTypeHTTP, CheckTypeTCP:
		return t, nil
	default:
		return "", fmt.Errorf("%w: unsupported check type %q (must be http or tcp)", ErrInvalidInput, raw)
	}
}

func validateTarget(checkType CheckType, raw string) (string, error) {
	target := strings.TrimSpace(raw)
	if target == "" {
		return "", fmt.Errorf("%w: target is required", ErrInvalidInput)
	}
	if len(target) > MaxTargetLength {
		return "", fmt.Errorf("%w: target must be at most %d characters", ErrInvalidInput, MaxTargetLength)
	}

	switch checkType {
	case CheckTypeHTTP:
		u, err := url.Parse(target)
		if err != nil {
			return "", fmt.Errorf("%w: invalid HTTP target URL: %w", ErrInvalidInput, err)
		}
		scheme := strings.ToLower(u.Scheme)
		if scheme != "http" && scheme != "https" {
			return "", fmt.Errorf("%w: HTTP target must use http:// or https:// scheme", ErrInvalidInput)
		}
		if strings.TrimSpace(u.Host) == "" {
			return "", fmt.Errorf("%w: HTTP target must include a host", ErrInvalidInput)
		}
		return target, nil
	case CheckTypeTCP:
		host, portStr, err := net.SplitHostPort(target)
		if err != nil {
			return "", fmt.Errorf("%w: TCP target must be in host:port format", ErrInvalidInput)
		}
		if strings.TrimSpace(host) == "" {
			return "", fmt.Errorf("%w: TCP target host is required", ErrInvalidInput)
		}
		port, err := strconv.Atoi(portStr)
		if err != nil || port < 1 || port > 65535 {
			return "", fmt.Errorf("%w: TCP target port must be between 1 and 65535", ErrInvalidInput)
		}
		return target, nil
	default:
		return "", fmt.Errorf("%w: unsupported check type %q", ErrInvalidInput, checkType)
	}
}

func validateHTTPMethod(checkType CheckType, raw string) (string, error) {
	method := strings.ToUpper(strings.TrimSpace(raw))
	if checkType != CheckTypeHTTP {
		if method != "" {
			return "", fmt.Errorf("%w: http_method is only valid for http checks", ErrInvalidInput)
		}
		return "", nil
	}
	if method == "" {
		return "GET", nil
	}
	if _, ok := allowedHTTPMethods[method]; !ok {
		return "", fmt.Errorf("%w: unsupported http_method %q", ErrInvalidInput, raw)
	}
	return method, nil
}

func validateIntervalAndTimeout(interval, timeout int) (int, int, error) {
	if interval < MinIntervalSeconds {
		return 0, 0, fmt.Errorf("%w: interval_seconds must be at least %d seconds", ErrInvalidInput, MinIntervalSeconds)
	}
	if interval > MaxIntervalSeconds {
		return 0, 0, fmt.Errorf("%w: interval_seconds must be at most %d seconds", ErrInvalidInput, MaxIntervalSeconds)
	}
	if timeout < MinTimeoutSeconds || timeout > MaxTimeoutSeconds {
		return 0, 0, fmt.Errorf("%w: timeout_seconds must be between %d and %d seconds", ErrInvalidInput, MinTimeoutSeconds, MaxTimeoutSeconds)
	}
	if timeout > interval {
		return 0, 0, fmt.Errorf("%w: timeout_seconds (%d) cannot exceed interval_seconds (%d)", ErrInvalidInput, timeout, interval)
	}
	return interval, timeout, nil
}

func validateThresholds(failureThreshold, successThreshold int) (int, int, error) {
	if failureThreshold < 1 || failureThreshold > MaxThreshold {
		return 0, 0, fmt.Errorf("%w: failure_threshold must be between 1 and %d", ErrInvalidInput, MaxThreshold)
	}
	if successThreshold < 1 || successThreshold > MaxThreshold {
		return 0, 0, fmt.Errorf("%w: success_threshold must be between 1 and %d", ErrInvalidInput, MaxThreshold)
	}
	return failureThreshold, successThreshold, nil
}

func validateConditions(checkType CheckType, conditions []Condition) ([]Condition, error) {
	if len(conditions) == 0 {
		return nil, fmt.Errorf("%w: at least one condition is required", ErrInvalidInput)
	}
	normalized := make([]Condition, 0, len(conditions))
	for i, c := range conditions {
		field := strings.ToLower(strings.TrimSpace(c.Field))
		op := strings.ToLower(strings.TrimSpace(c.Operator))
		val := strings.TrimSpace(c.Value)
		if err := validateSingleCondition(checkType, field, op, val); err != nil {
			return nil, fmt.Errorf("%w: condition[%d]: %w", ErrInvalidInput, i, err)
		}
		normalized = append(normalized, Condition{
			Field:    field,
			Operator: op,
			Value:    val,
		})
	}
	return normalized, nil
}

func validateSingleCondition(checkType CheckType, field, op, val string) error {
	switch checkType {
	case CheckTypeHTTP:
		switch field {
		case "status":
			switch op {
			case "eq", "ne":
				if isStatusClass(val) {
					return nil
				}
				code, err := strconv.Atoi(val)
				if err != nil || code < 100 || code > 599 {
					return fmt.Errorf("status value %q must be an HTTP status code (100-599) or class (1xx-5xx)", val)
				}
				return nil
			case "lt", "lte", "gt", "gte":
				code, err := strconv.Atoi(val)
				if err != nil || code < 100 || code > 599 {
					return fmt.Errorf("status value %q for operator %q must be an HTTP status code (100-599)", val, op)
				}
				return nil
			default:
				return fmt.Errorf("unsupported operator %q for status condition", op)
			}
		case "response_time_ms":
			return validateResponseTimeCondition(op, val)
		case "body":
			switch op {
			case "contains", "not_contains":
				if val == "" {
					return fmt.Errorf("body condition value cannot be empty")
				}
				return nil
			default:
				return fmt.Errorf("unsupported operator %q for body condition (use contains or not_contains)", op)
			}
		default:
			return fmt.Errorf("unsupported condition field %q for http check (allowed: status, response_time_ms, body)", field)
		}
	case CheckTypeTCP:
		switch field {
		case "connected":
			if op != "eq" {
				return fmt.Errorf("unsupported operator %q for connected condition (use eq)", op)
			}
			if strings.ToLower(val) != "true" {
				return fmt.Errorf("connected condition value must be \"true\"")
			}
			return nil
		case "response_time_ms":
			return validateResponseTimeCondition(op, val)
		default:
			return fmt.Errorf("unsupported condition field %q for tcp check (allowed: connected, response_time_ms)", field)
		}
	default:
		return fmt.Errorf("unsupported check type %q", checkType)
	}
}

func validateResponseTimeCondition(op, val string) error {
	switch op {
	case "lt", "lte", "gt", "gte":
		ms, err := strconv.ParseInt(val, 10, 64)
		if err != nil || ms < 1 {
			return fmt.Errorf("response_time_ms value %q must be a positive integer", val)
		}
		return nil
	default:
		return fmt.Errorf("unsupported operator %q for response_time_ms condition (use lt, lte, gt, or gte)", op)
	}
}

func isStatusClass(val string) bool {
	lower := strings.ToLower(val)
	return len(lower) == 3 && lower[1] == 'x' && lower[2] == 'x' && lower[0] >= '1' && lower[0] <= '5'
}
