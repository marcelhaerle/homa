package automation

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"sync"
	"time"
)

const (
	// ProviderTypeTechnitiumDNS identifies the built-in Technitium DNS Server provider.
	ProviderTypeTechnitiumDNS = "technitium_dns"
	// ProviderTypeCaddy identifies the built-in Caddy reverse proxy provider.
	ProviderTypeCaddy = "caddy"
	// ProviderTypeMiniprox identifies the built-in miniprox reverse proxy provider.
	ProviderTypeMiniprox = "miniprox"

	// CategoryDNS groups authoritative DNS automation providers.
	CategoryDNS = "dns"
	// CategoryReverseProxy groups HTTP/reverse-proxy automation providers.
	CategoryReverseProxy = "reverse_proxy"

	// TestStatusUntested indicates no connectivity test has run yet.
	TestStatusUntested = "untested"
	// TestStatusOK indicates the most recent connectivity test succeeded.
	TestStatusOK = "ok"
	// TestStatusError indicates the most recent connectivity test failed.
	TestStatusError = "error"

	// SyncStatusNever indicates no Plan/Apply run has completed yet.
	SyncStatusNever = "never"
	// SyncStatusOK indicates remote target matches Homa desired state.
	SyncStatusOK = "ok"
	// SyncStatusDrift indicates pending changes or external drift were detected on the target.
	SyncStatusDrift = "drift"
	// SyncStatusError indicates the most recent Plan or Apply failed.
	SyncStatusError = "error"

	// PlanStatusPending indicates a generated plan has changes awaiting explicit operator Apply.
	PlanStatusPending = "pending"
	// PlanStatusNoChanges indicates a generated plan confirmed desired and remote state match.
	PlanStatusNoChanges = "no_changes"
	// PlanStatusApplied indicates a plan was applied successfully.
	PlanStatusApplied = "applied"
	// PlanStatusStale indicates desired or remote state changed after the plan was generated.
	PlanStatusStale = "stale"
	// PlanStatusSuperseded indicates a newer plan replaced this pending plan.
	PlanStatusSuperseded = "superseded"
	// PlanStatusFailed indicates applying this plan encountered an error.
	PlanStatusFailed = "failed"

	// ActionCreate indicates a new remote resource will be created.
	ActionCreate = "create"
	// ActionUpdate indicates an existing remote resource will be updated.
	ActionUpdate = "update"
	// ActionDelete indicates a Homa-managed remote resource will be deleted.
	ActionDelete = "delete"
	// ActionNoOp indicates a managed resource is already in sync.
	ActionNoOp = "no_op"
	// ActionUnmanaged indicates an unmanaged remote resource left untouched by Homa.
	ActionUnmanaged = "unmanaged"

	// JobTypePlan identifies a background Plan execution job.
	JobTypePlan = "automation_plan"
	// JobTypeApply identifies a background Apply execution job.
	JobTypeApply = "automation_apply"
	// JobTypeAutoSync identifies an automatic Plan & Apply job triggered by inventory changes.
	JobTypeAutoSync = "automation_auto_sync"

	// MaskedSecretPlaceholder is the fixed write-only mask returned by API responses.
	MaskedSecretPlaceholder = "••••••••"
)

var (
	// ErrNotImplemented indicates a provider capability has not been implemented yet.
	ErrNotImplemented = errors.New("automation provider capability is not implemented")
	// ErrProviderAlreadyRegistered indicates a duplicate provider registration attempt.
	ErrProviderAlreadyRegistered = errors.New("automation provider already registered")
)

// FieldOption describes a selectable enum value for a provider configuration field.
type FieldOption struct {
	Value string `json:"value" doc:"Machine-readable option value"`
	Label string `json:"label" doc:"Human-readable option label"`
}

// ConfigFieldSchema describes a non-secret configuration field for a provider.
type ConfigFieldSchema struct {
	Key          string        `json:"key" doc:"JSON configuration key"`
	Label        string        `json:"label" doc:"Display label shown in the UI"`
	Type         string        `json:"type" doc:"Field input type (string, url, number, boolean, select)"`
	Required     bool          `json:"required" doc:"Whether the field is required"`
	Placeholder  string        `json:"placeholder,omitempty" doc:"Example placeholder value"`
	Description  string        `json:"description,omitempty" doc:"Helper text explaining the field"`
	DefaultValue string        `json:"default_value,omitempty" doc:"Default value if omitted"`
	Options      []FieldOption `json:"options,omitempty" doc:"Allowed values for select fields"`
	DeliveryMode string        `json:"delivery_mode,omitempty" doc:"Optional delivery mode filter when this field applies"`
}

