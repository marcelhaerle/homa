package discovery

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"homa/internal/db"
	"homa/internal/inventory"
	"homa/internal/jobs"
	"homa/internal/webhooks"
)

// Actor identifies the authenticated user triggering a scan run.
type Actor struct {
	UserID *string
	Name   string
}

// ScanSubnetSummary describes an inventory subnet attached to a Scan Profile.
type ScanSubnetSummary struct {
	ID   string `json:"id" doc:"Inventory subnet ID"`
	Name string `json:"name" doc:"Inventory subnet name"`
	CIDR string `json:"cidr" doc:"Subnet CIDR prefix"`
}

// ScanProfile represents a configurable recurring or on-demand network scan profile.
type ScanProfile struct {
	ID            string              `json:"id" doc:"Unique scan profile identifier"`
	Name          string              `json:"name" doc:"Unique human-readable scan profile name"`
	Description   string              `json:"description,omitempty" doc:"Optional description of what this profile scans"`
	ProviderType  string              `json:"provider_type" doc:"Discovery provider type (e.g. pure_go_active)"`
	SubnetIDs     []string            `json:"subnet_ids" doc:"Linked inventory subnet IDs targeted by this profile"`
	Subnets       []ScanSubnetSummary `json:"subnets" doc:"Resolved inventory subnet metadata"`
	CIDRs         []string            `json:"cidrs" doc:"Explicit CIDR blocks targeted by this profile"`
	Ports         []int               `json:"ports" doc:"TCP ports scanned on discovered hosts"`
	ICMPPing      bool                `json:"icmp_ping" doc:"Whether ICMP Ping host discovery runs before TCP port scanning"`
	Concurrency   int                 `json:"concurrency" doc:"Maximum concurrent probes"`
	TimeoutMs     int                 `json:"timeout_ms" doc:"Per-probe timeout in milliseconds"`
	CronExpr      string              `json:"cron_expr,omitempty" doc:"Optional 5-field cron schedule (empty for manual-only)"`
	Enabled       bool                `json:"enabled" doc:"Whether this profile and its cron schedule are enabled"`
	ScheduleID    *string             `json:"schedule_id,omitempty" doc:"Linked SQLite job_schedules ID when scheduled"`
	NextRunAt     *time.Time          `json:"next_run_at,omitempty" doc:"Next scheduled UTC execution time when cron is enabled"`
	LastRunID     *string             `json:"last_run_id,omitempty" doc:"Most recent scan run ID"`
	LastRunStatus string              `json:"last_run_status" doc:"Outcome of most recent scan run (never, queued, running, succeeded, failed, interrupted)"`
	LastRunAt     *time.Time          `json:"last_run_at,omitempty" doc:"Timestamp of most recent scan run"`
	CreatedAt     time.Time           `json:"created_at" doc:"UTC creation timestamp"`
	UpdatedAt     time.Time           `json:"updated_at" doc:"UTC last-updated timestamp"`
}

// ScanRun represents a persisted execution of a Scan Profile with host/port progress counters.
type ScanRun struct {
	ID                  string     `json:"id" doc:"Unique scan run identifier"`
	ProfileID           string     `json:"profile_id" doc:"Parent scan profile ID"`
	ProfileName         string     `json:"profile_name" doc:"Snapshot of scan profile name"`
	ProviderType        string     `json:"provider_type" doc:"Discovery provider executed"`
	JobRunID            *string    `json:"job_run_id,omitempty" doc:"Linked background Job Run ID for SSE streaming and audit logs"`
	Status              string     `json:"status" doc:"Lifecycle status (queued, running, succeeded, failed, interrupted)"`
	TriggerSource       string     `json:"trigger_source" doc:"Trigger source (manual or schedule)"`
	TriggeredByName     string     `json:"triggered_by_name,omitempty" doc:"Operator or schedule name that initiated the run"`
	DiscoveryMode       string     `json:"discovery_mode,omitempty" doc:"Active host discovery mode used (arp_icmp, tcp_connect, etc.)"`
	DiscoveryModeReason string     `json:"discovery_mode_reason,omitempty" doc:"Explanation of active mode or unprivileged fallback"`
	Targets             []string   `json:"targets" doc:"Resolved CIDR targets scanned in this run"`
	Ports               []int      `json:"ports" doc:"TCP ports scanned in this run"`
	HostsTotal          int        `json:"hosts_total" doc:"Total expanded host addresses targeted"`
	HostsChecked        int        `json:"hosts_checked" doc:"Number of hosts probed so far"`
	LiveHosts           int        `json:"live_hosts" doc:"Number of live hosts discovered"`
	PortsTotal          int        `json:"ports_total" doc:"Total port probes scheduled"`
	PortsChecked        int        `json:"ports_checked" doc:"Number of port probes completed"`
	OpenPorts           int        `json:"open_ports" doc:"Total open ports discovered across live hosts"`
	FindingsCount       int        `json:"findings_count" doc:"Total persisted host findings"`
	ErrorMessage        string     `json:"error_message,omitempty" doc:"Failure or interruption details"`
	StartedAt           *time.Time `json:"started_at,omitempty" doc:"UTC timestamp when scan execution began"`
	FinishedAt          *time.Time `json:"finished_at,omitempty" doc:"UTC timestamp when scan execution finished"`
	CreatedAt           time.Time  `json:"created_at" doc:"UTC creation timestamp"`
	UpdatedAt           time.Time  `json:"updated_at" doc:"UTC last-updated timestamp"`
}

// ScanRunDetail pairs a persisted ScanRun with all normalized ScanFindings from that run.
type ScanRunDetail struct {
	Run      ScanRun       `json:"run" doc:"Scan run metadata and progress counters"`
	Findings []ScanFinding `json:"findings" doc:"Normalized discovered host and application findings"`
}

// TriggerScanResult returns both the persisted ScanRun and background JobRun for immediate SSE streaming.
type TriggerScanResult struct {
	ScanRun ScanRun     `json:"scan_run" doc:"Created scan run record"`
	JobRun  jobs.JobRun `json:"job_run" doc:"Linked background job run for /api/v1/jobs/{id}/events SSE streaming"`
}

// ScanRunListResult holds a paginated list of scan runs.
type ScanRunListResult struct {
	Items      []ScanRun `json:"items" doc:"Scan runs on the requested page"`
	Total      int       `json:"total" doc:"Total matching scan runs"`
	Page       int       `json:"page" doc:"Current 1-indexed page number"`
	PageSize   int       `json:"page_size" doc:"Items per page"`
	TotalPages int       `json:"total_pages" doc:"Total pages available"`
}

// CreateProfileInput defines parameters for creating a Scan Profile.
type CreateProfileInput struct {
	Name         string
	Description  string
	ProviderType string
	SubnetIDs    []string
	CIDRs        []string
	Ports        []int
	SetPorts     bool
	ICMPPing     *bool
	Concurrency  *int
	TimeoutMs    *int
	CronExpr     string
	Enabled      *bool
}

// UpdateProfileInput defines partial update fields for a Scan Profile.
type UpdateProfileInput struct {
	Name         *string
	Description  *string
	ProviderType *string
	SubnetIDs    []string
	SetSubnets   bool
	CIDRs        []string
	SetCIDRs     bool
	Ports        []int
	SetPorts     bool
	ICMPPing     *bool
	Concurrency  *int
	TimeoutMs    *int
	CronExpr     *string
	Enabled      *bool
}

