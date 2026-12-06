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
	ErrNotFound         = errors.New("check not found")
	ErrInvalidInput     = errors.New("invalid check input")
	ErrVaultUnavailable = errors.New("secrets vault unavailable")
	ErrCheckPaused      = errors.New("check is paused")
)

const maskedSecretValue = "••••••••"

// CheckType identifies the probe protocol for a Check.
type CheckType string

// Supported Check probe types.
const (
	CheckTypeHTTP CheckType = "http"
	CheckTypeTCP  CheckType = "tcp"
	CheckTypeDNS  CheckType = "dns"
	CheckTypeICMP CheckType = "icmp"
	CheckTypeTLS  CheckType = "tls"
)

// HealthState represents the derived Health of a Check.
type HealthState string

// Supported Check Health states.
const (
	HealthUnknown   HealthState = "unknown"
	HealthHealthy   HealthState = "healthy"
	HealthUnhealthy HealthState = "unhealthy"
	HealthPaused    HealthState = "paused"
)

// Default and bounding values for Check configuration.
const (
	MinIntervalSeconds         = 10
	MaxIntervalSeconds         = 86400
	DefaultIntervalSeconds     = 60
	MinTimeoutSeconds          = 1
	MaxTimeoutSeconds          = 300
	DefaultTimeoutSeconds      = 10
	DefaultFailureThreshold    = 3
	DefaultSuccessThreshold    = 2
	MaxThreshold               = 100
	MinReminderIntervalSeconds = 10
	MaxReminderIntervalSeconds = 604800
	MaxNameLength              = 120
	MaxTargetLength            = 2048
)

// GapReasonHomaDowntime marks a no-data gap caused by Homa not running.
const GapReasonHomaDowntime = "homa_downtime"

// GapReasonPaused marks a no-data gap caused by a Check being disabled or snoozed.
const GapReasonPaused = "paused"

// BulkPauseAction identifies the operation for bulk Entity Check pause controls.
type BulkPauseAction string

// Supported bulk Entity Check pause actions.
const (
	BulkActionPause  BulkPauseAction = "pause"
	BulkActionSnooze BulkPauseAction = "snooze"
	BulkActionResume BulkPauseAction = "resume"
)

// Condition is one typed criterion evaluated against a Check run.
// All Conditions on a Check must pass (AND semantics).
type Condition struct {
	Field    string `json:"field" doc:"Condition field (http: status, response_time_ms, body; tcp: connected, response_time_ms; dns: resolved, answer, response_time_ms; icmp: reachable, response_time_ms; tls: cert_days_remaining, response_time_ms)"`
	Operator string `json:"operator" doc:"Comparison operator (eq, ne, lt, lte, gt, gte, contains, not_contains)"`
	Value    string `json:"value" doc:"Expected value (e.g. 200, 2xx, 500, ok, true, 14)"`
}

// ConditionResult captures the evaluation of one Condition during a Check run.
type ConditionResult struct {
	Field    string `json:"field" doc:"Evaluated Condition field"`
	Operator string `json:"operator" doc:"Comparison operator"`
	Expected string `json:"expected" doc:"Configured expected value"`
	Observed string `json:"observed" doc:"Observed value from the probe"`
	Passed   bool   `json:"passed" doc:"Whether this Condition passed"`
}

// HTTPHeaderMask represents a configured custom HTTP header with its secret value masked.
type HTTPHeaderMask struct {
	Name        string `json:"name" doc:"Custom HTTP header name"`
	ValueMasked string `json:"value_masked" doc:"Masked placeholder for the encrypted header value"`
}

// HTTPAuthStatus describes masked HTTP credential state for an HTTP Check.
// Never contains plaintext secrets.
type HTTPAuthStatus struct {
	AuthHeaderConfigured bool             `json:"auth_header_configured" doc:"Whether an encrypted Authorization header value is stored"`
	AuthHeaderMasked     string           `json:"auth_header_masked,omitempty" doc:"Masked placeholder shown when an Authorization header is configured"`
	BasicAuthConfigured  bool             `json:"basic_auth_configured" doc:"Whether encrypted HTTP Basic Auth credentials are stored"`
	BasicAuthMasked      string           `json:"basic_auth_masked,omitempty" doc:"Masked placeholder shown when Basic Auth credentials are configured"`
	Headers              []HTTPHeaderMask `json:"headers,omitempty" doc:"Configured custom HTTP headers with masked values"`
}