// SecretFieldSchema describes a write-only encrypted credential field for a provider.
type SecretFieldSchema struct {
	Key          string `json:"key" doc:"Secret key stored encrypted in SQLite"`
	Label        string `json:"label" doc:"Display label shown in the UI"`
	Multiline    bool   `json:"multiline" doc:"Whether the UI should render a multiline monospace input (e.g. SSH keys)"`
	Required     bool   `json:"required" doc:"Whether the credential is required"`
	Placeholder  string `json:"placeholder,omitempty" doc:"Example placeholder value"`
	Description  string `json:"description,omitempty" doc:"Helper text explaining the credential"`
	DeliveryMode string `json:"delivery_mode,omitempty" doc:"Optional delivery mode filter when this secret applies"`
}

// ProviderDescriptor summarizes metadata and schema for a compiled-in Automation Provider.
type ProviderDescriptor struct {
	Type             string              `json:"type" doc:"Unique provider identifier (e.g. technitium_dns, caddy)"`
	DisplayName      string              `json:"display_name" doc:"Human-readable provider name"`
	Category         string              `json:"category" doc:"Infrastructure category (dns, reverse_proxy)"`
	Description      string              `json:"description" doc:"Summary of what this provider manages"`
	SupportsAutoSync bool                `json:"supports_auto_sync" doc:"Whether this provider supports per-target Auto-Sync"`
	DeliveryModes    []FieldOption       `json:"delivery_modes,omitempty" doc:"Supported delivery adapters for this provider"`
	ConfigFields     []ConfigFieldSchema `json:"config_fields" doc:"Non-secret configuration fields"`
	SecretFields     []SecretFieldSchema `json:"secret_fields" doc:"Write-only encrypted credential fields"`
}

// TargetRuntime holds a target's configuration and in-memory decrypted credentials
// passed to a Provider during connectivity tests, planning, and apply execution.
type TargetRuntime struct {
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	ProviderType string            `json:"provider_type"`
	Config       map[string]any    `json:"config"`
	Secrets      map[string]string `json:"-"`
	Scope        map[string]any    `json:"-"`
}

// InventorySnapshot carries the inventory inputs needed to render desired state for a target.
type InventorySnapshot struct {
	TargetID string         `json:"target_id"`
	Data     map[string]any `json:"data,omitempty"`
}

// DesiredState represents deterministic target configuration rendered from Homa inventory.
type DesiredState struct {
	Format    string           `json:"format"`
	Resources []map[string]any `json:"resources,omitempty"`
	Document  string           `json:"document,omitempty"`
	Checksum  string           `json:"checksum"`
	Metadata  map[string]any   `json:"metadata,omitempty"`
}

// RemoteState represents live state inspected from a remote automation target.
type RemoteState struct {
	Format             string           `json:"format"`
	Resources          []map[string]any `json:"resources,omitempty"`
	UnmanagedResources []map[string]any `json:"unmanaged_resources,omitempty"`
	Document           string           `json:"document,omitempty"`
	Checksum           string           `json:"checksum"`
	FetchedAt          time.Time        `json:"fetched_at"`
	Metadata           map[string]any   `json:"metadata,omitempty"`
}

// ResourceChange captures a single planned or applied mutation or detected external drift.
type ResourceChange struct {
	Action        string         `json:"action"`
	ResourceType  string         `json:"resource_type"`
	ResourceKey   string         `json:"resource_key"`
	Summary       string         `json:"summary"`
	Before        map[string]any `json:"before,omitempty"`
	After         map[string]any `json:"after,omitempty"`
	ExternalDrift bool           `json:"external_drift"`
}

// PlanSummary aggregates planned resource change counts.
type PlanSummary struct {
	Creates   int `json:"creates"`
	Updates   int `json:"updates"`
	Deletes   int `json:"deletes"`
	NoOps     int `json:"no_ops"`
	Drifts    int `json:"drifts"`
	Unmanaged int `json:"unmanaged"`
}

// PlanResult contains the structured and/or textual diff produced by ComputePlan.
type PlanResult struct {
	Changes          []ResourceChange `json:"changes"`
	Unmanaged        []ResourceChange `json:"unmanaged,omitempty"`
	UnifiedDiff      string           `json:"unified_diff,omitempty"`
	RenderedDocument string           `json:"rendered_document,omitempty"`
	DriftWarning     string           `json:"drift_warning,omitempty"`
	HasChanges       bool             `json:"has_changes"`
	HasDrift         bool             `json:"has_drift"`
	DesiredChecksum  string           `json:"desired_checksum"`
	RemoteChecksum   string           `json:"remote_checksum"`
	Summary          PlanSummary      `json:"summary"`
}