// ListRunsInput filters and paginates scan run history.
type ListRunsInput struct {
	ProfileID string
	Status    string
	Page      int
	PageSize  int
}

// ScanCompleteHook is invoked when a scan run finishes successfully with its normalized findings.
// This extension seam enables Ticket 13 (Discovery Inbox reconciliation and known-asset telemetry).
type ScanCompleteHook func(ctx context.Context, run ScanRun, findings []ScanFinding)

// Service orchestrates Scan Profiles, cron schedule synchronization, scan execution, and persisted findings.
type Service struct {
	repo     db.DiscoveryRepository
	inv      *inventory.Service
	runner   *jobs.Runner
	registry *Registry
	nowFunc  func() time.Time

	hooksMu        sync.RWMutex
	onScanComplete []ScanCompleteHook
	eventHook      func(webhooks.Event)

	triageMu sync.Mutex
}

// NewService constructs a discovery Service backed by a DiscoveryRepository and provider Registry.
func NewService(repo db.DiscoveryRepository, registry *Registry) *Service {
	if registry == nil {
		registry = DefaultRegistry(nil)
	}
	return &Service{
		repo:     repo,
		registry: registry,
		nowFunc:  func() time.Time { return time.Now().UTC() },
	}
}

// ConfigureEngine attaches Inventory lookups and registers the network_scan handler with jobs.Runner.
func (s *Service) ConfigureEngine(inv *inventory.Service, runner *jobs.Runner) {
	s.inv = inv
	s.runner = runner
	if runner != nil {
		runner.RegisterHandler(JobTypeNetworkScan, s.runScanJob)
	}
}

// RecoverInterrupted marks any scan_runs left in running state from an unclean shutdown as interrupted.
func (s *Service) RecoverInterrupted(ctx context.Context) error {
	if s.repo == nil {
		return nil
	}
	recovered, err := s.repo.RecoverInterruptedScanRuns(ctx, s.nowFunc())
	if err != nil {
		return err
	}
	for _, run := range recovered {
		runID := run.ID
		_, _ = s.repo.UpdateScanProfileLastRun(ctx, run.ProfileID, &runID, run.Status, run.FinishedAt, s.nowFunc())
	}
	return nil
}

// OnScanComplete registers a callback executed after a scan succeeds and findings are persisted.
func (s *Service) OnScanComplete(hook ScanCompleteHook) {
	if hook == nil {
		return
	}
	s.hooksMu.Lock()
	defer s.hooksMu.Unlock()
	s.onScanComplete = append(s.onScanComplete, hook)
}

// SetEventHook registers a non-blocking notification emitter for discovery lifecycle events.
func (s *Service) SetEventHook(fn func(webhooks.Event)) {
	s.hooksMu.Lock()
	defer s.hooksMu.Unlock()
	s.eventHook = fn
}

func (s *Service) emitWebhookEvent(ev webhooks.Event) {
	s.hooksMu.RLock()
	fn := s.eventHook
	s.hooksMu.RUnlock()
	if fn != nil {
		fn(ev)
	}
}

// ListProviders returns descriptors for all compiled-in Discovery Providers.
func (s *Service) ListProviders() []ScanProviderDescriptor {
	return s.registry.List()
}

// ListProfiles returns all configured scan profiles with resolved subnet info and next cron times.
func (s *Service) ListProfiles(ctx context.Context) ([]ScanProfile, error) {
	records, err := s.repo.ListAllScanProfiles(ctx)
	if err != nil {
		return nil, err
	}
	subnetsByID := s.loadSubnetMap(ctx)
	schedulesByID := s.loadScheduleMap(ctx)

	out := make([]ScanProfile, 0, len(records))
	for _, rec := range records {
		out = append(out, s.toScanProfile(rec, subnetsByID, schedulesByID))
	}
	return out, nil
}

// GetProfile returns a single scan profile by ID.
func (s *Service) GetProfile(ctx context.Context, id string) (ScanProfile, error) {
	rec, err := s.repo.GetScanProfileByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ScanProfile{}, ErrNotFound
		}
		return ScanProfile{}, err
	}
	return s.toScanProfile(rec, s.loadSubnetMap(ctx), s.loadScheduleMap(ctx)), nil
}

// CreateProfile validates targets, ports, concurrency, and optional cron expression, persists the profile,
// and creates a linked SQLite cron schedule if cron_expr is set.
func (s *Service) CreateProfile(ctx context.Context, in CreateProfileInput) (ScanProfile, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return ScanProfile{}, fmt.Errorf("%w: profile name is required", ErrValidation)
	}
	providerType := strings.TrimSpace(in.ProviderType)
	if providerType == "" {
		providerType = ProviderTypePureGoActive
	}
	if _, ok := s.registry.Get(providerType); !ok {
		return ScanProfile{}, fmt.Errorf("%w: unsupported discovery provider %q", ErrValidation, providerType)
	}

	subnetIDs, resolvedSubnets, err := s.validateSubnets(ctx, in.SubnetIDs)
	if err != nil {
		return ScanProfile{}, err
	}
	cidrs, err := validateCIDRs(in.CIDRs)
	if err != nil {
		return ScanProfile{}, err
	}
	if len(subnetIDs) == 0 && len(cidrs) == 0 {
		return ScanProfile{}, fmt.Errorf("%w: at least one inventory subnet or explicit CIDR is required", ErrValidation)
	}

	// Ensure expanded host count stays within MaxScanHosts.
	if _, err := expandTargetHosts(resolvedSubnets, cidrs); err != nil {
		return ScanProfile{}, err
	}

	var ports []int
	if in.SetPorts || len(in.Ports) > 0 {
		ports, err = validatePorts(in.Ports)
		if err != nil {
			return ScanProfile{}, err
		}
	} else {
		ports = append([]int(nil), DefaultHomelabPorts...)
	}
	concurrency := DefaultConcurrency
	if in.Concurrency != nil {
		concurrency = *in.Concurrency
	}
	if concurrency < 1 || concurrency > MaxConcurrency {
		return ScanProfile{}, fmt.Errorf("%w: concurrency must be between 1 and %d", ErrValidation, MaxConcurrency)
	}
	timeoutMs := DefaultTimeoutMs
	if in.TimeoutMs != nil {
		timeoutMs = *in.TimeoutMs
	}
	if timeoutMs < MinTimeoutMs || timeoutMs > MaxTimeoutMs {
		return ScanProfile{}, fmt.Errorf("%w: timeout_ms must be between %d and %d", ErrValidation, MinTimeoutMs, MaxTimeoutMs)
	}

	cronExpr := strings.TrimSpace(in.CronExpr)
	if cronExpr != "" {
		if _, cronErr := jobs.ParseCron(cronExpr); cronErr != nil {
			return ScanProfile{}, fmt.Errorf("%w: %w", ErrValidation, cronErr)
		}
	}

	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	icmpPing := true
	if in.ICMPPing != nil {
		icmpPing = *in.ICMPPing
	}
	if err := validateDiscoveryMethods(icmpPing, ports); err != nil {
		return ScanProfile{}, err
	}

	profileID := uuid.NewString()
	now := s.nowFunc()

	var scheduleID *string
	if cronExpr != "" && s.runner != nil {
		sched, schedErr := s.createProfileSchedule(ctx, profileID, name, cronExpr, enabled)
		if schedErr != nil {
			return ScanProfile{}, schedErr
		}
		sid := sched.ID
		scheduleID = &sid
	}

	created, err := s.repo.CreateScanProfile(ctx, db.ScanProfileRecord{
		ID:            profileID,
		Name:          name,
		Description:   strings.TrimSpace(in.Description),
		ProviderType:  providerType,
		SubnetIDsJSON: mustMarshalJSON(subnetIDs, "[]"),
		CIDRsJSON:     mustMarshalJSON(cidrs, "[]"),
		PortsJSON:     mustMarshalJSON(ports, "[]"),
		ICMPPing:      icmpPing,
		Concurrency:   concurrency,
		TimeoutMs:     timeoutMs,
		CronExpr:      cronExpr,
		Enabled:       enabled,
		ScheduleID:    scheduleID,
		LastRunStatus: "never",
		CreatedAt:     now,
		UpdatedAt:     now,
	})
	if err != nil {
		if scheduleID != nil && s.runner != nil {
			_ = s.runner.DeleteSchedule(ctx, *scheduleID)
		}
		if errors.Is(err, db.ErrConflict) {
			return ScanProfile{}, fmt.Errorf("%w: scan profile named %q already exists", ErrConflict, name)
		}
		return ScanProfile{}, err
	}

	return s.toScanProfile(created, s.loadSubnetMap(ctx), s.loadScheduleMap(ctx)), nil
}

