package webhooks

import (
	"errors"
	"net/http"
	"time"
)

const (
	// EventDiscoveryNewItems fires when a scan stages one or more new Discovery Inbox items.
	EventDiscoveryNewItems = "discovery.new_items"
	// EventAutomationDriftDetected fires when an automation Plan detects drift or out-of-sync changes.
	EventAutomationDriftDetected = "automation.drift_detected"
	// EventAutomationApplySucceeded fires when an automation Apply or Auto-Sync succeeds.
	EventAutomationApplySucceeded = "automation.apply_succeeded"
	// EventAutomationApplyFailed fires when an automation Apply or Auto-Sync fails.
	EventAutomationApplyFailed = "automation.apply_failed"
	// EventCheckUnhealthy fires when a Check crosses its failure threshold (or on reminder while Unhealthy).
	EventCheckUnhealthy = "check.unhealthy"
	// EventCheckRecovered fires when an Unhealthy Check crosses its success threshold and recovers.
	EventCheckRecovered = "check.recovered"
	// EventWebhookTest is sent when an operator test-fires a webhook from Settings.
	EventWebhookTest = "webhook.test"

	// FormatGenericJSON sends a structured Homa JSON event envelope.
	FormatGenericJSON = "generic_json"
	// FormatNtfy sends an ntfy HTTP message with Title, Priority, and Tags headers.
	FormatNtfy = "ntfy"
	// FormatDiscord sends a Discord webhook embed JSON payload.
	FormatDiscord = "discord"
	// FormatGotify sends a Gotify /message JSON payload.
	FormatGotify = "gotify"

	// DeliveryStatusNever indicates no delivery has been attempted yet.
	DeliveryStatusNever = "never"
	// DeliveryStatusPending indicates an async delivery is queued or in progress.
	DeliveryStatusPending = "pending"
	// DeliveryStatusSucceeded indicates the endpoint acknowledged delivery with a 2xx HTTP status.
	DeliveryStatusSucceeded = "succeeded"
	// DeliveryStatusFailed indicates delivery failed after exhausting retries or hitting a terminal error.
	DeliveryStatusFailed = "failed"

	// SeverityInfo marks informational alerts (e.g. apply succeeded, test fire).
	SeverityInfo = "info"
	// SeverityWarning marks warning alerts (e.g. discovery new items, plan drift detected).
	SeverityWarning = "warning"
	// SeverityError marks error alerts (e.g. apply failed).
	SeverityError = "error"

	maskedSecretValue = "••••••••"

	defaultTimeoutSeconds = 10
	minTimeoutSeconds     = 1
	maxTimeoutSeconds     = 30
	defaultMaxRetries     = 3
	minMaxRetries         = 0
	maxMaxRetries         = 5
	defaultWorkerCount    = 4
	defaultQueueSize      = 256
	defaultRetryBaseDelay = 500 * time.Millisecond
	maxResponseBodyBytes  = 2048
	maxRequestBodyBytes   = 8192
)

var (
	// ErrNotFound indicates a requested webhook does not exist.
	ErrNotFound = errors.New("webhook not found")
	// ErrConflict indicates a unique constraint violation (duplicate webhook name).
	ErrConflict = errors.New("webhook conflict")
	// ErrValidation indicates invalid webhook configuration parameters.
	ErrValidation = errors.New("validation failed")
	// ErrVaultUnavailable indicates HOMA_MASTER_KEY is missing or invalid when saving/decrypting a webhook secret.
	ErrVaultUnavailable = errors.New("secrets vault unavailable")
)

// SupportedEvents lists all subscribable outgoing webhook event types in display order.
var SupportedEvents = []string{
	EventDiscoveryNewItems,
	EventAutomationDriftDetected,
	EventAutomationApplySucceeded,
	EventAutomationApplyFailed,
	EventCheckUnhealthy,
	EventCheckRecovered,
}

// SupportedFormats lists all supported outgoing webhook payload formats.
var SupportedFormats = []string{
	FormatGenericJSON,
	FormatNtfy,
	FormatDiscord,
	FormatGotify,
}

// Event describes a domain lifecycle event dispatched asynchronously to matching webhooks.
type Event struct {
	Type      string         `json:"event"`
	Title     string         `json:"title"`
	Message   string         `json:"message"`
	Severity  string         `json:"severity"`
	Timestamp time.Time      `json:"timestamp"`
	Data      map[string]any `json:"data,omitempty"`
}