// HTTPBasicAuthInput supplies write-only HTTP Basic Auth credentials.
type HTTPBasicAuthInput struct {
	Username string `json:"username" maxLength:"512" doc:"HTTP Basic Auth username (write-only, encrypted at rest)"`
	Password string `json:"password" maxLength:"4096" doc:"HTTP Basic Auth password (write-only, encrypted at rest)"`
}

// HTTPHeaderInput supplies a custom HTTP header name and write-only value.
type HTTPHeaderInput struct {
	Name  string `json:"name" minLength:"1" maxLength:"128" doc:"HTTP header name"`
	Value string `json:"value,omitempty" maxLength:"8192" doc:"Write-only header value encrypted at rest (leave empty on update to retain existing stored value)"`
}

// HTTPAuthInput configures write-only encrypted HTTP credentials for an HTTP Check.
type HTTPAuthInput struct {
	AuthHeader      *string             `json:"auth_header,omitempty" maxLength:"8192" doc:"Write-only Authorization header value (omit or leave empty on update to keep existing)"`
	ClearAuthHeader bool                `json:"clear_auth_header,omitempty" doc:"Set true to remove the stored Authorization header"`
	BasicAuth       *HTTPBasicAuthInput `json:"basic_auth,omitempty" doc:"Write-only HTTP Basic Auth credentials (omit on update to keep existing)"`
	ClearBasicAuth  bool                `json:"clear_basic_auth,omitempty" doc:"Set true to remove stored Basic Auth credentials"`
	Headers         *[]HTTPHeaderInput  `json:"headers,omitempty" doc:"Custom HTTP headers (omit on update to keep existing; empty value for an existing header name retains its stored secret)"`
}

// CheckDrift describes a mismatch between a Check's own target and the current
// address derived from its linked Entity.
type CheckDrift struct {
	ExpectedTarget string `json:"expected_target" doc:"Current address or target derived from the linked Entity"`
	Reason         string `json:"reason" doc:"Human-readable explanation of why the target differs from the linked Entity"`
}

// CheckSuggestion represents an on-demand recommended Check for an inventory Entity.
// Suggestions are never created automatically and disappear once an existing Check covers the target.
type CheckSuggestion struct {
	EntityType    string      `json:"entity_type" doc:"Entity type (node, service, dns_record, proxy_route)"`
	EntityID      string      `json:"entity_id" doc:"Entity identifier"`
	EntityLabel   string      `json:"entity_label" doc:"Human-readable Entity name"`
	Name          string      `json:"name" doc:"Suggested Check name"`
	Type          CheckType   `json:"type" doc:"Suggested Check type"`
	Target        string      `json:"target" doc:"Suggested Check target"`
	HTTPMethod    string      `json:"http_method,omitempty" doc:"Suggested HTTP method (for http Checks)"`
	DNSRecordType string      `json:"dns_record_type,omitempty" doc:"Suggested DNS record type (for dns Checks)"`
	Conditions    []Condition `json:"conditions" doc:"Suggested Conditions"`
	Reason        string      `json:"reason" doc:"Short explanation of why this Check is suggested"`
}

// CheckSuggestionListResult returns on-demand suggested Checks across the inventory or for one Entity.
type CheckSuggestionListResult struct {
	Items []CheckSuggestion `json:"items" doc:"Suggested Checks not yet covered by any existing Check"`
	Total int               `json:"total" doc:"Total number of suggested Checks"`
}

// SuggestionKeyInput identifies a suggested Check for ignore and restore operations.
type SuggestionKeyInput struct {
	EntityType    string
	EntityID      string
	Type          string
	Target        string
	DNSRecordType string
}