// UpdateProfile updates an existing scan profile and synchronizes its linked cron schedule.
func (s *Service) UpdateProfile(ctx context.Context, id string, in UpdateProfileInput) (ScanProfile, error) {
	existing, err := s.repo.GetScanProfileByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ScanProfile{}, ErrNotFound
		}
		return ScanProfile{}, err
	}

	name := existing.Name
	if in.Name != nil {
		trimmed := strings.TrimSpace(*in.Name)
		if trimmed == "" {
			return ScanProfile{}, fmt.Errorf("%w: profile name cannot be empty", ErrValidation)
		}
		name = trimmed
	}
	description := existing.Description
	if in.Description != nil {
		description = strings.TrimSpace(*in.Description)
	}
	providerType := existing.ProviderType
	if in.ProviderType != nil {
		trimmed := strings.TrimSpace(*in.ProviderType)
		if _, ok := s.registry.Get(trimmed); !ok {
			return ScanProfile{}, fmt.Errorf("%w: unsupported discovery provider %q", ErrValidation, trimmed)
		}
		providerType = trimmed
	}

	subnetIDs := decodeStringSlice(existing.SubnetIDsJSON)
	if in.SetSubnets {
		subnetIDs = in.SubnetIDs
	}
	validatedSubnetIDs, resolvedSubnets, err := s.validateSubnets(ctx, subnetIDs)
	if err != nil {
		return ScanProfile{}, err
	}

	cidrs := decodeStringSlice(existing.CIDRsJSON)
	if in.SetCIDRs {
		cidrs = in.CIDRs
	}
	validatedCIDRs, err := validateCIDRs(cidrs)
	if err != nil {
		return ScanProfile{}, err
	}
	if len(validatedSubnetIDs) == 0 && len(validatedCIDRs) == 0 {
		return ScanProfile{}, fmt.Errorf("%w: at least one inventory subnet or explicit CIDR is required", ErrValidation)
	}
	if _, err := expandTargetHosts(resolvedSubnets, validatedCIDRs); err != nil {
		return ScanProfile{}, err
	}

	ports := decodeIntSlice(existing.PortsJSON)
	if in.SetPorts {
		ports, err = validatePorts(in.Ports)
		if err != nil {
			return ScanProfile{}, err
		}
	}

	concurrency := existing.Concurrency
	if in.Concurrency != nil {
		concurrency = *in.Concurrency
		if concurrency < 1 || concurrency > MaxConcurrency {
			return ScanProfile{}, fmt.Errorf("%w: concurrency must be between 1 and %d", ErrValidation, MaxConcurrency)
		}
	}
	timeoutMs := existing.TimeoutMs
	if in.TimeoutMs != nil {
		timeoutMs = *in.TimeoutMs
		if timeoutMs < MinTimeoutMs || timeoutMs > MaxTimeoutMs {
			return ScanProfile{}, fmt.Errorf("%w: timeout_ms must be between %d and %d", ErrValidation, MinTimeoutMs, MaxTimeoutMs)
		}
	}

	cronExpr := existing.CronExpr
	if in.CronExpr != nil {
		cronExpr = strings.TrimSpace(*in.CronExpr)
		if cronExpr != "" {
			if _, cronErr := jobs.ParseCron(cronExpr); cronErr != nil {
				return ScanProfile{}, fmt.Errorf("%w: %w", ErrValidation, cronErr)
			}
		}
	}

	enabled := existing.Enabled
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	icmpPing := existing.ICMPPing
	if in.ICMPPing != nil {
		icmpPing = *in.ICMPPing
	}
	if err := validateDiscoveryMethods(icmpPing, ports); err != nil {
		return ScanProfile{}, err
	}

	now := s.nowFunc()
	// Persist scan_profiles first so name uniqueness conflicts (409) never mutate or delete an existing schedule.
	updated, err := s.repo.UpdateScanProfile(ctx, db.ScanProfileRecord{
		ID:            existing.ID,
		Name:          name,
		Description:   description,
		ProviderType:  providerType,
		SubnetIDsJSON: mustMarshalJSON(validatedSubnetIDs, "[]"),
		CIDRsJSON:     mustMarshalJSON(validatedCIDRs, "[]"),
		PortsJSON:     mustMarshalJSON(ports, "[]"),
		ICMPPing:      icmpPing,
		Concurrency:   concurrency,
		TimeoutMs:     timeoutMs,
		CronExpr:      cronExpr,
		Enabled:       enabled,
		ScheduleID:    existing.ScheduleID,
		UpdatedAt:     now,
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ScanProfile{}, ErrNotFound
		}
		if errors.Is(err, db.ErrConflict) {
			return ScanProfile{}, fmt.Errorf("%w: scan profile named %q already exists", ErrConflict, name)
		}
		return ScanProfile{}, err
	}

	scheduleID := existing.ScheduleID
	scheduleIDChanged := false
	if s.runner != nil {
		switch {
		case cronExpr == "":
			if scheduleID != nil {
				_ = s.runner.DeleteSchedule(ctx, *scheduleID)
				scheduleID = nil
				scheduleIDChanged = true
			}
		case scheduleID != nil:
			schedName := scheduleNameForProfile(name, existing.ID)
			payload := profileSchedulePayload(existing.ID, name)
			_, updErr := s.runner.UpdateSchedule(ctx, *scheduleID, jobs.UpdateScheduleInput{
				Name:       &schedName,
				CronExpr:   &cronExpr,
				Enabled:    &enabled,
				Payload:    payload,
				SetPayload: true,
			})
			if errors.Is(updErr, jobs.ErrNotFound) {
				sched, createErr := s.createProfileSchedule(ctx, existing.ID, name, cronExpr, enabled)
				if createErr != nil {
					return ScanProfile{}, createErr
				}
				sid := sched.ID
				scheduleID = &sid
				scheduleIDChanged = true
			} else if updErr != nil {
				return ScanProfile{}, updErr
			}
		default:
			sched, createErr := s.createProfileSchedule(ctx, existing.ID, name, cronExpr, enabled)
			if createErr != nil {
				return ScanProfile{}, createErr
			}
			sid := sched.ID
			scheduleID = &sid
			scheduleIDChanged = true
		}
	}

	if scheduleIDChanged {
		updated.ScheduleID = scheduleID
		updated.UpdatedAt = s.nowFunc()
		if synced, syncErr := s.repo.UpdateScanProfile(ctx, updated); syncErr == nil {
			updated = synced
		}
	}
	return s.toScanProfile(updated, s.loadSubnetMap(ctx), s.loadScheduleMap(ctx)), nil
}