// ProgressEvent represents a real-time log/progress message emitted during ApplyPlan.
type ProgressEvent struct {
	Timestamp   time.Time `json:"timestamp"`
	Level       string    `json:"level"`
	ResourceKey string    `json:"resource_key,omitempty"`
	Message     string    `json:"message"`
	Completed   int       `json:"completed"`
	Total       int       `json:"total"`
}

// ApplyResult summarizes the outcome of executing an ApplyPlan operation.
type ApplyResult struct {
	Applied        int              `json:"applied"`
	Failed         int              `json:"failed"`
	Changes        []ResourceChange `json:"changes"`
	RemoteChecksum string           `json:"remote_checksum,omitempty"`
}

// ConnectionTestResult reports reachability and authentication status without mutating remote state.
type ConnectionTestResult struct {
	OK        bool              `json:"ok" doc:"Whether connectivity and authentication succeeded"`
	Message   string            `json:"message" doc:"Human-readable reachability or authentication feedback"`
	LatencyMS int64             `json:"latency_ms" doc:"Round-trip duration in milliseconds"`
	Details   map[string]string `json:"details,omitempty" doc:"Optional diagnostic metadata (never includes secrets)"`
	CheckedAt time.Time         `json:"checked_at" doc:"UTC timestamp when the check completed"`
}

// ConfigValidator validates provider-specific configuration and required secret presence.
type ConfigValidator interface {
	ValidateConfig(config map[string]any, configuredSecrets map[string]bool) error
}

// ConnectivityTester verifies target reachability and credentials without mutating remote infrastructure.
type ConnectivityTester interface {
	TestConnection(ctx context.Context, target TargetRuntime) (ConnectionTestResult, error)
}

// DesiredStateRenderer renders deterministic desired state from Homa's inventory.
type DesiredStateRenderer interface {
	RenderDesiredState(ctx context.Context, target TargetRuntime, snapshot InventorySnapshot) (DesiredState, error)
}

// RemoteStateInspector inspects live configuration on the remote target.
type RemoteStateInspector interface {
	InspectRemoteState(ctx context.Context, target TargetRuntime) (RemoteState, error)
}

// PlanCalculator computes a deterministic diff between desired and remote state.
type PlanCalculator interface {
	ComputePlan(ctx context.Context, target TargetRuntime, desired DesiredState, remote RemoteState) (PlanResult, error)
}

// ApplyExecutor applies a reviewed PlanResult and emits progress events.
type ApplyExecutor interface {
	ApplyPlan(ctx context.Context, target TargetRuntime, plan PlanResult, emit func(ProgressEvent)) (ApplyResult, error)
}

// Provider is the compiled-in automation provider contract implemented by Technitium DNS, Caddy,
// and future infrastructure providers.
type Provider interface {
	Descriptor() ProviderDescriptor
	ConfigValidator
	ConnectivityTester
	DesiredStateRenderer
	RemoteStateInspector
	PlanCalculator
	ApplyExecutor
}

// Registry maintains the compiled-in catalog of automation providers.
type Registry struct {
	mu        sync.RWMutex
	providers map[string]Provider
}

// NewRegistry returns an empty provider registry.
func NewRegistry() *Registry {
	return &Registry{
		providers: make(map[string]Provider),
	}
}

// DefaultRegistry returns a Registry populated with all compiled-in v1 providers
// (Technitium DNS, Caddy, and miniprox).
func DefaultRegistry(httpClient *http.Client) *Registry {
	reg := NewRegistry()
	_ = reg.Register(NewTechnitiumProvider(httpClient))
	_ = reg.Register(NewCaddyProvider(httpClient))
	_ = reg.Register(NewMiniproxProvider(httpClient))
	return reg
}

// Register adds a provider to the registry, rejecting duplicate provider types.
func (r *Registry) Register(p Provider) error {
	if p == nil {
		return errors.New("provider cannot be nil")
	}
	desc := p.Descriptor()
	if desc.Type == "" {
		return errors.New("provider type cannot be empty")
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.providers[desc.Type]; exists {
		return fmt.Errorf("%w: %s", ErrProviderAlreadyRegistered, desc.Type)
	}
	r.providers[desc.Type] = p
	return nil
}

// Get retrieves a registered provider by its type identifier.
func (r *Registry) Get(providerType string) (Provider, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p, ok := r.providers[providerType]
	return p, ok
}

// List returns descriptors for all registered providers sorted deterministically by type.
func (r *Registry) List() []ProviderDescriptor {
	r.mu.RLock()
	defer r.mu.RUnlock()

	types := make([]string, 0, len(r.providers))
	for t := range r.providers {
		types = append(types, t)
	}
	sort.Strings(types)

	result := make([]ProviderDescriptor, 0, len(types))
	for _, t := range types {
		result = append(result, r.providers[t].Descriptor())
	}
	return result
}