// EntityHealthSummary aggregates derived Health, linked Checks, and on-demand suggestions for one Entity.
type EntityHealthSummary struct {
	EntityType      string            `json:"entity_type" doc:"Entity type"`
	EntityID        string            `json:"entity_id" doc:"Entity identifier"`
	Health          HealthState       `json:"health" doc:"Derived Entity Health (worst of enabled linked Checks; unknown when none or none has run; paused when all are paused)"`
	TotalChecks     int               `json:"total_checks" doc:"Total Checks linked to this Entity"`
	EnabledChecks   int               `json:"enabled_checks" doc:"Number of active (non-paused) Checks linked to this Entity"`
	HealthyChecks   int               `json:"healthy_checks" doc:"Number of enabled Healthy Checks"`
	UnhealthyChecks int               `json:"unhealthy_checks" doc:"Number of enabled Unhealthy Checks"`
	UnknownChecks   int               `json:"unknown_checks" doc:"Number of enabled Unknown Checks"`
	PausedChecks    int               `json:"paused_checks" doc:"Number of paused (disabled or snoozed) Checks"`
	Checks          []Check           `json:"checks" doc:"Checks linked to this Entity"`
	Suggestions     []CheckSuggestion `json:"suggestions" doc:"Suggested Checks for this Entity not yet covered by any Check"`
}

// DashboardUnhealthyCheck summarizes a currently Unhealthy Check for the Home Dashboard.
type DashboardUnhealthyCheck struct {
	ID            string     `json:"id" doc:"Check identifier"`
	Name          string     `json:"name" doc:"Human-readable Check name"`
	Type          CheckType  `json:"type" doc:"Check type"`
	Target        string     `json:"target" doc:"Check target"`
	EntityType    string     `json:"entity_type,omitempty" doc:"Linked Entity type, if any"`
	EntityID      string     `json:"entity_id,omitempty" doc:"Linked Entity ID, if any"`
	EntityLabel   string     `json:"entity_label,omitempty" doc:"Resolved linked Entity label, if any"`
	LastCheckedAt *time.Time `json:"last_checked_at,omitempty" doc:"UTC timestamp of most recent run"`
	LastError     string     `json:"last_error,omitempty" doc:"Most recent Check run or Condition error"`
}

// DashboardChecksSummary aggregates Check Health counts and currently Unhealthy Checks for the Home Dashboard.
type DashboardChecksSummary struct {
	Total           int                       `json:"total" doc:"Total configured Checks"`
	Healthy         int                       `json:"healthy" doc:"Checks currently Healthy"`
	Unhealthy       int                       `json:"unhealthy" doc:"Checks currently Unhealthy"`
	Paused          int                       `json:"paused" doc:"Checks currently Paused (disabled or snoozed)"`
	Unknown         int                       `json:"unknown" doc:"Checks with no runs yet (Unknown)"`
	UnhealthyChecks []DashboardUnhealthyCheck `json:"unhealthy_checks" doc:"Currently Unhealthy Checks ordered by name"`
}

// HealthChangeEvent is broadcast to live SSE subscribers whenever a Check's Health changes.
type HealthChangeEvent struct {
	CheckID    string      `json:"check_id"`
	Health     HealthState `json:"health"`
	EntityType string      `json:"entity_type,omitempty"`
	EntityID   string      `json:"entity_id,omitempty"`
	ChangedAt  time.Time   `json:"changed_at"`
}