// DeleteProfile deletes a scan profile and cleans up its linked cron schedule.
func (s *Service) DeleteProfile(ctx context.Context, id string) error {
	existing, err := s.repo.GetScanProfileByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if existing.ScheduleID != nil && s.runner != nil {
		_ = s.runner.DeleteSchedule(ctx, *existing.ScheduleID)
	}
	deleted, err := s.repo.DeleteScanProfile(ctx, id)
	if err != nil {
		return err
	}
	if !deleted {
		return ErrNotFound
	}
	return nil
}

// TriggerScan queues an on-demand background scan run for the specified profile.
func (s *Service) TriggerScan(ctx context.Context, profileID string, actor Actor) (TriggerScanResult, error) {
	if s.runner == nil {
		return TriggerScanResult{}, fmt.Errorf("%w: job runner is not configured", ErrValidation)
	}
	profile, err := s.repo.GetScanProfileByID(ctx, profileID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return TriggerScanResult{}, ErrNotFound
		}
		return TriggerScanResult{}, err
	}
	if !profile.Enabled {
		return TriggerScanResult{}, fmt.Errorf("%w: enable profile %q before running a scan", ErrProfileDisabled, profile.Name)
	}
	if _, ok := s.registry.Get(profile.ProviderType); !ok {
		return TriggerScanResult{}, fmt.Errorf("%w: unsupported discovery provider %q", ErrValidation, profile.ProviderType)
	}

	resolvedTargets, _, err := s.resolveProfileTargets(ctx, profile)
	if err != nil {
		return TriggerScanResult{}, err
	}

	scanRunID := uuid.NewString()
	now := s.nowFunc()
	pid := profile.ID
	ports := decodeIntSlice(profile.PortsJSON)

	// Enqueue job first so overlap protection rejects duplicates before inserting a scan_run row.
	jobRun, err := s.runner.Enqueue(ctx, jobs.EnqueueInput{
		JobType:           JobTypeNetworkScan,
		TargetType:        "scan_profile",
		TargetID:          &pid,
		TargetName:        profile.Name,
		DedupeKey:         profileDedupeKey(profile.ID),
		TriggerSource:     jobs.TriggerManual,
		TriggeredByUserID: actor.UserID,
		TriggeredByName:   actor.Name,
		Payload: map[string]any{
			"profile_id":  profile.ID,
			"scan_run_id": scanRunID,
			"target_id":   profile.ID,
			"target_type": "scan_profile",
			"target_name": profile.Name,
		},
	})
	if err != nil {
		if errors.Is(err, jobs.ErrOverlap) {
			return TriggerScanResult{}, ErrJobOverlap
		}
		return TriggerScanResult{}, err
	}

	jrid := jobRun.ID
	createdQueued := true
	scanRec, err := s.repo.CreateScanRun(ctx, db.ScanRunRecord{
		ID:              scanRunID,
		ProfileID:       profile.ID,
		ProfileName:     profile.Name,
		ProviderType:    profile.ProviderType,
		JobRunID:        &jrid,
		Status:          jobs.StatusQueued,
		TriggerSource:   jobs.TriggerManual,
		TriggeredByName: actor.Name,
		TargetsJSON:     mustMarshalJSON(resolvedTargets, "[]"),
		PortsJSON:       mustMarshalJSON(ports, "[]"),
		CreatedAt:       now,
		UpdatedAt:       now,
	})
	if err != nil {
		createdQueued = false
		// If worker already created the row, load it cleanly without regressing last_run_status.
		if existingRun, getErr := s.repo.GetScanRunByID(ctx, scanRunID); getErr == nil {
			scanRec = existingRun
		} else {
			return TriggerScanResult{}, err
		}
	}

	if createdQueued && scanRec.Status == jobs.StatusQueued {
		_, _ = s.repo.UpdateScanProfileLastRun(ctx, profile.ID, &scanRunID, jobs.StatusQueued, &now, now)
	}

	return TriggerScanResult{
		ScanRun: toScanRun(scanRec),
		JobRun:  jobRun,
	}, nil
}

// ListRuns returns filtered, paginated scan run history.
func (s *Service) ListRuns(ctx context.Context, in ListRunsInput) (ScanRunListResult, error) {
	var (
		rows []db.ScanRunRecord
		err  error
	)
	if strings.TrimSpace(in.ProfileID) != "" {
		rows, err = s.repo.ListScanRunsByProfileID(ctx, strings.TrimSpace(in.ProfileID))
	} else {
		rows, err = s.repo.ListAllScanRuns(ctx)
	}
	if err != nil {
		return ScanRunListResult{}, err
	}

	statusFilter := strings.TrimSpace(in.Status)
	filtered := make([]ScanRun, 0, len(rows))
	for _, row := range rows {
		if statusFilter != "" && row.Status != statusFilter {
			continue
		}
		filtered = append(filtered, toScanRun(row))
	}

	page := in.Page
	if page < 1 {
		page = 1
	}
	pageSize := in.PageSize
	if pageSize < 1 {
		pageSize = 25
	}
	if pageSize > 100 {
		pageSize = 100
	}

	total := len(filtered)
	totalPages := 0
	if total > 0 {
		totalPages = (total + pageSize - 1) / pageSize
	}
	start := (page - 1) * pageSize
	if start >= total {
		return ScanRunListResult{
			Items:      []ScanRun{},
			Total:      total,
			Page:       page,
			PageSize:   pageSize,
			TotalPages: totalPages,
		}, nil
	}
	end := min(start+pageSize, total)
	return ScanRunListResult{
		Items:      filtered[start:end],
		Total:      total,
		Page:       page,
		PageSize:   pageSize,
		TotalPages: totalPages,
	}, nil
}

// GetRunDetail returns a scan run along with all persisted structured findings.
func (s *Service) GetRunDetail(ctx context.Context, id string) (ScanRunDetail, error) {
	rec, err := s.repo.GetScanRunByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ScanRunDetail{}, ErrNotFound
		}
		return ScanRunDetail{}, err
	}
	findingRows, err := s.repo.ListScanFindingsByRunID(ctx, rec.ID)
	if err != nil {
		return ScanRunDetail{}, err
	}
	findings := make([]ScanFinding, 0, len(findingRows))
	for _, row := range findingRows {
		findings = append(findings, toScanFinding(row))
	}
	return ScanRunDetail{
		Run:      toScanRun(rec),
		Findings: findings,
	}, nil
}