// Webhook represents a configured outgoing HTTP webhook subscription with masked secret metadata.
type Webhook struct {
	ID                 string     `json:"id" doc:"Unique webhook identifier"`
	Name               string     `json:"name" doc:"Unique human-readable webhook name"`
	URL                string     `json:"url" doc:"Destination HTTP or HTTPS endpoint URL"`
	PayloadFormat      string     `json:"payload_format" doc:"Payload format (generic_json, ntfy, discord, gotify)"`
	Events             []string   `json:"events" doc:"Subscribed event types"`
	AuthHeaderName     string     `json:"auth_header_name,omitempty" doc:"Optional custom HTTP header name carrying the secret"`
	SecretConfigured   bool       `json:"secret_configured" doc:"Whether an encrypted secret/auth token is stored"`
	SecretMasked       string     `json:"secret_masked,omitempty" doc:"Masked placeholder shown when a secret is configured"`
	SecretUpdatedAt    *time.Time `json:"secret_updated_at,omitempty" doc:"UTC timestamp when the secret was last set or rotated"`
	Enabled            bool       `json:"enabled" doc:"Whether event deliveries are enabled for this webhook"`
	TimeoutSeconds     int        `json:"timeout_seconds" doc:"Per-attempt HTTP delivery timeout in seconds (1-30)"`
	MaxRetries         int        `json:"max_retries" doc:"Maximum retry attempts after initial failure (0-5)"`
	LastDeliveryStatus string     `json:"last_delivery_status" doc:"Outcome of most recent delivery (never, succeeded, failed)"`
	LastDeliveryAt     *time.Time `json:"last_delivery_at,omitempty" doc:"UTC timestamp of most recent delivery"`
	LastError          string     `json:"last_error,omitempty" doc:"Most recent delivery failure reason, if any"`
	CreatedAt          time.Time  `json:"created_at" doc:"UTC creation timestamp"`
	UpdatedAt          time.Time  `json:"updated_at" doc:"UTC last-updated timestamp"`
}

// WebhookListResponse wraps all configured webhooks plus vault readiness metadata.
type WebhookListResponse struct {
	VaultConfigured bool      `json:"vault_configured" doc:"Whether HOMA_MASTER_KEY is configured for encrypting webhook secrets"`
	VaultError      string    `json:"vault_error,omitempty" doc:"Actionable guidance when HOMA_MASTER_KEY is missing or invalid"`
	Webhooks        []Webhook `json:"webhooks" doc:"Configured outgoing webhook subscriptions"`
}

// WebhookDelivery represents an auditable outgoing webhook delivery record.
type WebhookDelivery struct {
	ID            string     `json:"id" doc:"Unique delivery attempt record ID"`
	WebhookID     string     `json:"webhook_id" doc:"Parent webhook subscription ID"`
	WebhookName   string     `json:"webhook_name" doc:"Snapshot of webhook name at delivery time"`
	EventType     string     `json:"event_type" doc:"Event type delivered (or webhook.test)"`
	PayloadFormat string     `json:"payload_format" doc:"Payload format rendered for this delivery"`
	Status        string     `json:"status" doc:"Delivery outcome (pending, succeeded, failed)"`
	Attempts      int        `json:"attempts" doc:"Total HTTP delivery attempts executed"`
	HTTPStatus    *int       `json:"http_status,omitempty" doc:"Final HTTP status code returned by the endpoint, if reached"`
	ResponseBody  string     `json:"response_body,omitempty" doc:"Truncated response body from final attempt"`
	ErrorMessage  string     `json:"error_message,omitempty" doc:"Failure detail when delivery did not succeed"`
	DurationMs    int64      `json:"duration_ms" doc:"Total elapsed delivery duration in milliseconds"`
	IsTest        bool       `json:"is_test" doc:"Whether this delivery was triggered by an operator test-fire"`
	TriggeredAt   time.Time  `json:"triggered_at" doc:"UTC timestamp when delivery started"`
	CompletedAt   *time.Time `json:"completed_at,omitempty" doc:"UTC timestamp when delivery completed"`
	CreatedAt     time.Time  `json:"created_at" doc:"UTC creation timestamp"`
}

// WebhookDeliveryListResult holds a paginated page of webhook delivery audit records.
type WebhookDeliveryListResult struct {
	Items      []WebhookDelivery `json:"items" doc:"Delivery audit records ordered newest first"`
	Total      int               `json:"total" doc:"Total matching delivery records"`
	Page       int               `json:"page" doc:"Current 1-indexed page number"`
	PageSize   int               `json:"page_size" doc:"Items per page"`
	TotalPages int               `json:"total_pages" doc:"Total available pages"`
}

// CreateWebhookInput holds parameters to create a new outgoing webhook.
type CreateWebhookInput struct {
	Name           string
	URL            string
	PayloadFormat  string
	Events         []string
	AuthHeaderName string
	Secret         string
	Enabled        *bool
	TimeoutSeconds *int
	MaxRetries     *int
}

// UpdateWebhookInput holds partial update fields for an existing outgoing webhook.
type UpdateWebhookInput struct {
	Name           *string
	URL            *string
	PayloadFormat  *string
	Events         []string
	SetEvents      bool
	AuthHeaderName *string
	Secret         *string
	ClearSecret    bool
	Enabled        *bool
	TimeoutSeconds *int
	MaxRetries     *int
}

// Options configures async webhook delivery workers, HTTP client, and retry backoff.
type Options struct {
	WorkerCount            int
	QueueSize              int
	RetryBaseDelay         time.Duration
	RequestTimeoutOverride time.Duration
	HTTPClient             *http.Client
	NowFunc                func() time.Time
}