// Check is a first-class monitoring Entity with its configuration and derived Health.
type Check struct {
	ID                      string                `json:"id" doc:"Unique Check identifier"`
	Name                    string                `json:"name" doc:"Human-readable Check name"`
	Type                    CheckType             `json:"type" doc:"Check probe type (http, tcp, dns, icmp, or tls)"`
	Target                  string                `json:"target" doc:"Probe target (URL for http, host:port for tcp/tls, DNS name for dns, host/IP for icmp)"`
	HTTPMethod              string                `json:"http_method,omitempty" doc:"HTTP request method (for http Checks)"`
	VerifyTLS               bool                  `json:"verify_tls" doc:"Whether to verify TLS certificates for https:// targets (http Checks only; defaults to true)"`
	HTTPAuth                *HTTPAuthStatus       `json:"http_auth,omitempty" doc:"Masked HTTP credential metadata for http Checks (never exposes plaintext secrets)"`
	DNSRecordType           string                `json:"dns_record_type,omitempty" doc:"DNS record type to query (for dns Checks: A, AAAA, CNAME, TXT, MX, NS, PTR, SRV)"`
	DNSResolver             string                `json:"dns_resolver,omitempty" doc:"Optional DNS resolver address (host or host:port) for dns Checks"`
	IntervalSeconds         int                   `json:"interval_seconds" doc:"Execution interval in seconds (minimum 10)"`
	TimeoutSeconds          int                   `json:"timeout_seconds" doc:"Per-run timeout in seconds"`
	Conditions              []Condition           `json:"conditions" doc:"Typed Conditions that must all pass (AND)"`
	FailureThreshold        int                   `json:"failure_threshold" doc:"Consecutive failures required to flip Health to unhealthy"`
	SuccessThreshold        int                   `json:"success_threshold" doc:"Consecutive successes required to flip Health back to healthy"`
	ReminderIntervalSeconds int                   `json:"reminder_interval_seconds" doc:"Optional repeat interval in seconds for check.unhealthy reminders while Unhealthy (0 = off)"`
	Enabled                 bool                  `json:"enabled" doc:"Whether the runner executes this Check"`
	SnoozeUntil             *time.Time            `json:"snooze_until,omitempty" doc:"Optional UTC timestamp until which this Check is snoozed (paused)"`
	EntityType              string                `json:"entity_type,omitempty" doc:"Optional linked Entity type (node, service, dns_record, proxy_route, etc.)"`
	EntityID                string                `json:"entity_id,omitempty" doc:"Optional linked Entity identifier"`
	EntityLabel             string                `json:"entity_label,omitempty" doc:"Resolved human-readable label of the linked Entity"`
	EntityDetailURL         string                `json:"entity_detail_url,omitempty" doc:"Frontend route to the linked Entity, when available"`
	Orphaned                bool                  `json:"orphaned" doc:"True when a previously linked Entity was deleted (the Check stays unlinked and continues running)"`
	Drift                   *CheckDrift           `json:"drift,omitempty" doc:"Present when the linked Entity's current address differs from this Check's target"`
	Notes                   string                `json:"notes,omitempty" doc:"Markdown documentation Notes"`
	Health                  HealthState           `json:"health" doc:"Derived Health state (unknown, healthy, unhealthy, paused)"`
	ConsecutiveFailures     int                   `json:"consecutive_failures" doc:"Current consecutive failed runs"`
	ConsecutiveSuccesses    int                   `json:"consecutive_successes" doc:"Current consecutive passing runs"`
	LastRunAt               *time.Time            `json:"last_run_at,omitempty" doc:"Timestamp of the most recent Check run"`
	LastStateChangeAt       *time.Time            `json:"last_state_change_at,omitempty" doc:"Timestamp of the most recent Health transition"`
	LastAlertedAt           *time.Time            `json:"last_alerted_at,omitempty" doc:"Timestamp of the most recent check.unhealthy alert or reminder"`
	LastResponseTimeMS      *int64                `json:"last_response_time_ms,omitempty" doc:"Response time in milliseconds of the most recent run"`
	LastPassed              *bool                 `json:"last_passed,omitempty" doc:"Whether the most recent run passed"`
	LastError               string                `json:"last_error,omitempty" doc:"Error message from the most recent run, if any"`
	Uptime                  *CheckUptimeSummary   `json:"uptime,omitempty" doc:"Uptime percentages for 24h, 7d, and 30d windows (excluding no-data gaps)"`
	Sparkline               []CheckSparklinePoint `json:"sparkline,omitempty" doc:"Recent response-time points for inline sparkline rendering"`
	CreatedAt               time.Time             `json:"created_at" doc:"Creation timestamp"`
	UpdatedAt               time.Time             `json:"updated_at" doc:"Last modification timestamp"`
}

// CheckUptimeSummary holds uptime percentages (0-100) for 24h, 7d, and 30d windows.
// A nil percentage means no non-gap results were recorded in that window.
type CheckUptimeSummary struct {
	Uptime24h *float64 `json:"uptime_24h,omitempty" doc:"Uptime percentage over the last 24 hours (excluding gaps)"`
	Uptime7d  *float64 `json:"uptime_7d,omitempty" doc:"Uptime percentage over the last 7 days (excluding gaps)"`
	Uptime30d *float64 `json:"uptime_30d,omitempty" doc:"Uptime percentage over the last 30 days (excluding gaps)"`
}