func (s *Service) runScanJob(ctx context.Context, rc *jobs.RunContext) (map[string]any, error) {
	payload := rc.Payload()
	profileID, _ := payload["profile_id"].(string)
	profileID = strings.TrimSpace(profileID)
	if profileID == "" && rc.Run().TargetID != nil {
		profileID = *rc.Run().TargetID
	}
	if profileID == "" {
		return nil, fmt.Errorf("network_scan job missing profile_id")
	}

	profile, err := s.repo.GetScanProfileByID(ctx, profileID)
	if err != nil {
		return nil, fmt.Errorf("load scan profile %q: %w", profileID, err)
	}

	provider, ok := s.registry.Get(profile.ProviderType)
	if !ok {
		return nil, fmt.Errorf("unregistered discovery provider %q", profile.ProviderType)
	}

	resolvedCIDRs, targetHosts, err := s.resolveProfileTargets(ctx, profile)
	if err != nil {
		return nil, err
	}

	ports := decodeIntSlice(profile.PortsJSON)

	scanRunID, _ := payload["scan_run_id"].(string)
	scanRunID = strings.TrimSpace(scanRunID)
	jobRunID := rc.Run().ID
	startedAt := s.nowFunc()

	var scanRec db.ScanRunRecord
	if scanRunID != "" {
		existing, getErr := s.repo.GetScanRunByID(ctx, scanRunID)
		if getErr == nil {
			scanRec = existing
		}
	}
	if scanRec.ID == "" {
		if scanRunID == "" {
			scanRunID = uuid.NewString()
		}
		jrid := jobRunID
		created, createErr := s.repo.CreateScanRun(ctx, db.ScanRunRecord{
			ID:              scanRunID,
			ProfileID:       profile.ID,
			ProfileName:     profile.Name,
			ProviderType:    profile.ProviderType,
			JobRunID:        &jrid,
			Status:          jobs.StatusRunning,
			TriggerSource:   rc.Run().TriggerSource,
			TriggeredByName: rc.Run().TriggeredByName,
			TargetsJSON:     mustMarshalJSON(resolvedCIDRs, "[]"),
			PortsJSON:       mustMarshalJSON(ports, "[]"),
			HostsTotal:      len(targetHosts),
			PortsTotal:      len(targetHosts) * len(ports),
			StartedAt:       &startedAt,
			CreatedAt:       startedAt,
			UpdatedAt:       startedAt,
		})
		if createErr != nil {
			return nil, fmt.Errorf("create scan run record: %w", createErr)
		}
		scanRec = created
	}

	scanRec.Status = jobs.StatusRunning
	scanRec.TargetsJSON = mustMarshalJSON(resolvedCIDRs, "[]")
	scanRec.PortsJSON = mustMarshalJSON(ports, "[]")
	scanRec.HostsTotal = len(targetHosts)
	scanRec.PortsTotal = len(targetHosts) * len(ports)
	scanRec.StartedAt = &startedAt
	scanRec.UpdatedAt = startedAt
	if updated, updErr := s.repo.UpdateScanRunProgress(ctx, scanRec); updErr == nil {
		scanRec = updated
	}
	_, _ = s.repo.UpdateScanProfileLastRun(ctx, profile.ID, &scanRec.ID, jobs.StatusRunning, &startedAt, startedAt)

	_ = rc.Log(ctx, jobs.LogLevelInfo, fmt.Sprintf("Starting scan profile %q (%s) across %d target CIDR(s) (%d host(s)).", profile.Name, profile.ProviderType, len(resolvedCIDRs), len(targetHosts)), map[string]any{
		"scan_run_id":   scanRec.ID,
		"profile_id":    profile.ID,
		"provider_type": profile.ProviderType,
		"targets":       resolvedCIDRs,
		"hosts_total":   len(targetHosts),
		"ports":         ports,
	})

	var persistedMu sync.Mutex
	persistedFindings := make([]ScanFinding, 0)

	result, scanErr := provider.Scan(ctx, ScanRequest{
		ProfileID:   profile.ID,
		ProfileName: profile.Name,
		ScanRunID:   scanRec.ID,
		Hosts:       targetHosts,
		CIDRs:       resolvedCIDRs,
		Ports:       ports,
		ICMPPing:    profile.ICMPPing,
		Concurrency: profile.Concurrency,
		Timeout:     time.Duration(profile.TimeoutMs) * time.Millisecond,
	}, func(ev ScanProgress) {
		now := s.nowFunc()
		persistedMu.Lock()
		if ev.Finding != nil {
			saved, insertErr := s.repo.InsertScanFinding(ctx, toScanFindingRecord(*ev.Finding, now))
			if insertErr != nil {
				slog.Warn("failed to persist incremental scan finding", "scan_run_id", scanRec.ID, "ip", ev.Finding.IPAddress, "error", insertErr)
			} else {
				persistedFindings = append(persistedFindings, toScanFinding(saved))
			}
		}
		findingsCount := len(persistedFindings)

		if ev.DiscoveryMode != "" {
			scanRec.DiscoveryMode = ev.DiscoveryMode
		}
		if ev.DiscoveryModeReason != "" {
			scanRec.DiscoveryModeReason = ev.DiscoveryModeReason
		}
		if ev.HostsTotal > 0 {
			scanRec.HostsTotal = ev.HostsTotal
		}
		if ev.HostsChecked > scanRec.HostsChecked {
			scanRec.HostsChecked = ev.HostsChecked
		}
		if ev.LiveHosts > scanRec.LiveHosts {
			scanRec.LiveHosts = ev.LiveHosts
		}
		if ev.PortsTotal > 0 {
			scanRec.PortsTotal = ev.PortsTotal
		}
		if ev.PortsChecked > scanRec.PortsChecked {
			scanRec.PortsChecked = ev.PortsChecked
		}
		if ev.OpenPorts > scanRec.OpenPorts {
			scanRec.OpenPorts = ev.OpenPorts
		}
		scanRec.FindingsCount = findingsCount
		scanRec.UpdatedAt = now
		_, _ = s.repo.UpdateScanRunProgress(ctx, scanRec)
		snap := scanRec
		persistedMu.Unlock()

		if ev.Total > 0 {
			_ = rc.SetProgress(ctx, ev.Completed, ev.Total)
		}
		if ev.Message != "" {
			fields := make(map[string]any, len(ev.Fields)+8)
			for k, v := range ev.Fields {
				fields[k] = v
			}
			fields["scan_run_id"] = snap.ID
			fields["discovery_mode"] = snap.DiscoveryMode
			fields["hosts_checked"] = snap.HostsChecked
			fields["hosts_total"] = snap.HostsTotal
			fields["live_hosts"] = snap.LiveHosts
			fields["ports_checked"] = snap.PortsChecked
			fields["ports_total"] = snap.PortsTotal
			fields["open_ports"] = snap.OpenPorts
			_ = rc.Log(ctx, ev.Level, ev.Message, fields)
		}
	})

	finishedAt := s.nowFunc()
	if scanErr != nil {
		scanRec.Status = jobs.StatusFailed
		scanRec.ErrorMessage = scanErr.Error()
		scanRec.FinishedAt = &finishedAt
		scanRec.UpdatedAt = finishedAt
		_, _ = s.repo.CompleteScanRun(ctx, scanRec)
		_, _ = s.repo.UpdateScanProfileLastRun(ctx, profile.ID, &scanRec.ID, jobs.StatusFailed, &finishedAt, finishedAt)
		return map[string]any{
			"scan_run_id":    scanRec.ID,
			"discovery_mode": scanRec.DiscoveryMode,
			"hosts_checked":  scanRec.HostsChecked,
			"live_hosts":     scanRec.LiveHosts,
			"open_ports":     scanRec.OpenPorts,
		}, scanErr
	}

	// Persist any findings returned in result.Findings that weren't already emitted incrementally
	// (important for future API collectors or custom Discovery Providers).
	persistedMu.Lock()
	alreadySaved := make(map[string]struct{}, len(persistedFindings))
	for _, f := range persistedFindings {
		alreadySaved[f.IPAddress] = struct{}{}
	}
	for _, f := range result.Findings {
		if _, exists := alreadySaved[f.IPAddress]; exists {
			continue
		}
		if f.ID == "" {
			f.ID = uuid.NewString()
		}
		f.ScanRunID = scanRec.ID
		f.ProfileID = profile.ID
		if f.ProviderType == "" {
			f.ProviderType = profile.ProviderType
		}
		if f.DiscoveredAt.IsZero() {
			f.DiscoveredAt = finishedAt
		}
		saved, insertErr := s.repo.InsertScanFinding(ctx, toScanFindingRecord(f, finishedAt))
		if insertErr == nil {
			persistedFindings = append(persistedFindings, toScanFinding(saved))
		}
	}
	finalFindings := make([]ScanFinding, len(persistedFindings))
	copy(finalFindings, persistedFindings)
	persistedMu.Unlock()

	if result.DiscoveryMode != "" {
		scanRec.DiscoveryMode = result.DiscoveryMode
	}
	if result.DiscoveryModeReason != "" {
		scanRec.DiscoveryModeReason = result.DiscoveryModeReason
	}
	scanRec.Status = jobs.StatusSucceeded
	scanRec.HostsTotal = result.HostsTotal
	scanRec.HostsChecked = result.HostsChecked
	scanRec.LiveHosts = result.LiveHosts
	scanRec.PortsTotal = result.PortsTotal
	scanRec.PortsChecked = result.PortsChecked
	scanRec.OpenPorts = result.OpenPorts
	scanRec.FindingsCount = len(finalFindings)
	scanRec.ErrorMessage = ""
	scanRec.FinishedAt = &finishedAt
	scanRec.UpdatedAt = finishedAt

	// Reconcile findings against inventory & Discovery Inbox before marking the scan run terminal
	// so callers polling scan_runs immediately observe updated telemetry and inbox items.
	preCompleteRun := toScanRun(scanRec)
	reconcileSummary, recErr := s.reconcileScanRun(ctx, preCompleteRun, finalFindings)
	if recErr != nil {
		slog.Warn("discovery reconciliation failed", "scan_run_id", scanRec.ID, "error", recErr)
	} else {
		_ = rc.Log(ctx, jobs.LogLevelInfo, fmt.Sprintf("Reconciled inventory telemetry (%d nodes online, %d offline; %d IPs online, %d offline; %d services online, %d offline) and Discovery Inbox (%d new, %d updated, %d suppressed).",
			reconcileSummary.NodesOnline, reconcileSummary.NodesOffline,
			reconcileSummary.IPsOnline, reconcileSummary.IPsOffline,
			reconcileSummary.ServicesOnline, reconcileSummary.ServicesOffline,
			reconcileSummary.InboxCreated, reconcileSummary.InboxUpdated, reconcileSummary.InboxSuppressed), map[string]any{
			"phase":            "reconcile",
			"scan_run_id":      scanRec.ID,
			"inbox_created":    reconcileSummary.InboxCreated,
			"inbox_updated":    reconcileSummary.InboxUpdated,
			"inbox_suppressed": reconcileSummary.InboxSuppressed,
		})
		if reconcileSummary.InboxCreated > 0 {
			s.emitWebhookEvent(webhooks.Event{
				Type:      webhooks.EventDiscoveryNewItems,
				Title:     fmt.Sprintf("Discovery found %d new item(s) on %s", reconcileSummary.InboxCreated, profile.Name),
				Message:   fmt.Sprintf("Scan profile %q staged %d new Discovery Inbox item(s) (%d live hosts, %d open ports).", profile.Name, reconcileSummary.InboxCreated, scanRec.LiveHosts, scanRec.OpenPorts),
				Severity:  webhooks.SeverityWarning,
				Timestamp: finishedAt,
				Data: map[string]any{
					"scan_run_id":   scanRec.ID,
					"profile_id":    profile.ID,
					"profile_name":  profile.Name,
					"inbox_created": reconcileSummary.InboxCreated,
					"inbox_updated": reconcileSummary.InboxUpdated,
					"live_hosts":    scanRec.LiveHosts,
					"open_ports":    scanRec.OpenPorts,
				},
			})
		}
	}

	completedRec, err := s.repo.CompleteScanRun(ctx, scanRec)
	if err == nil {
		scanRec = completedRec
	}
	_, _ = s.repo.UpdateScanProfileLastRun(ctx, profile.ID, &scanRec.ID, jobs.StatusSucceeded, &finishedAt, finishedAt)

	_ = rc.SetProgress(ctx, max(scanRec.HostsTotal, 1), max(scanRec.HostsTotal, 1))
	_ = rc.Log(ctx, jobs.LogLevelInfo, fmt.Sprintf("Scan finished in %s mode: %d/%d live hosts, %d open port(s), %d finding(s).", scanRec.DiscoveryMode, scanRec.LiveHosts, scanRec.HostsTotal, scanRec.OpenPorts, scanRec.FindingsCount), map[string]any{
		"phase":          "complete",
		"scan_run_id":    scanRec.ID,
		"discovery_mode": scanRec.DiscoveryMode,
		"hosts_checked":  scanRec.HostsChecked,
		"hosts_total":    scanRec.HostsTotal,
		"live_hosts":     scanRec.LiveHosts,
		"ports_checked":  scanRec.PortsChecked,
		"ports_total":    scanRec.PortsTotal,
		"open_ports":     scanRec.OpenPorts,
		"findings_count": scanRec.FindingsCount,
	})

	finalRun := toScanRun(scanRec)
	s.notifyScanComplete(ctx, finalRun, finalFindings)

	return map[string]any{
		"scan_run_id":      scanRec.ID,
		"profile_id":       profile.ID,
		"discovery_mode":   scanRec.DiscoveryMode,
		"hosts_total":      scanRec.HostsTotal,
		"hosts_checked":    scanRec.HostsChecked,
		"live_hosts":       scanRec.LiveHosts,
		"ports_checked":    scanRec.PortsChecked,
		"open_ports":       scanRec.OpenPorts,
		"findings_count":   scanRec.FindingsCount,
		"inbox_created":    reconcileSummary.InboxCreated,
		"inbox_updated":    reconcileSummary.InboxUpdated,
		"inbox_suppressed": reconcileSummary.InboxSuppressed,
	}, nil
}

func (s *Service) notifyScanComplete(ctx context.Context, run ScanRun, findings []ScanFinding) {
	s.hooksMu.RLock()
	hooks := make([]ScanCompleteHook, len(s.onScanComplete))
	copy(hooks, s.onScanComplete)
	s.hooksMu.RUnlock()
	for _, hook := range hooks {
		hook(ctx, run, findings)
	}
}

func (s *Service) createProfileSchedule(ctx context.Context, profileID, name, cronExpr string, enabled bool) (jobs.JobSchedule, error) {
	return s.runner.CreateSchedule(ctx, jobs.CreateScheduleInput{
		Name:      scheduleNameForProfile(name, profileID),
		JobType:   JobTypeNetworkScan,
		TargetKey: profileDedupeKey(profileID),
		CronExpr:  cronExpr,
		Payload:   profileSchedulePayload(profileID, name),
		Enabled:   &enabled,
	})
}

func scheduleNameForProfile(name, profileID string) string {
	shortID := profileID
	if len(shortID) > 8 {
		shortID = shortID[:8]
	}
	return fmt.Sprintf("Scan: %s (%s)", name, shortID)
}

func profileSchedulePayload(profileID, name string) map[string]any {
	return map[string]any{
		"profile_id":  profileID,
		"target_id":   profileID,
		"target_type": "scan_profile",
		"target_name": name,
	}
}

func profileDedupeKey(profileID string) string {
	return "scan_profile:" + profileID
}