// CheckSparklinePoint is a lightweight response-time sample for inline sparkline charts.
type CheckSparklinePoint struct {
	Timestamp      time.Time `json:"timestamp" doc:"Sample or bucket timestamp"`
	ResponseTimeMS float64   `json:"response_time_ms" doc:"Response time in milliseconds"`
	Passed         bool      `json:"passed" doc:"Whether the sample (or majority of the bucket) passed"`
}

// CheckUptimeWindow summarizes uptime and counts for one time window (24h, 7d, or 30d).
type CheckUptimeWindow struct {
	Window        string   `json:"window" doc:"Window identifier (24h, 7d, or 30d)"`
	UptimePercent *float64 `json:"uptime_percent,omitempty" doc:"Percentage of passing runs excluding gap periods (0-100); omitted when no non-gap data exists"`
	TotalCount    int64    `json:"total_count" doc:"Total non-gap Check runs in the window"`
	PassedCount   int64    `json:"passed_count" doc:"Passing non-gap Check runs in the window"`
	FailedCount   int64    `json:"failed_count" doc:"Failing non-gap Check runs in the window"`
	GapSeconds    int64    `json:"gap_seconds" doc:"Total seconds of excluded no-data gaps (Homa downtime and paused periods) overlapping this window"`
}

// CheckLatencyPoint is a point in the Check response-time series (from raw results or hourly rollups).
type CheckLatencyPoint struct {
	Timestamp         time.Time `json:"timestamp" doc:"Sample or hourly bucket timestamp"`
	MinResponseTimeMS int64     `json:"min_response_time_ms" doc:"Minimum response time in milliseconds"`
	AvgResponseTimeMS float64   `json:"avg_response_time_ms" doc:"Average response time in milliseconds"`
	MaxResponseTimeMS int64     `json:"max_response_time_ms" doc:"Maximum response time in milliseconds"`
	TotalCount        int64     `json:"total_count" doc:"Number of runs represented by this point"`
	PassedCount       int64     `json:"passed_count" doc:"Number of passing runs represented by this point"`
	PassRate          float64   `json:"pass_rate" doc:"Pass rate between 0 and 1"`
	Source            string    `json:"source" doc:"Data source: raw or rollup"`
}