func (s *Service) validateSubnets(ctx context.Context, rawIDs []string) ([]string, []ScanSubnetSummary, error) {
	seen := make(map[string]struct{}, len(rawIDs))
	ids := make([]string, 0, len(rawIDs))
	resolved := make([]ScanSubnetSummary, 0, len(rawIDs))

	for _, raw := range rawIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		if s.inv == nil {
			return nil, nil, fmt.Errorf("%w: inventory service is not configured to resolve subnet %q", ErrValidation, id)
		}
		subnet, err := s.inv.GetSubnet(ctx, id)
		if err != nil {
			if errors.Is(err, inventory.ErrNotFound) {
				return nil, nil, fmt.Errorf("%w: subnet %q does not exist", ErrValidation, id)
			}
			return nil, nil, err
		}
		ids = append(ids, subnet.ID)
		resolved = append(resolved, ScanSubnetSummary{
			ID:   subnet.ID,
			Name: subnet.Name,
			CIDR: subnet.CIDR,
		})
	}
	return ids, resolved, nil
}

func (s *Service) resolveProfileTargets(ctx context.Context, profile db.ScanProfileRecord) ([]string, []ScanTargetHost, error) {
	subnetIDs := decodeStringSlice(profile.SubnetIDsJSON)
	cidrs := decodeStringSlice(profile.CIDRsJSON)

	subnets := make([]ScanSubnetSummary, 0, len(subnetIDs))
	if s.inv != nil {
		for _, sid := range subnetIDs {
			sub, err := s.inv.GetSubnet(ctx, sid)
			if err != nil {
				if errors.Is(err, inventory.ErrNotFound) {
					continue
				}
				return nil, nil, err
			}
			subnets = append(subnets, ScanSubnetSummary{ID: sub.ID, Name: sub.Name, CIDR: sub.CIDR})
		}
	}

	hosts, err := expandTargetHosts(subnets, cidrs)
	if err != nil {
		return nil, nil, err
	}
	targetCIDRs := make([]string, 0, len(subnets)+len(cidrs))
	seen := make(map[string]struct{})
	for _, sub := range subnets {
		if _, ok := seen[sub.CIDR]; !ok {
			seen[sub.CIDR] = struct{}{}
			targetCIDRs = append(targetCIDRs, sub.CIDR)
		}
	}
	for _, c := range cidrs {
		if _, ok := seen[c]; !ok {
			seen[c] = struct{}{}
			targetCIDRs = append(targetCIDRs, c)
		}
	}
	return targetCIDRs, hosts, nil
}

func validateCIDRs(rawCIDRs []string) ([]string, error) {
	seen := make(map[string]struct{}, len(rawCIDRs))
	out := make([]string, 0, len(rawCIDRs))
	for _, raw := range rawCIDRs {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		var prefix netip.Prefix
		if strings.Contains(trimmed, "/") {
			parsed, err := netip.ParsePrefix(trimmed)
			if err != nil || !parsed.IsValid() || parsed.Addr().Zone() != "" || parsed.Addr().Is4In6() {
				return nil, fmt.Errorf("%w: invalid CIDR %q", ErrValidation, raw)
			}
			prefix = parsed.Masked()
		} else {
			addr, err := netip.ParseAddr(trimmed)
			if err != nil || !addr.IsValid() || addr.Zone() != "" || addr.Is4In6() {
				return nil, fmt.Errorf("%w: invalid CIDR or IP address %q", ErrValidation, raw)
			}
			bits := 128
			if addr.Is4() {
				bits = 32
			}
			prefix = netip.PrefixFrom(addr, bits)
		}

		canonical := prefix.String()
		if _, dup := seen[canonical]; dup {
			continue
		}
		seen[canonical] = struct{}{}
		out = append(out, canonical)
	}
	return out, nil
}

func validateDiscoveryMethods(icmpPing bool, ports []int) error {
	if !icmpPing && len(ports) == 0 {
		return fmt.Errorf("%w: at least one TCP port is required when ICMP Ping is disabled", ErrValidation)
	}
	return nil
}

func validatePorts(rawPorts []int) ([]int, error) {
	if len(rawPorts) == 0 {
		return []int{}, nil
	}
	seen := make(map[int]struct{}, len(rawPorts))
	out := make([]int, 0, len(rawPorts))
	for _, p := range rawPorts {
		if p < 1 || p > 65535 {
			return nil, fmt.Errorf("%w: port %d must be between 1 and 65535", ErrValidation, p)
		}
		if _, dup := seen[p]; dup {
			continue
		}
		seen[p] = struct{}{}
		out = append(out, p)
	}
	sort.Ints(out)
	return out, nil
}

func expandTargetHosts(subnets []ScanSubnetSummary, cidrs []string) ([]ScanTargetHost, error) {
	seen := make(map[netip.Addr]struct{})
	out := make([]ScanTargetHost, 0)

	appendPrefix := func(cidrStr string, subnetID *string, subnetName string) error {
		prefix, err := netip.ParsePrefix(cidrStr)
		if err != nil || !prefix.IsValid() {
			return fmt.Errorf("%w: invalid CIDR %q", ErrValidation, cidrStr)
		}
		prefix = prefix.Masked()
		hostBits := prefix.Addr().BitLen() - prefix.Bits()
		if hostBits > 16 {
			return fmt.Errorf("%w: CIDR %s is too large to scan (max %d hosts per scan profile)", ErrValidation, prefix.String(), MaxScanHosts)
		}

		first, last := scanBounds(prefix)
		for curr := first; curr.IsValid() && curr.Compare(last) <= 0; curr = curr.Next() {
			if _, dup := seen[curr]; !dup {
				if len(out)+1 > MaxScanHosts {
					return fmt.Errorf("%w: scan profile targets exceed maximum of %d hosts", ErrValidation, MaxScanHosts)
				}
				seen[curr] = struct{}{}
				out = append(out, ScanTargetHost{
					IP:         curr,
					SubnetID:   subnetID,
					SubnetName: subnetName,
					CIDR:       prefix.String(),
				})
			}
			if curr == last {
				break
			}
		}
		return nil
	}

	for _, sub := range subnets {
		sid := sub.ID
		if err := appendPrefix(sub.CIDR, &sid, sub.Name); err != nil {
			return nil, err
		}
	}
	for _, c := range cidrs {
		if err := appendPrefix(c, nil, ""); err != nil {
			return nil, err
		}
	}

	sort.Slice(out, func(i, j int) bool {
		return out[i].IP.Compare(out[j].IP) < 0
	})
	return out, nil
}

func scanBounds(prefix netip.Prefix) (netip.Addr, netip.Addr) {
	first := prefix.Addr()
	last := prefixLastAddr(prefix)
	if first.Is4() && prefix.Bits() <= 30 {
		return first.Next(), last.Prev()
	}
	if first.Is6() && prefix.Bits() <= 126 {
		return first.Next(), last
	}
	return first, last
}

func prefixLastAddr(prefix netip.Prefix) netip.Addr {
	masked := prefix.Masked()
	if masked.Addr().Is4() {
		raw := masked.Addr().As4()
		hostBits := uint(32 - masked.Bits())
		if hostBits == 32 {
			return netip.AddrFrom4([4]byte{0xff, 0xff, 0xff, 0xff})
		}
		v := uint32(raw[0])<<24 | uint32(raw[1])<<16 | uint32(raw[2])<<8 | uint32(raw[3])
		v |= (uint32(1) << hostBits) - 1
		return netip.AddrFrom4([4]byte{byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)})
	}
	raw := masked.Addr().As16()
	for i := masked.Bits(); i < 128; i++ {
		raw[i/8] |= 1 << uint(7-(i%8))
	}
	return netip.AddrFrom16(raw)
}