// CheckMetrics returns 24h/7d/30d uptime windows and a response-time series for a Check.
type CheckMetrics struct {
	CheckID           string              `json:"check_id" doc:"Check identifier"`
	Window            string              `json:"window" doc:"Requested latency series window (24h, 7d, or 30d)"`
	Uptime24h         CheckUptimeWindow   `json:"uptime_24h" doc:"24-hour uptime summary"`
	Uptime7d          CheckUptimeWindow   `json:"uptime_7d" doc:"7-day uptime summary"`
	Uptime30d         CheckUptimeWindow   `json:"uptime_30d" doc:"30-day uptime summary"`
	MinResponseTimeMS *int64              `json:"min_response_time_ms,omitempty" doc:"Minimum response time across the requested window"`
	AvgResponseTimeMS *float64            `json:"avg_response_time_ms,omitempty" doc:"Average response time across the requested window"`
	MaxResponseTimeMS *int64              `json:"max_response_time_ms,omitempty" doc:"Maximum response time across the requested window"`
	LatencyPoints     []CheckLatencyPoint `json:"latency_points" doc:"Chronological response-time points for the requested window"`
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
	Items           []Check `json:"items" doc:"Checks matching the query"`
	Total           int     `json:"total" doc:"Total matching Checks"`
	Page            int     `json:"page" doc:"Current 1-indexed page number"`
	PageSize        int     `json:"page_size" doc:"Items per page"`
	VaultConfigured bool    `json:"vault_configured" doc:"Whether HOMA_MASTER_KEY is configured for encrypting Check HTTP credentials"`
	VaultError      string  `json:"vault_error,omitempty" doc:"Actionable guidance when HOMA_MASTER_KEY is missing or invalid"`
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

// BulkEntityChecksPauseInput describes a bulk pause, snooze, or resume action for all Checks of an Entity.
type BulkEntityChecksPauseInput struct {
	EntityType  string
	EntityID    string
	Action      BulkPauseAction
	SnoozeUntil *time.Time
}

// BulkEntityChecksPauseResult summarizes the Checks updated by a bulk Entity pause/snooze/resume action.
type BulkEntityChecksPauseResult struct {
	EntityType string          `json:"entity_type" doc:"Target Entity type"`
	EntityID   string          `json:"entity_id" doc:"Target Entity identifier"`
	Action     BulkPauseAction `json:"action" doc:"Bulk action applied (pause, snooze, or resume)"`
	Affected   int             `json:"affected" doc:"Number of Checks updated"`
	Items      []Check         `json:"items" doc:"Updated Checks belonging to this Entity"`
}

// CreateCheckInput contains fields for creating a new Check.
type CreateCheckInput struct {
	Name                    string
	Type                    string
	Target                  string
	HTTPMethod              string
	VerifyTLS               *bool
	HTTPAuth                *HTTPAuthInput
	DNSRecordType           string
	DNSResolver             string
	IntervalSeconds         int
	TimeoutSeconds          int
	Conditions              []Condition
	FailureThreshold        int
	SuccessThreshold        int
	ReminderIntervalSeconds int
	Enabled                 *bool
	SnoozeUntil             *time.Time
	EntityType              string
	EntityID                string
	Notes                   string
}

// UpdateCheckInput contains optional fields for patching an existing Check.
type UpdateCheckInput struct {
	Name                    *string
	Type                    *string
	Target                  *string
	HTTPMethod              *string
	VerifyTLS               *bool
	HTTPAuth                *HTTPAuthInput
	DNSRecordType           *string
	DNSResolver             *string
	IntervalSeconds         *int
	TimeoutSeconds          *int
	Conditions              *[]Condition
	FailureThreshold        *int
	SuccessThreshold        *int
	ReminderIntervalSeconds *int
	Enabled                 *bool
	SnoozeUntil             *time.Time
	ClearSnooze             bool
	EntityType              *string
	EntityID                *string
	ClearOrphaned           bool
	Notes                   *string
}

// ListChecksInput defines filtering, sorting, and pagination options for listing Checks.
type ListChecksInput struct {
	Search     string
	Type       string
	Health     string
	EntityType string
	EntityID   string
	SortBy     string
	SortDir    string
	Page       int
	PageSize   int
}

// DefaultConditions returns the sensible default Condition list for a CheckType.
func DefaultConditions(t CheckType) []Condition {
	switch t {
	case CheckTypeHTTP:
		return []Condition{{Field: "status", Operator: "eq", Value: "2xx"}}
	case CheckTypeTCP:
		return []Condition{{Field: "connected", Operator: "eq", Value: "true"}}
	case CheckTypeDNS:
		return []Condition{{Field: "resolved", Operator: "eq", Value: "true"}}
	case CheckTypeICMP:
		return []Condition{{Field: "reachable", Operator: "eq", Value: "true"}}
	case CheckTypeTLS:
		return []Condition{{Field: "cert_days_remaining", Operator: "gte", Value: "14"}}
	default:
		return nil
	}
}

var allowedDNSRecordTypes = map[string]struct{}{
	"A":     {},
	"AAAA":  {},
	"CNAME": {},
	"TXT":   {},
	"MX":    {},
	"NS":    {},
	"PTR":   {},
	"SRV":   {},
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
	case CheckTypeHTTP, CheckTypeTCP, CheckTypeDNS, CheckTypeICMP, CheckTypeTLS:
		return t, nil
	default:
		return "", fmt.Errorf("%w: unsupported check type %q (must be http, tcp, dns, icmp, or tls)", ErrInvalidInput, raw)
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
	case CheckTypeTCP, CheckTypeTLS:
		label := "TCP"
		if checkType == CheckTypeTLS {
			label = "TLS"
		}
		host, portStr, err := net.SplitHostPort(target)
		if err != nil {
			return "", fmt.Errorf("%w: %s target must be in host:port format", ErrInvalidInput, label)
		}
		if strings.TrimSpace(host) == "" {
			return "", fmt.Errorf("%w: %s target host is required", ErrInvalidInput, label)
		}
		port, err := strconv.Atoi(portStr)
		if err != nil || port < 1 || port > 65535 {
			return "", fmt.Errorf("%w: %s target port must be between 1 and 65535", ErrInvalidInput, label)
		}
		return target, nil
	case CheckTypeDNS:
		if strings.Contains(target, "://") || strings.ContainsAny(target, " \t\r\n/") {
			return "", fmt.Errorf("%w: DNS target must be a valid domain, host name, or IP address", ErrInvalidInput)
		}
		if net.ParseIP(target) == nil && strings.Contains(target, ":") {
			return "", fmt.Errorf("%w: DNS target must not include a port", ErrInvalidInput)
		}
		return target, nil
	case CheckTypeICMP:
		if strings.Contains(target, "://") || strings.ContainsAny(target, " \t\r\n/") {
			return "", fmt.Errorf("%w: ICMP target must be an IP address or hostname", ErrInvalidInput)
		}
		if net.ParseIP(target) == nil && strings.Contains(target, ":") {
			return "", fmt.Errorf("%w: ICMP target must be an IP address or hostname without a port", ErrInvalidInput)
		}
		return target, nil
	default:
		return "", fmt.Errorf("%w: unsupported check type %q", ErrInvalidInput, checkType)
	}
}

func validateDNSFields(checkType CheckType, rawRecordType, rawResolver string) (string, string, error) {
	recordType := strings.ToUpper(strings.TrimSpace(rawRecordType))
	resolver := strings.TrimSpace(rawResolver)
	if checkType != CheckTypeDNS {
		if recordType != "" {
			return "", "", fmt.Errorf("%w: dns_record_type is only valid for dns checks", ErrInvalidInput)
		}
		if resolver != "" {
			return "", "", fmt.Errorf("%w: dns_resolver is only valid for dns checks", ErrInvalidInput)
		}
		return "", "", nil
	}
	if recordType == "" {
		recordType = "A"
	}
	if _, ok := allowedDNSRecordTypes[recordType]; !ok {
		return "", "", fmt.Errorf("%w: unsupported dns_record_type %q (allowed: A, AAAA, CNAME, TXT, MX, NS, PTR, SRV)", ErrInvalidInput, rawRecordType)
	}
	if resolver != "" {
		if strings.Contains(resolver, "://") || strings.ContainsAny(resolver, " \t\r\n/") {
			return "", "", fmt.Errorf("%w: dns_resolver must be a host/IP or host:port", ErrInvalidInput)
		}
		if net.ParseIP(resolver) == nil && strings.Contains(resolver, ":") {
			host, portStr, err := net.SplitHostPort(resolver)
			if err != nil || strings.TrimSpace(host) == "" {
				return "", "", fmt.Errorf("%w: dns_resolver must be a valid host/IP or host:port", ErrInvalidInput)
			}
			port, err := strconv.Atoi(portStr)
			if err != nil || port < 1 || port > 65535 {
				return "", "", fmt.Errorf("%w: dns_resolver port must be between 1 and 65535", ErrInvalidInput)
			}
		}
	}
	return recordType, resolver, nil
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
			return validateBooleanTrueCondition(field, op, val)
		case "response_time_ms":
			return validateResponseTimeCondition(op, val)
		default:
			return fmt.Errorf("unsupported condition field %q for tcp check (allowed: connected, response_time_ms)", field)
		}
	case CheckTypeDNS:
		switch field {
		case "resolved":
			return validateBooleanTrueCondition(field, op, val)
		case "answer":
			switch op {
			case "eq", "ne", "contains", "not_contains":
				if val == "" {
					return fmt.Errorf("answer condition value cannot be empty")
				}
				return nil
			default:
				return fmt.Errorf("unsupported operator %q for answer condition (use eq, ne, contains, or not_contains)", op)
			}
		case "response_time_ms":
			return validateResponseTimeCondition(op, val)
		default:
			return fmt.Errorf("unsupported condition field %q for dns check (allowed: resolved, answer, response_time_ms)", field)
		}
	case CheckTypeICMP:
		switch field {
		case "reachable":
			return validateBooleanTrueCondition(field, op, val)
		case "response_time_ms":
			return validateResponseTimeCondition(op, val)
		default:
			return fmt.Errorf("unsupported condition field %q for icmp check (allowed: reachable, response_time_ms)", field)
		}
	case CheckTypeTLS:
		switch field {
		case "cert_days_remaining":
			switch op {
			case "eq", "ne", "lt", "lte", "gt", "gte":
				days, err := strconv.ParseInt(val, 10, 64)
				if err != nil || days < 0 {
					return fmt.Errorf("cert_days_remaining value %q must be a non-negative integer", val)
				}
				return nil
			default:
				return fmt.Errorf("unsupported operator %q for cert_days_remaining condition (use eq, ne, lt, lte, gt, or gte)", op)
			}
		case "response_time_ms":
			return validateResponseTimeCondition(op, val)
		default:
			return fmt.Errorf("unsupported condition field %q for tls check (allowed: cert_days_remaining, response_time_ms)", field)
		}
	default:
		return fmt.Errorf("unsupported check type %q", checkType)
	}
}