func (s *Service) loadSubnetMap(ctx context.Context) map[string]ScanSubnetSummary {
	out := make(map[string]ScanSubnetSummary)
	if s.inv == nil {
		return out
	}
	res, err := s.inv.ListSubnets(ctx, inventory.ListSubnetsInput{Page: 1, PageSize: 500})
	if err != nil {
		return out
	}
	for _, sub := range res.Items {
		out[sub.ID] = ScanSubnetSummary{
			ID:   sub.ID,
			Name: sub.Name,
			CIDR: sub.CIDR,
		}
	}
	return out
}

func (s *Service) loadScheduleMap(ctx context.Context) map[string]jobs.JobSchedule {
	out := make(map[string]jobs.JobSchedule)
	if s.runner == nil {
		return out
	}
	list, err := s.runner.ListSchedules(ctx)
	if err != nil {
		return out
	}
	for _, sc := range list {
		out[sc.ID] = sc
	}
	return out
}

func (s *Service) toScanProfile(rec db.ScanProfileRecord, subnets map[string]ScanSubnetSummary, schedules map[string]jobs.JobSchedule) ScanProfile {
	subnetIDs := decodeStringSlice(rec.SubnetIDsJSON)
	resolved := make([]ScanSubnetSummary, 0, len(subnetIDs))
	for _, sid := range subnetIDs {
		if sub, ok := subnets[sid]; ok {
			resolved = append(resolved, sub)
		}
	}
	var nextRunAt *time.Time
	if rec.ScheduleID != nil {
		if sc, ok := schedules[*rec.ScheduleID]; ok && sc.Enabled {
			nextRunAt = sc.NextRunAt
		}
	}
	return ScanProfile{
		ID:            rec.ID,
		Name:          rec.Name,
		Description:   rec.Description,
		ProviderType:  rec.ProviderType,
		SubnetIDs:     subnetIDs,
		Subnets:       resolved,
		CIDRs:         decodeStringSlice(rec.CIDRsJSON),
		Ports:         decodeIntSlice(rec.PortsJSON),
		ICMPPing:      rec.ICMPPing,
		Concurrency:   rec.Concurrency,
		TimeoutMs:     rec.TimeoutMs,
		CronExpr:      rec.CronExpr,
		Enabled:       rec.Enabled,
		ScheduleID:    rec.ScheduleID,
		NextRunAt:     nextRunAt,
		LastRunID:     rec.LastRunID,
		LastRunStatus: rec.LastRunStatus,
		LastRunAt:     rec.LastRunAt,
		CreatedAt:     rec.CreatedAt,
		UpdatedAt:     rec.UpdatedAt,
	}
}

func toScanRun(rec db.ScanRunRecord) ScanRun {
	return ScanRun{
		ID:                  rec.ID,
		ProfileID:           rec.ProfileID,
		ProfileName:         rec.ProfileName,
		ProviderType:        rec.ProviderType,
		JobRunID:            rec.JobRunID,
		Status:              rec.Status,
		TriggerSource:       rec.TriggerSource,
		TriggeredByName:     rec.TriggeredByName,
		DiscoveryMode:       rec.DiscoveryMode,
		DiscoveryModeReason: rec.DiscoveryModeReason,
		Targets:             decodeStringSlice(rec.TargetsJSON),
		Ports:               decodeIntSlice(rec.PortsJSON),
		HostsTotal:          rec.HostsTotal,
		HostsChecked:        rec.HostsChecked,
		LiveHosts:           rec.LiveHosts,
		PortsTotal:          rec.PortsTotal,
		PortsChecked:        rec.PortsChecked,
		OpenPorts:           rec.OpenPorts,
		FindingsCount:       rec.FindingsCount,
		ErrorMessage:        rec.ErrorMessage,
		StartedAt:           rec.StartedAt,
		FinishedAt:          rec.FinishedAt,
		CreatedAt:           rec.CreatedAt,
		UpdatedAt:           rec.UpdatedAt,
	}
}

func toScanFindingRecord(f ScanFinding, createdAt time.Time) db.ScanFindingRecord {
	if f.ID == "" {
		f.ID = uuid.NewString()
	}
	if f.Hostnames == nil {
		f.Hostnames = []string{}
	}
	if f.OpenPorts == nil {
		f.OpenPorts = []DiscoveredPort{}
	}
	if f.TLSSANs == nil {
		f.TLSSANs = []string{}
	}
	return db.ScanFindingRecord{
		ID:                 f.ID,
		ScanRunID:          f.ScanRunID,
		ProfileID:          f.ProfileID,
		ProviderType:       f.ProviderType,
		SubnetID:           f.SubnetID,
		IPAddress:          f.IPAddress,
		MACAddress:         f.MACAddress,
		HostnamesJSON:      mustMarshalJSON(f.Hostnames, "[]"),
		ReverseDNS:         f.ReverseDNS,
		MDNSHostname:       f.MDNSHostname,
		DiscoveryMethod:    f.DiscoveryMethod,
		RTTMs:              f.RTTMs,
		OpenPortsJSON:      mustMarshalJSON(f.OpenPorts, "[]"),
		TLSSANsJSON:        mustMarshalJSON(f.TLSSANs, "[]"),
		PrimaryApp:         f.PrimaryApp,
		FingerprintSummary: f.FingerprintSummary,
		DiscoveredAt:       f.DiscoveredAt,
		CreatedAt:          createdAt,
	}
}

func toScanFinding(rec db.ScanFindingRecord) ScanFinding {
	var openPorts []DiscoveredPort
	if err := json.Unmarshal([]byte(rec.OpenPortsJSON), &openPorts); err != nil || openPorts == nil {
		openPorts = []DiscoveredPort{}
	}
	return ScanFinding{
		ID:                 rec.ID,
		ScanRunID:          rec.ScanRunID,
		ProfileID:          rec.ProfileID,
		ProviderType:       rec.ProviderType,
		SubnetID:           rec.SubnetID,
		IPAddress:          rec.IPAddress,
		MACAddress:         rec.MACAddress,
		Hostnames:          decodeStringSlice(rec.HostnamesJSON),
		ReverseDNS:         rec.ReverseDNS,
		MDNSHostname:       rec.MDNSHostname,
		DiscoveryMethod:    rec.DiscoveryMethod,
		RTTMs:              rec.RTTMs,
		OpenPorts:          openPorts,
		TLSSANs:            decodeStringSlice(rec.TLSSANsJSON),
		PrimaryApp:         rec.PrimaryApp,
		FingerprintSummary: rec.FingerprintSummary,
		DiscoveredAt:       rec.DiscoveredAt,
	}
}

func mustMarshalJSON(v any, fallback string) string {
	b, err := json.Marshal(v)
	if err != nil {
		return fallback
	}
	return string(b)
}

func decodeStringSlice(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return []string{}
	}
	var out []string
	if err := json.Unmarshal([]byte(raw), &out); err != nil || out == nil {
		return []string{}
	}
	return out
}

func decodeIntSlice(raw string) []int {
	if strings.TrimSpace(raw) == "" {
		return []int{}
	}
	var out []int
	if err := json.Unmarshal([]byte(raw), &out); err != nil || out == nil {
		return []int{}
	}
	return out
}