func validateBooleanTrueCondition(field, op, val string) error {
	if op != "eq" {
		return fmt.Errorf("unsupported operator %q for %s condition (use eq)", op, field)
	}
	if strings.ToLower(val) != "true" {
		return fmt.Errorf("%s condition value must be \"true\"", field)
	}
	return nil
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

func validateHTTPHeaderName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", fmt.Errorf("%w: custom header name is required", ErrInvalidInput)
	}
	if len(name) > 128 {
		return "", fmt.Errorf("%w: custom header name %q exceeds 128 characters", ErrInvalidInput, name)
	}
	if strings.EqualFold(name, "Authorization") {
		return "", fmt.Errorf("%w: use http_auth.auth_header for the Authorization header", ErrInvalidInput)
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if !isHTTPTokenChar(c) {
			return "", fmt.Errorf("%w: custom header name %q contains invalid character %q", ErrInvalidInput, name, c)
		}
	}
	return name, nil
}

func isHTTPTokenChar(c byte) bool {
	if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
		return true
	}
	switch c {
	case '!', '#', '$', '%', '&', '\'', '*', '+', '-', '.', '^', '_', '`', '|', '~':
		return true
	default:
		return false
	}
}

func validateReminderInterval(seconds int) (int, error) {
	if seconds == 0 {
		return 0, nil
	}
	if seconds < MinReminderIntervalSeconds || seconds > MaxReminderIntervalSeconds {
		return 0, fmt.Errorf("%w: reminder_interval_seconds must be 0 (off) or between %d and %d seconds", ErrInvalidInput, MinReminderIntervalSeconds, MaxReminderIntervalSeconds)
	}
	return seconds, nil
}

var allowedLinkedEntityTypes = map[string]struct{}{
	"node":              {},
	"subnet":            {},
	"ip":                {},
	"service":           {},
	"dns_zone":          {},
	"dns_record":        {},
	"proxy_route":       {},
	"automation_target": {},
}

func validateEntityLink(rawType, rawID string) (string, string, error) {
	entityType := strings.ToLower(strings.TrimSpace(rawType))
	entityID := strings.TrimSpace(rawID)
	if entityType == "" && entityID == "" {
		return "", "", nil
	}
	if entityType == "" || entityID == "" {
		return "", "", fmt.Errorf("%w: entity_type and entity_id must both be provided or both be empty", ErrInvalidInput)
	}
	if _, ok := allowedLinkedEntityTypes[entityType]; !ok {
		return "", "", fmt.Errorf("%w: unsupported entity_type %q", ErrInvalidInput, rawType)
	}
	return entityType, entityID, nil
}

func validateSnoozeUntil(snoozeUntil *time.Time, now time.Time) (*time.Time, error) {
	if snoozeUntil == nil {
		return nil, nil
	}
	ts := snoozeUntil.UTC()
	if !ts.After(now.UTC()) {
		return nil, fmt.Errorf("%w: snooze_until must be in the future", ErrInvalidInput)
	}
	return &ts, nil
}
