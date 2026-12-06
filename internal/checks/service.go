package checks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"homa/internal/db"
	"homa/internal/secrets"
	"homa/internal/webhooks"
)

const (
	defaultListPageSize        = 25
	maxListPageSize            = 100
	maxStartupJitter           = 15 * time.Second
	defaultMaintenanceInterval = 15 * time.Minute
)

// Options configures optional dependencies for the Check service and runner.
type Options struct {
	Clock               func() time.Time
	HTTPClient          *http.Client
	NetProber           NetProber
	Jitter              func(max time.Duration) time.Duration
	Vault               *secrets.Vault
	EventHook           func(webhooks.Event)
	Inventory           InventoryReader
	Automation          AutomationReader
	MaintenanceInterval time.Duration
}

// Service manages Check Entities, runs recurring probes, persists Check Results,
// and maintains each Check's derived Health state machine.
type Service struct {
	repo                db.CheckRepository
	results             db.CheckResultRepository
	vault               *secrets.Vault
	inv                 InventoryReader
	auto                AutomationReader
	clock               func() time.Time
	httpClient          *http.Client
	prober              NetProber
	jitter              func(max time.Duration) time.Duration
	eventHook           func(webhooks.Event)
	maintenanceInterval time.Duration

	mu         sync.Mutex
	running    bool
	baseCtx    context.Context
	cancel     context.CancelFunc
	loops      map[string]context.CancelFunc
	checkLocks map[string]*sync.Mutex
	healthSubs map[chan HealthChangeEvent]struct{}
	wg         sync.WaitGroup
}

// NewService constructs a Check Service + in-process runner.
func NewService(repo db.CheckRepository, results db.CheckResultRepository, opts Options) *Service {
	clock := opts.Clock
	if clock == nil {
		clock = func() time.Time { return time.Now().UTC() }
	}
	client := opts.HTTPClient
	if client == nil {
		client = &http.Client{}
	}
	prober := opts.NetProber
	if prober == nil {
		prober = NewRealNetProber()
	}
	jitter := opts.Jitter
	if jitter == nil {
		jitter = func(max time.Duration) time.Duration {
			if max <= 0 {
				return 0
			}
			return time.Duration(rand.Int64N(int64(max)))
		}
	}
	maintInterval := opts.MaintenanceInterval
	if maintInterval <= 0 {
		maintInterval = defaultMaintenanceInterval
	}
	return &Service{
		repo:                repo,
		results:             results,
		vault:               opts.Vault,
		inv:                 opts.Inventory,
		auto:                opts.Automation,
		clock:               clock,
		httpClient:          client,
		prober:              prober,
		jitter:              jitter,
		eventHook:           opts.EventHook,
		maintenanceInterval: maintInterval,
		loops:               make(map[string]context.CancelFunc),
		checkLocks:          make(map[string]*sync.Mutex),
		healthSubs:          make(map[chan HealthChangeEvent]struct{}),
	}
}

// SubscribeHealthChanges subscribes to live Check Health change events (e.g. for dashboard SSE).
// Callers must invoke the returned unsubscribe function when disconnecting.
func (s *Service) SubscribeHealthChanges() (<-chan HealthChangeEvent, func()) {
	ch := make(chan HealthChangeEvent, 64)
	s.mu.Lock()
	if s.healthSubs == nil {
		s.healthSubs = make(map[chan HealthChangeEvent]struct{})
	}
	s.healthSubs[ch] = struct{}{}
	s.mu.Unlock()

	var once sync.Once
	unsubscribe := func() {
		once.Do(func() {
			s.mu.Lock()
			delete(s.healthSubs, ch)
			s.mu.Unlock()
		})
	}
	return ch, unsubscribe
}

func (s *Service) publishHealthChange(ev HealthChangeEvent) {
	s.mu.Lock()
	subs := make([]chan HealthChangeEvent, 0, len(s.healthSubs))
	for ch := range s.healthSubs {
		subs = append(subs, ch)
	}
	s.mu.Unlock()

	for _, ch := range subs {
		select {
		case ch <- ev:
		default:
		}
	}
}

// SetEventHook attaches an outgoing webhook emitter invoked on Health transitions and reminders.
func (s *Service) SetEventHook(hook func(webhooks.Event)) {
	s.mu.Lock()
	s.eventHook = hook
	s.mu.Unlock()
}

func (s *Service) emitWebhookEvent(ev webhooks.Event) {
	s.mu.Lock()
	hook := s.eventHook
	s.mu.Unlock()
	if hook != nil {
		hook(ev)
	}
}

// Start restores persisted Checks, records any Homa downtime gaps since each Check's last run,
// and launches jittered per-Check interval loops without resetting Health state or counters.
func (s *Service) Start(ctx context.Context) error {
	if s.repo == nil {
		return nil
	}

	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return nil
	}
	runCtx, cancel := context.WithCancel(ctx)
	s.baseCtx = runCtx
	s.cancel = cancel
	s.running = true
	s.mu.Unlock()

	records, err := s.repo.ListAllChecks(runCtx)
	if err != nil {
		s.Stop()
		return fmt.Errorf("load checks on startup: %w", err)
	}

	now := s.clock().UTC()
	for _, rec := range records {
		rec, err = s.reconcileExpiredSnooze(runCtx, rec, now)
		if err != nil {
			slog.Warn("failed to reconcile expired snooze on startup", "check_id", rec.ID, "error", err)
		}
		chk, err := mapCheckRecordAt(rec, now)
		if err != nil {
			slog.Warn("skipping malformed check on startup", "check_id", rec.ID, "error", err)
			continue
		}
		if chk.Enabled {
			if !isPausedAt(rec.Enabled, rec.SnoozeUntil, now) {
				if err := s.recordDowntimeGapIfNeeded(runCtx, chk, now); err != nil {
					slog.Warn("failed to record downtime gap", "check_id", chk.ID, "error", err)
				}
			}
			s.startLoop(chk)
		}
	}

	s.startMaintenanceLoop(runCtx)
	return nil
}

func (s *Service) startMaintenanceLoop(ctx context.Context) {
	if s.results == nil || s.maintenanceInterval <= 0 {
		return
	}
	interval := s.maintenanceInterval
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if _, err := s.RunRetentionMaintenance(ctx); err != nil && !errors.Is(err, context.Canceled) {
					slog.Warn("check result retention maintenance failed", "error", err)
				}
			}
		}
	}()
}

// Stop halts all per-Check runner loops and waits for in-flight runs to finish.
func (s *Service) Stop() {
	s.mu.Lock()
	if !s.running {
		s.mu.Unlock()
		return
	}
	cancel := s.cancel
	s.running = false
	s.cancel = nil
	s.baseCtx = nil
	for id, stopFn := range s.loops {
		stopFn()
		delete(s.loops, id)
	}
	s.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	s.wg.Wait()
}

func (s *Service) recordDowntimeGapIfNeeded(ctx context.Context, chk Check, now time.Time) error {
	if chk.LastRunAt == nil {
		return nil
	}
	interval := time.Duration(chk.IntervalSeconds) * time.Second
	gapStart := chk.LastRunAt.UTC()

	// Avoid duplicating a gap if Homa restarted multiple times without a run in between.
	existingGaps, err := s.repo.ListCheckGaps(ctx, chk.ID, 1)
	if err == nil && len(existingGaps) > 0 {
		latestEnd := existingGaps[0].EndedAt.UTC()
		if latestEnd.After(gapStart) {
			gapStart = latestEnd
		}
	}

	if now.Sub(gapStart) <= 2*interval {
		return nil
	}

	return s.repo.InsertCheckGap(ctx, db.CheckGapRecord{
		ID:        uuid.NewString(),
		CheckID:   chk.ID,
		StartedAt: gapStart,
		EndedAt:   now,
		Reason:    GapReasonHomaDowntime,
	})
}

func (s *Service) startLoop(chk Check) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.running || s.baseCtx == nil {
		return
	}
	if prev, ok := s.loops[chk.ID]; ok {
		prev()
		delete(s.loops, chk.ID)
	}
	if !chk.Enabled {
		return
	}

	loopCtx, cancel := context.WithCancel(s.baseCtx)
	s.loops[chk.ID] = cancel

	interval := time.Duration(chk.IntervalSeconds) * time.Second
	maxJitter := interval
	if maxJitter > maxStartupJitter {
		maxJitter = maxStartupJitter
	}
	initialDelay := s.jitter(maxJitter)
	checkID := chk.ID

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.runLoop(loopCtx, checkID, interval, initialDelay)
	}()
}

func (s *Service) stopLoop(checkID string) {
	s.mu.Lock()
	if stopFn, ok := s.loops[checkID]; ok {
		stopFn()
		delete(s.loops, checkID)
	}
	s.mu.Unlock()
}

func (s *Service) runLoop(ctx context.Context, checkID string, interval, initialDelay time.Duration) {
	if initialDelay > 0 {
		timer := time.NewTimer(initialDelay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if _, err := s.executeCheck(ctx, checkID, true); err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, ErrNotFound) {
				slog.Warn("scheduled check run failed", "check_id", checkID, "error", err)
			}
		}
	}
}

func (s *Service) getCheckLock(checkID string) *sync.Mutex {
	s.mu.Lock()
	defer s.mu.Unlock()
	lock, ok := s.checkLocks[checkID]
	if !ok {
		lock = &sync.Mutex{}
		s.checkLocks[checkID] = lock
	}
	return lock
}

// CreateCheck validates and persists a new Check Entity and starts its runner loop if enabled.
func (s *Service) CreateCheck(ctx context.Context, input CreateCheckInput) (Check, error) {
	name, err := validateName(input.Name)
	if err != nil {
		return Check{}, err
	}
	checkType, err := validateCheckType(input.Type)
	if err != nil {
		return Check{}, err
	}
	target, err := validateTarget(checkType, input.Target)
	if err != nil {
		return Check{}, err
	}
	httpMethod, err := validateHTTPMethod(checkType, input.HTTPMethod)
	if err != nil {
		return Check{}, err
	}
	verifyTLS := true
	if checkType == CheckTypeHTTP && input.VerifyTLS != nil {
		verifyTLS = *input.VerifyTLS
	}
	dnsRecordType, dnsResolver, err := validateDNSFields(checkType, input.DNSRecordType, input.DNSResolver)
	if err != nil {
		return Check{}, err
	}

	interval := input.IntervalSeconds
	if interval == 0 {
		interval = DefaultIntervalSeconds
	}
	timeout := input.TimeoutSeconds
	if timeout == 0 {
		timeout = DefaultTimeoutSeconds
		if timeout > interval {
			timeout = interval
		}
	}
	interval, timeout, err = validateIntervalAndTimeout(interval, timeout)
	if err != nil {
		return Check{}, err
	}

	failureThreshold := input.FailureThreshold
	if failureThreshold == 0 {
		failureThreshold = DefaultFailureThreshold
	}
	successThreshold := input.SuccessThreshold
	if successThreshold == 0 {
		successThreshold = DefaultSuccessThreshold
	}
	failureThreshold, successThreshold, err = validateThresholds(failureThreshold, successThreshold)
	if err != nil {
		return Check{}, err
	}

	reminderInterval, err := validateReminderInterval(input.ReminderIntervalSeconds)
	if err != nil {
		return Check{}, err
	}

	conds := input.Conditions
	if len(conds) == 0 {
		conds = DefaultConditions(checkType)
	}
	conds, err = validateConditions(checkType, conds)
	if err != nil {
		return Check{}, err
	}

	enabled := true
	if input.Enabled != nil {
		enabled = *input.Enabled
	}

	entityType, entityID, err := validateEntityLink(input.EntityType, input.EntityID)
	if err != nil {
		return Check{}, err
	}

	condsJSON, err := json.Marshal(conds)
	if err != nil {
		return Check{}, fmt.Errorf("encode conditions: %w", err)
	}

	now := s.clock().UTC()
	snoozeUntil, err := validateSnoozeUntil(input.SnoozeUntil, now)
	if err != nil {
		return Check{}, err
	}
	var pausedSince *time.Time
	if isPausedAt(enabled, snoozeUntil, now) {
		t := now
		pausedSince = &t
	}

	checkID := uuid.NewString()
	secretRecords, secretsChanged, err := prepareCheckSecrets(s.vault, checkID, checkType, input.HTTPAuth, nil, now)
	if err != nil {
		return Check{}, err
	}

	rec, err := s.repo.CreateCheck(ctx, db.CheckRecord{
		ID:                      checkID,
		Name:                    name,
		Type:                    string(checkType),
		Target:                  target,
		HTTPMethod:              httpMethod,
		VerifyTLS:               verifyTLS,
		DNSRecordType:           dnsRecordType,
		DNSResolver:             dnsResolver,
		IntervalSeconds:         interval,
		TimeoutSeconds:          timeout,
		ConditionsJSON:          string(condsJSON),
		FailureThreshold:        failureThreshold,
		SuccessThreshold:        successThreshold,
		ReminderIntervalSeconds: reminderInterval,
		Enabled:                 enabled,
		SnoozeUntil:             snoozeUntil,
		PausedSince:             pausedSince,
		EntityType:              entityType,
		EntityID:                entityID,
		Notes:                   strings.TrimSpace(input.Notes),
		Health:                  string(HealthUnknown),
		CreatedAt:               now,
		UpdatedAt:               now,
	})
	if err != nil {
		return Check{}, err
	}
	if secretsChanged && len(secretRecords) > 0 {
		if err := s.repo.ReplaceCheckSecrets(ctx, rec.ID, secretRecords); err != nil {
			_, _ = s.repo.DeleteCheck(ctx, rec.ID)
			return Check{}, err
		}
	}

	chk, err := mapCheckRecordAt(rec, now)
	if err != nil {
		return Check{}, err
	}
	chk.HTTPAuth = buildHTTPAuthStatus(chk.Type, secretRecords)
	if snap, snapErr := s.loadInventorySnapshot(ctx); snapErr == nil {
		enrichCheck(&chk, snap)
	}
	if chk.Enabled {
		s.startLoop(chk)
	}
	s.publishHealthChange(HealthChangeEvent{
		CheckID:    chk.ID,
		Health:     chk.Health,
		EntityType: chk.EntityType,
		EntityID:   chk.EntityID,
		ChangedAt:  now,
	})
	return chk, nil
}

// GetCheck returns a single Check Entity by ID.
func (s *Service) GetCheck(ctx context.Context, id string) (Check, error) {
	rec, err := s.repo.GetCheckByID(ctx, strings.TrimSpace(id))
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return Check{}, ErrNotFound
		}
		return Check{}, err
	}
	now := s.clock().UTC()
	rec, err = s.reconcileExpiredSnooze(ctx, rec, now)
	if err != nil {
		return Check{}, err
	}
	chk, err := mapCheckRecordAt(rec, now)
	if err != nil {
		return Check{}, err
	}
	if chk.Type == CheckTypeHTTP {
		secRecs, err := s.repo.ListCheckSecrets(ctx, chk.ID)
		if err != nil {
			return Check{}, err
		}
		chk.HTTPAuth = buildHTTPAuthStatus(chk.Type, secRecs)
	}
	if snap, snapErr := s.loadInventorySnapshot(ctx); snapErr == nil {
		enrichCheck(&chk, snap)
	}
	s.attachCheckMetricsSummary(ctx, &chk, rec, now)
	return chk, nil
}

// ListChecks returns a filtered, sorted, paginated list of Checks.
func (s *Service) ListChecks(ctx context.Context, input ListChecksInput) (CheckListResult, error) {
	vaultConfigured, vaultErr := vaultStatus(s.vault)

	records, err := s.repo.ListAllChecks(ctx)
	if err != nil {
		return CheckListResult{}, err
	}
	allSecrets, err := s.repo.ListAllCheckSecrets(ctx)
	if err != nil {
		return CheckListResult{}, err
	}
	secretsByCheckID := make(map[string][]db.CheckSecretRecord)
	for _, sec := range allSecrets {
		secretsByCheckID[sec.CheckID] = append(secretsByCheckID[sec.CheckID], sec)
	}

	now := s.clock().UTC()
	snap, err := s.loadInventorySnapshot(ctx)
	if err != nil {
		return CheckListResult{}, err
	}
	search := strings.ToLower(strings.TrimSpace(input.Search))
	filterType := strings.ToLower(strings.TrimSpace(input.Type))
	filterHealth := strings.ToLower(strings.TrimSpace(input.Health))
	filterEntityType := strings.ToLower(strings.TrimSpace(input.EntityType))
	filterEntityID := strings.TrimSpace(input.EntityID)

	filtered := make([]Check, 0, len(records))
	recByID := make(map[string]db.CheckRecord, len(records))
	for _, rec := range records {
		rec, err = s.reconcileExpiredSnooze(ctx, rec, now)
		if err != nil {
			return CheckListResult{}, err
		}
		recByID[rec.ID] = rec
		chk, err := mapCheckRecordAt(rec, now)
		if err != nil {
			return CheckListResult{}, err
		}
		chk.HTTPAuth = buildHTTPAuthStatus(chk.Type, secretsByCheckID[chk.ID])
		enrichCheck(&chk, snap)
		if filterType != "" && string(chk.Type) != filterType {
			continue
		}
		if filterHealth != "" && string(chk.Health) != filterHealth {
			continue
		}
		if filterEntityType != "" && chk.EntityType != filterEntityType {
			continue
		}
		if filterEntityID != "" && chk.EntityID != filterEntityID {
			continue
		}
		if search != "" {
			if !strings.Contains(strings.ToLower(chk.Name), search) &&
				!strings.Contains(strings.ToLower(chk.Target), search) &&
				!strings.Contains(strings.ToLower(chk.Notes), search) {
				continue
			}
		}
		filtered = append(filtered, chk)
	}

	sortChecks(filtered, input.SortBy, input.SortDir)

	page := input.Page
	if page < 1 {
		page = 1
	}
	pageSize := input.PageSize
	if pageSize < 1 {
		pageSize = defaultListPageSize
	}
	if pageSize > maxListPageSize {
		pageSize = maxListPageSize
	}

	total := len(filtered)
	start := (page - 1) * pageSize
	if start >= total {
		return CheckListResult{
			Items:           []Check{},
			Total:           total,
			Page:            page,
			PageSize:        pageSize,
			VaultConfigured: vaultConfigured,
			VaultError:      vaultErr,
		}, nil
	}
	end := start + pageSize
	if end > total {
		end = total
	}
	pageItems := filtered[start:end]
	for i := range pageItems {
		if rec, ok := recByID[pageItems[i].ID]; ok {
			s.attachCheckMetricsSummary(ctx, &pageItems[i], rec, now)
		}
	}
	return CheckListResult{
		Items:           pageItems,
		Total:           total,
		Page:            page,
		PageSize:        pageSize,
		VaultConfigured: vaultConfigured,
		VaultError:      vaultErr,
	}, nil
}

// UpdateCheck validates and persists partial updates to a Check and reconciles its runner loop.
func (s *Service) UpdateCheck(ctx context.Context, id string, input UpdateCheckInput) (Check, error) {
	trimmedID := strings.TrimSpace(id)
	lock := s.getCheckLock(trimmedID)
	lock.Lock()
	defer lock.Unlock()

	existingRec, err := s.repo.GetCheckByID(ctx, trimmedID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return Check{}, ErrNotFound
		}
		return Check{}, err
	}
	now := s.clock().UTC()
	existingRec, err = s.reconcileExpiredSnoozeLocked(ctx, existingRec, now)
	if err != nil {
		return Check{}, err
	}
	existing, err := mapCheckRecordAt(existingRec, now)
	if err != nil {
		return Check{}, err
	}

	name := existing.Name
	if input.Name != nil {
		name, err = validateName(*input.Name)
		if err != nil {
			return Check{}, err
		}
	}

	checkType := existing.Type
	typeChanged := false
	if input.Type != nil {
		checkType, err = validateCheckType(*input.Type)
		if err != nil {
			return Check{}, err
		}
		typeChanged = checkType != existing.Type
	}

	target := existing.Target
	if input.Target != nil {
		target = *input.Target
	}
	target, err = validateTarget(checkType, target)
	if err != nil {
		return Check{}, err
	}

	httpMethod := existing.HTTPMethod
	if typeChanged && checkType != CheckTypeHTTP && input.HTTPMethod == nil {
		httpMethod = ""
	}
	if input.HTTPMethod != nil {
		httpMethod = *input.HTTPMethod
	}
	httpMethod, err = validateHTTPMethod(checkType, httpMethod)
	if err != nil {
		return Check{}, err
	}
	verifyTLS := existing.VerifyTLS
	if checkType != CheckTypeHTTP {
		verifyTLS = true
	} else if input.VerifyTLS != nil {
		verifyTLS = *input.VerifyTLS
	}

	dnsRecordType := existing.DNSRecordType
	dnsResolver := existing.DNSResolver
	if typeChanged && checkType != CheckTypeDNS {
		if input.DNSRecordType == nil {
			dnsRecordType = ""
		}
		if input.DNSResolver == nil {
			dnsResolver = ""
		}
	}
	if input.DNSRecordType != nil {
		dnsRecordType = *input.DNSRecordType
	}
	if input.DNSResolver != nil {
		dnsResolver = *input.DNSResolver
	}
	dnsRecordType, dnsResolver, err = validateDNSFields(checkType, dnsRecordType, dnsResolver)
	if err != nil {
		return Check{}, err
	}

	interval := existing.IntervalSeconds
	if input.IntervalSeconds != nil {
		interval = *input.IntervalSeconds
	}
	timeout := existing.TimeoutSeconds
	if input.TimeoutSeconds != nil {
		timeout = *input.TimeoutSeconds
	}
	interval, timeout, err = validateIntervalAndTimeout(interval, timeout)
	if err != nil {
		return Check{}, err
	}

	failureThreshold := existing.FailureThreshold
	if input.FailureThreshold != nil {
		failureThreshold = *input.FailureThreshold
	}
	successThreshold := existing.SuccessThreshold
	if input.SuccessThreshold != nil {
		successThreshold = *input.SuccessThreshold
	}
	failureThreshold, successThreshold, err = validateThresholds(failureThreshold, successThreshold)
	if err != nil {
		return Check{}, err
	}

	reminderInterval := existing.ReminderIntervalSeconds
	if input.ReminderIntervalSeconds != nil {
		reminderInterval, err = validateReminderInterval(*input.ReminderIntervalSeconds)
		if err != nil {
			return Check{}, err
		}
	}

	conds := existing.Conditions
	if input.Conditions != nil {
		conds = *input.Conditions
	}
	conds, err = validateConditions(checkType, conds)
	if err != nil {
		return Check{}, err
	}

	enabled := existingRec.Enabled
	if input.Enabled != nil {
		enabled = *input.Enabled
	}

	snoozeUntil := existingRec.SnoozeUntil
	if input.ClearSnooze {
		snoozeUntil = nil
	} else if input.SnoozeUntil != nil {
		snoozeUntil, err = validateSnoozeUntil(input.SnoozeUntil, now)
		if err != nil {
			return Check{}, err
		}
	}

	entityType := existingRec.EntityType
	entityID := existingRec.EntityID
	if input.EntityType != nil {
		entityType = *input.EntityType
	}
	if input.EntityID != nil {
		entityID = *input.EntityID
	}
	entityType, entityID, err = validateEntityLink(entityType, entityID)
	if err != nil {
		return Check{}, err
	}

	orphaned := existingRec.Orphaned
	if (entityType != "" && entityID != "") || input.ClearOrphaned {
		orphaned = false
	}

	notes := existing.Notes
	if input.Notes != nil {
		notes = strings.TrimSpace(*input.Notes)
	}

	condsJSON, err := json.Marshal(conds)
	if err != nil {
		return Check{}, fmt.Errorf("encode conditions: %w", err)
	}

	existingSecrets, err := s.repo.ListCheckSecrets(ctx, existing.ID)
	if err != nil {
		return Check{}, err
	}
	nextSecrets, secretsChanged, err := prepareCheckSecrets(s.vault, existing.ID, checkType, input.HTTPAuth, existingSecrets, now)
	if err != nil {
		return Check{}, err
	}

	wasPaused := isPausedAt(existingRec.Enabled, existingRec.SnoozeUntil, now)
	nextPausedSince, err := s.applyPauseTransition(ctx, existing.ID, wasPaused, existingRec.PausedSince, enabled, snoozeUntil, now)
	if err != nil {
		return Check{}, err
	}

	updatedRec, err := s.repo.UpdateCheck(ctx, db.CheckRecord{
		ID:                      existing.ID,
		Name:                    name,
		Type:                    string(checkType),
		Target:                  target,
		HTTPMethod:              httpMethod,
		VerifyTLS:               verifyTLS,
		DNSRecordType:           dnsRecordType,
		DNSResolver:             dnsResolver,
		IntervalSeconds:         interval,
		TimeoutSeconds:          timeout,
		ConditionsJSON:          string(condsJSON),
		FailureThreshold:        failureThreshold,
		SuccessThreshold:        successThreshold,
		ReminderIntervalSeconds: reminderInterval,
		Enabled:                 enabled,
		SnoozeUntil:             snoozeUntil,
		PausedSince:             nextPausedSince,
		EntityType:              entityType,
		EntityID:                entityID,
		Orphaned:                orphaned,
		Notes:                   notes,
		UpdatedAt:               now,
	})
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return Check{}, ErrNotFound
		}
		return Check{}, err
	}
	if secretsChanged {
		if err := s.repo.ReplaceCheckSecrets(ctx, existing.ID, nextSecrets); err != nil {
			return Check{}, err
		}
	}

	chk, err := mapCheckRecordAt(updatedRec, now)
	if err != nil {
		return Check{}, err
	}
	chk.HTTPAuth = buildHTTPAuthStatus(chk.Type, nextSecrets)
	if snap, snapErr := s.loadInventorySnapshot(ctx); snapErr == nil {
		enrichCheck(&chk, snap)
	}
	if chk.Enabled {
		s.startLoop(chk)
	} else {
		s.stopLoop(chk.ID)
	}
	if chk.Health != existing.Health || chk.EntityType != existing.EntityType || chk.EntityID != existing.EntityID {
		s.publishHealthChange(HealthChangeEvent{
			CheckID:    chk.ID,
			Health:     chk.Health,
			EntityType: chk.EntityType,
			EntityID:   chk.EntityID,
			ChangedAt:  now,
		})
	}
	return chk, nil
}

// BulkEntityChecksPause pauses, snoozes, or resumes all Checks linked to an Entity in a single action.
func (s *Service) BulkEntityChecksPause(ctx context.Context, input BulkEntityChecksPauseInput) (BulkEntityChecksPauseResult, error) {
	entityType, entityID, err := validateEntityLink(input.EntityType, input.EntityID)
	if err != nil {
		return BulkEntityChecksPauseResult{}, err
	}
	if entityType == "" || entityID == "" {
		return BulkEntityChecksPauseResult{}, fmt.Errorf("%w: entity_type and entity_id are required", ErrInvalidInput)
	}

	action := BulkPauseAction(strings.ToLower(strings.TrimSpace(string(input.Action))))
	switch action {
	case BulkActionPause, BulkActionSnooze, BulkActionResume:
	default:
		return BulkEntityChecksPauseResult{}, fmt.Errorf("%w: action must be pause, snooze, or resume", ErrInvalidInput)
	}

	now := s.clock().UTC()
	var validatedSnooze *time.Time
	if action == BulkActionSnooze {
		if input.SnoozeUntil == nil {
			return BulkEntityChecksPauseResult{}, fmt.Errorf("%w: snooze_until is required when action is snooze", ErrInvalidInput)
		}
		validatedSnooze, err = validateSnoozeUntil(input.SnoozeUntil, now)
		if err != nil {
			return BulkEntityChecksPauseResult{}, err
		}
	}

	records, err := s.repo.ListChecksByEntity(ctx, entityType, entityID)
	if err != nil {
		return BulkEntityChecksPauseResult{}, err
	}

	updated := make([]Check, 0, len(records))
	for _, rec := range records {
		lock := s.getCheckLock(rec.ID)
		lock.Lock()
		freshRec, getErr := s.repo.GetCheckByID(ctx, rec.ID)
		if getErr != nil {
			lock.Unlock()
			if errors.Is(getErr, db.ErrNotFound) {
				continue
			}
			return BulkEntityChecksPauseResult{}, getErr
		}
		freshRec, recErr := s.reconcileExpiredSnoozeLocked(ctx, freshRec, now)
		if recErr != nil {
			lock.Unlock()
			return BulkEntityChecksPauseResult{}, recErr
		}

		wasPaused := isPausedAt(freshRec.Enabled, freshRec.SnoozeUntil, now)
		nextEnabled := freshRec.Enabled
		var nextSnooze *time.Time
		switch action {
		case BulkActionPause:
			nextEnabled = false
			nextSnooze = nil
		case BulkActionSnooze:
			nextEnabled = true
			nextSnooze = validatedSnooze
		case BulkActionResume:
			nextEnabled = true
			nextSnooze = nil
		}

		nextPausedSince, gapErr := s.applyPauseTransition(ctx, freshRec.ID, wasPaused, freshRec.PausedSince, nextEnabled, nextSnooze, now)
		if gapErr != nil {
			lock.Unlock()
			return BulkEntityChecksPauseResult{}, gapErr
		}

		savedRec, saveErr := s.repo.UpdateCheckPauseState(ctx, freshRec.ID, nextEnabled, nextSnooze, nextPausedSince, now)
		lock.Unlock()
		if saveErr != nil {
			if errors.Is(saveErr, db.ErrNotFound) {
				continue
			}
			return BulkEntityChecksPauseResult{}, saveErr
		}

		chk, mapErr := mapCheckRecordAt(savedRec, now)
		if mapErr != nil {
			return BulkEntityChecksPauseResult{}, mapErr
		}
		if chk.Enabled {
			s.startLoop(chk)
		} else {
			s.stopLoop(chk.ID)
		}
		updated = append(updated, chk)
	}

	for _, chk := range updated {
		s.publishHealthChange(HealthChangeEvent{
			CheckID:    chk.ID,
			Health:     chk.Health,
			EntityType: entityType,
			EntityID:   entityID,
			ChangedAt:  now,
		})
	}

	return BulkEntityChecksPauseResult{
		EntityType: entityType,
		EntityID:   entityID,
		Action:     action,
		Affected:   len(updated),
		Items:      updated,
	}, nil
}

// DeleteCheck stops the Check's runner loop and removes the Check Entity from persistence.
func (s *Service) DeleteCheck(ctx context.Context, id string) error {
	trimmed := strings.TrimSpace(id)
	s.stopLoop(trimmed)
	deleted, err := s.repo.DeleteCheck(ctx, trimmed)
	if err != nil {
		return err
	}
	if !deleted {
		return ErrNotFound
	}
	s.mu.Lock()
	delete(s.checkLocks, trimmed)
	s.mu.Unlock()
	s.publishHealthChange(HealthChangeEvent{
		CheckID:   trimmed,
		Health:    HealthUnknown,
		ChangedAt: s.clock().UTC(),
	})
	return nil
}

// RunNow triggers an immediate execution of a Check, records its Check Result, and updates Health.
func (s *Service) RunNow(ctx context.Context, id string) (RunCheckOutput, error) {
	return s.executeCheck(ctx, strings.TrimSpace(id), false)
}

func (s *Service) executeCheck(ctx context.Context, id string, skipIfInFlight bool) (RunCheckOutput, error) {
	lock := s.getCheckLock(id)
	if skipIfInFlight {
		if !lock.TryLock() {
			return RunCheckOutput{}, nil
		}
	} else {
		lock.Lock()
	}
	defer lock.Unlock()

	rec, err := s.repo.GetCheckByID(ctx, id)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return RunCheckOutput{}, ErrNotFound
		}
		return RunCheckOutput{}, err
	}
	now := s.clock().UTC()
	rec, err = s.reconcileExpiredSnoozeLocked(ctx, rec, now)
	if err != nil {
		return RunCheckOutput{}, err
	}
	if isPausedAt(rec.Enabled, rec.SnoozeUntil, now) {
		if skipIfInFlight {
			return RunCheckOutput{}, nil
		}
		return RunCheckOutput{}, ErrCheckPaused
	}
	chk, err := mapCheckRecordAt(rec, now)
	if err != nil {
		return RunCheckOutput{}, err
	}

	var (
		secretRecords []db.CheckSecretRecord
		creds         resolvedHTTPCredentials
		outcome       probeOutcome
	)
	if chk.Type == CheckTypeHTTP {
		secretRecords, err = s.repo.ListCheckSecrets(ctx, chk.ID)
		if err != nil {
			return RunCheckOutput{}, err
		}
		creds, err = decryptCheckSecrets(s.vault, chk.ID, secretRecords)
		if err != nil {
			outcome = probeOutcome{
				ErrorMessage: fmt.Sprintf("load HTTP credentials: %v", err),
			}
		}
	}

	if outcome.ErrorMessage == "" {
		probeCtx, cancel := context.WithTimeout(ctx, time.Duration(chk.TimeoutSeconds)*time.Second)
		defer cancel()
		outcome = executeProbe(probeCtx, s.httpClient, s.prober, s.clock().UTC(), chk, creds)
	}
	passed, condResults := evaluateConditions(chk.Type, chk.Conditions, outcome)
	checkedAt := s.clock().UTC()

	condResultsJSON, err := json.Marshal(condResults)
	if err != nil {
		return RunCheckOutput{}, fmt.Errorf("encode condition results: %w", err)
	}

	resultRec := db.CheckResultRecord{
		ID:                   uuid.NewString(),
		CheckID:              chk.ID,
		CheckedAt:            checkedAt,
		Passed:               passed,
		ResponseTimeMS:       outcome.ResponseTimeMS,
		StatusCode:           outcome.StatusCode,
		ErrorMessage:         outcome.ErrorMessage,
		ConditionResultsJSON: string(condResultsJSON),
	}
	if err := s.results.InsertCheckResult(ctx, resultRec); err != nil {
		return RunCheckOutput{}, err
	}

	nextHealth, nextFailures, nextSuccesses, transition := evaluateHealthTransition(chk, passed, checkedAt)
	prevLastStateChangeAt := chk.LastStateChangeAt
	lastStateChangeAt := chk.LastStateChangeAt
	if transition != nil {
		ts := transition.OccurredAt
		lastStateChangeAt = &ts
	}

	lastAlertedAt := chk.LastAlertedAt
	var (
		emitUnhealthy bool
		isReminder    bool
		emitRecovered bool
		reminderDown  time.Duration
	)
	if chk.Enabled {
		if transition != nil {
			switch {
			case HealthState(transition.ToHealth) == HealthUnhealthy:
				emitUnhealthy = true
				ts := checkedAt
				lastAlertedAt = &ts
			case HealthState(transition.FromHealth) == HealthUnhealthy && HealthState(transition.ToHealth) == HealthHealthy:
				emitRecovered = true
				lastAlertedAt = nil
			}
		} else if !passed && nextHealth == HealthUnhealthy && chk.ReminderIntervalSeconds > 0 {
			baseline := chk.LastAlertedAt
			if baseline == nil {
				baseline = chk.LastStateChangeAt
			}
			if baseline != nil && checkedAt.Sub(baseline.UTC()) >= time.Duration(chk.ReminderIntervalSeconds)*time.Second {
				emitUnhealthy = true
				isReminder = true
				if chk.LastStateChangeAt != nil && checkedAt.After(chk.LastStateChangeAt.UTC()) {
					reminderDown = checkedAt.Sub(chk.LastStateChangeAt.UTC()).Truncate(time.Second)
				}
				ts := checkedAt
				lastAlertedAt = &ts
			}
		}
	}

	stateUpdate := db.CheckStateUpdate{
		CheckID:              chk.ID,
		Health:               string(nextHealth),
		ConsecutiveFailures:  nextFailures,
		ConsecutiveSuccesses: nextSuccesses,
		LastRunAt:            checkedAt,
		LastStateChangeAt:    lastStateChangeAt,
		LastAlertedAt:        lastAlertedAt,
		LastResponseTimeMS:   outcome.ResponseTimeMS,
		LastPassed:           passed,
		LastError:            outcome.ErrorMessage,
	}
	if err := s.repo.RecordCheckState(ctx, stateUpdate, transition); err != nil {
		return RunCheckOutput{}, err
	}

	updatedRec, err := s.repo.GetCheckByID(ctx, chk.ID)
	if err != nil {
		return RunCheckOutput{}, err
	}
	updatedCheck, err := mapCheckRecordAt(updatedRec, checkedAt)
	if err != nil {
		return RunCheckOutput{}, err
	}
	updatedCheck.HTTPAuth = buildHTTPAuthStatus(updatedCheck.Type, secretRecords)

	result := CheckResult{
		ID:               resultRec.ID,
		CheckID:          resultRec.CheckID,
		CheckedAt:        resultRec.CheckedAt,
		Passed:           resultRec.Passed,
		ResponseTimeMS:   resultRec.ResponseTimeMS,
		StatusCode:       resultRec.StatusCode,
		ErrorMessage:     resultRec.ErrorMessage,
		ConditionResults: condResults,
	}

	if transition != nil {
		s.publishHealthChange(HealthChangeEvent{
			CheckID:    updatedCheck.ID,
			Health:     updatedCheck.Health,
			EntityType: updatedCheck.EntityType,
			EntityID:   updatedCheck.EntityID,
			ChangedAt:  checkedAt,
		})
	}

	if emitUnhealthy {
		s.emitWebhookEvent(buildUnhealthyWebhookEvent(updatedCheck, result, isReminder, reminderDown, checkedAt))
	} else if emitRecovered {
		s.emitWebhookEvent(buildRecoveredWebhookEvent(updatedCheck, result, prevLastStateChangeAt, checkedAt))
	}

	return RunCheckOutput{
		Check:  updatedCheck,
		Result: result,
	}, nil
}

func evaluateHealthTransition(chk Check, passed bool, now time.Time) (HealthState, int, int, *db.CheckStateTransitionRecord) {
	current := chk.Health
	if current == "" {
		current = HealthUnknown
	}
	failures := chk.ConsecutiveFailures
	successes := chk.ConsecutiveSuccesses

	if passed {
		failures = 0
		successes++
		if current == HealthUnknown {
			return HealthHealthy, failures, successes, &db.CheckStateTransitionRecord{
				ID:         uuid.NewString(),
				CheckID:    chk.ID,
				FromHealth: string(HealthUnknown),
				ToHealth:   string(HealthHealthy),
				OccurredAt: now,
				Reason:     "First passing check result",
			}
		}
		if current == HealthUnhealthy && successes >= chk.SuccessThreshold {
			return HealthHealthy, failures, successes, &db.CheckStateTransitionRecord{
				ID:         uuid.NewString(),
				CheckID:    chk.ID,
				FromHealth: string(HealthUnhealthy),
				ToHealth:   string(HealthHealthy),
				OccurredAt: now,
				Reason:     fmt.Sprintf("Passed %d consecutive runs", successes),
			}
		}
		return current, failures, successes, nil
	}

	successes = 0
	failures++
	if (current == HealthHealthy || current == HealthUnknown) && failures >= chk.FailureThreshold {
		return HealthUnhealthy, failures, successes, &db.CheckStateTransitionRecord{
			ID:         uuid.NewString(),
			CheckID:    chk.ID,
			FromHealth: string(current),
			ToHealth:   string(HealthUnhealthy),
			OccurredAt: now,
			Reason:     fmt.Sprintf("Failed %d consecutive runs", failures),
		}
	}
	return current, failures, successes, nil
}

// ListResults returns recent Check Results for a Check, newest first.
func (s *Service) ListResults(ctx context.Context, checkID string, limit, offset int) (CheckResultListResult, error) {
	trimmed := strings.TrimSpace(checkID)
	if _, err := s.repo.GetCheckByID(ctx, trimmed); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return CheckResultListResult{}, ErrNotFound
		}
		return CheckResultListResult{}, err
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	if offset < 0 {
		offset = 0
	}

	records, total, err := s.results.ListCheckResults(ctx, trimmed, limit, offset)
	if err != nil {
		return CheckResultListResult{}, err
	}
	items := make([]CheckResult, 0, len(records))
	for _, rec := range records {
		var condResults []ConditionResult
		if rec.ConditionResultsJSON != "" {
			if err := json.Unmarshal([]byte(rec.ConditionResultsJSON), &condResults); err != nil {
				return CheckResultListResult{}, fmt.Errorf("decode condition results: %w", err)
			}
		}
		if condResults == nil {
			condResults = []ConditionResult{}
		}
		items = append(items, CheckResult{
			ID:               rec.ID,
			CheckID:          rec.CheckID,
			CheckedAt:        rec.CheckedAt,
			Passed:           rec.Passed,
			ResponseTimeMS:   rec.ResponseTimeMS,
			StatusCode:       rec.StatusCode,
			ErrorMessage:     rec.ErrorMessage,
			ConditionResults: condResults,
		})
	}
	return CheckResultListResult{
		Items:  items,
		Total:  total,
		Limit:  limit,
		Offset: offset,
	}, nil
}

// GetHistory returns persisted Health state transitions and no-data gaps for a Check.
func (s *Service) GetHistory(ctx context.Context, checkID string, limit int) (CheckHistoryResult, error) {
	trimmed := strings.TrimSpace(checkID)
	rec, err := s.repo.GetCheckByID(ctx, trimmed)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return CheckHistoryResult{}, ErrNotFound
		}
		return CheckHistoryResult{}, err
	}
	if _, err := s.reconcileExpiredSnooze(ctx, rec, s.clock().UTC()); err != nil {
		return CheckHistoryResult{}, err
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}

	transRecs, err := s.repo.ListCheckStateTransitions(ctx, trimmed, limit)
	if err != nil {
		return CheckHistoryResult{}, err
	}
	transitions := make([]CheckStateTransition, 0, len(transRecs))
	for _, r := range transRecs {
		transitions = append(transitions, CheckStateTransition{
			ID:         r.ID,
			CheckID:    r.CheckID,
			FromHealth: HealthState(r.FromHealth),
			ToHealth:   HealthState(r.ToHealth),
			OccurredAt: r.OccurredAt,
			Reason:     r.Reason,
		})
	}

	gapRecs, err := s.repo.ListCheckGaps(ctx, trimmed, limit)
	if err != nil {
		return CheckHistoryResult{}, err
	}
	gaps := make([]CheckGap, 0, len(gapRecs))
	for _, g := range gapRecs {
		gaps = append(gaps, CheckGap{
			ID:        g.ID,
			CheckID:   g.CheckID,
			StartedAt: g.StartedAt,
			EndedAt:   g.EndedAt,
			Reason:    g.Reason,
		})
	}

	return CheckHistoryResult{
		Transitions: transitions,
		Gaps:        gaps,
	}, nil
}

// SearchChecks returns matching Checks for global cross-entity search.
func (s *Service) SearchChecks(ctx context.Context, query string, limit int) ([]SearchCheckHit, error) {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return []SearchCheckHit{}, nil
	}
	if limit <= 0 {
		limit = 5
	}
	records, err := s.repo.ListAllChecks(ctx)
	if err != nil {
		return nil, err
	}
	now := s.clock().UTC()
	hits := make([]SearchCheckHit, 0, limit)
	for _, rec := range records {
		if !strings.Contains(strings.ToLower(rec.Name), q) &&
			!strings.Contains(strings.ToLower(rec.Target), q) &&
			!strings.Contains(strings.ToLower(rec.Type), q) &&
			!strings.Contains(strings.ToLower(rec.Notes), q) {
			continue
		}
		hits = append(hits, SearchCheckHit{
			ID:     rec.ID,
			Name:   rec.Name,
			Type:   CheckType(rec.Type),
			Target: rec.Target,
			Health: effectiveHealth(rec, now),
		})
		if len(hits) >= limit {
			break
		}
	}
	return hits, nil
}

func isPausedAt(enabled bool, snoozeUntil *time.Time, now time.Time) bool {
	if !enabled {
		return true
	}
	if snoozeUntil != nil && now.Before(snoozeUntil.UTC()) {
		return true
	}
	return false
}

func effectiveHealth(rec db.CheckRecord, now time.Time) HealthState {
	if isPausedAt(rec.Enabled, rec.SnoozeUntil, now) {
		return HealthPaused
	}
	health := HealthState(rec.Health)
	if health == "" {
		return HealthUnknown
	}
	return health
}

func (s *Service) reconcileExpiredSnooze(ctx context.Context, rec db.CheckRecord, now time.Time) (db.CheckRecord, error) {
	if rec.SnoozeUntil == nil || now.Before(rec.SnoozeUntil.UTC()) {
		return rec, nil
	}
	lock := s.getCheckLock(rec.ID)
	lock.Lock()
	defer lock.Unlock()

	fresh, err := s.repo.GetCheckByID(ctx, rec.ID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return rec, nil
		}
		return rec, err
	}
	return s.reconcileExpiredSnoozeLocked(ctx, fresh, now)
}

func (s *Service) reconcileExpiredSnoozeLocked(ctx context.Context, rec db.CheckRecord, now time.Time) (db.CheckRecord, error) {
	if rec.SnoozeUntil == nil || now.Before(rec.SnoozeUntil.UTC()) {
		return rec, nil
	}
	expiredAt := rec.SnoozeUntil.UTC()
	if rec.Enabled {
		if rec.PausedSince != nil && expiredAt.After(rec.PausedSince.UTC()) {
			if err := s.repo.InsertCheckGap(ctx, db.CheckGapRecord{
				ID:        uuid.NewString(),
				CheckID:   rec.ID,
				StartedAt: rec.PausedSince.UTC(),
				EndedAt:   expiredAt,
				Reason:    GapReasonPaused,
			}); err != nil {
				return rec, err
			}
		}
		updated, err := s.repo.UpdateCheckPauseState(ctx, rec.ID, true, nil, nil, expiredAt)
		if err != nil {
			return db.CheckRecord{}, err
		}
		s.publishHealthChange(HealthChangeEvent{
			CheckID:    updated.ID,
			Health:     effectiveHealth(updated, now),
			EntityType: updated.EntityType,
			EntityID:   updated.EntityID,
			ChangedAt:  now,
		})
		return updated, nil
	}
	// Disabled and snooze expired: clear stale snooze_until while preserving paused_since.
	return s.repo.UpdateCheckPauseState(ctx, rec.ID, false, nil, rec.PausedSince, now)
}

func (s *Service) applyPauseTransition(
	ctx context.Context,
	checkID string,
	wasPaused bool,
	oldPausedSince *time.Time,
	nextEnabled bool,
	nextSnoozeUntil *time.Time,
	now time.Time,
) (*time.Time, error) {
	nowPaused := isPausedAt(nextEnabled, nextSnoozeUntil, now)
	switch {
	case !wasPaused && nowPaused:
		t := now.UTC()
		return &t, nil
	case wasPaused && nowPaused:
		if oldPausedSince != nil {
			t := oldPausedSince.UTC()
			return &t, nil
		}
		t := now.UTC()
		return &t, nil
	case wasPaused && !nowPaused:
		if oldPausedSince != nil && now.UTC().After(oldPausedSince.UTC()) {
			if err := s.repo.InsertCheckGap(ctx, db.CheckGapRecord{
				ID:        uuid.NewString(),
				CheckID:   checkID,
				StartedAt: oldPausedSince.UTC(),
				EndedAt:   now.UTC(),
				Reason:    GapReasonPaused,
			}); err != nil {
				return nil, err
			}
		}
		return nil, nil
	default:
		return nil, nil
	}
}

func mapCheckRecordAt(rec db.CheckRecord, now time.Time) (Check, error) {
	var conds []Condition
	if rec.ConditionsJSON != "" {
		if err := json.Unmarshal([]byte(rec.ConditionsJSON), &conds); err != nil {
			return Check{}, fmt.Errorf("decode check conditions: %w", err)
		}
	}
	if conds == nil {
		conds = []Condition{}
	}
	var activeSnooze *time.Time
	if rec.SnoozeUntil != nil && now.Before(rec.SnoozeUntil.UTC()) {
		t := rec.SnoozeUntil.UTC()
		activeSnooze = &t
	}
	health := effectiveHealth(rec, now)
	return Check{
		ID:                      rec.ID,
		Name:                    rec.Name,
		Type:                    CheckType(rec.Type),
		Target:                  rec.Target,
		HTTPMethod:              rec.HTTPMethod,
		VerifyTLS:               rec.VerifyTLS,
		DNSRecordType:           rec.DNSRecordType,
		DNSResolver:             rec.DNSResolver,
		IntervalSeconds:         rec.IntervalSeconds,
		TimeoutSeconds:          rec.TimeoutSeconds,
		Conditions:              conds,
		FailureThreshold:        rec.FailureThreshold,
		SuccessThreshold:        rec.SuccessThreshold,
		ReminderIntervalSeconds: rec.ReminderIntervalSeconds,
		Enabled:                 rec.Enabled,
		SnoozeUntil:             activeSnooze,
		EntityType:              rec.EntityType,
		EntityID:                rec.EntityID,
		Orphaned:                rec.Orphaned,
		Notes:                   rec.Notes,
		Health:                  health,
		ConsecutiveFailures:     rec.ConsecutiveFailures,
		ConsecutiveSuccesses:    rec.ConsecutiveSuccesses,
		LastRunAt:               rec.LastRunAt,
		LastStateChangeAt:       rec.LastStateChangeAt,
		LastAlertedAt:           rec.LastAlertedAt,
		LastResponseTimeMS:      rec.LastResponseTimeMS,
		LastPassed:              rec.LastPassed,
		LastError:               rec.LastError,
		CreatedAt:               rec.CreatedAt,
		UpdatedAt:               rec.UpdatedAt,
	}, nil
}

func sortChecks(items []Check, sortBy, sortDir string) {
	desc := strings.EqualFold(strings.TrimSpace(sortDir), "desc")
	field := strings.ToLower(strings.TrimSpace(sortBy))
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		var cmp int
		switch field {
		case "type":
			cmp = strings.Compare(string(a.Type), string(b.Type))
		case "health":
			cmp = healthRank(a.Health) - healthRank(b.Health)
		case "interval_seconds":
			cmp = a.IntervalSeconds - b.IntervalSeconds
		case "last_run_at":
			cmp = compareTimePtr(a.LastRunAt, b.LastRunAt)
		case "updated_at":
			cmp = a.UpdatedAt.Compare(b.UpdatedAt)
		default:
			cmp = strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
		}
		if cmp == 0 {
			cmp = strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
		}
		if desc {
			return cmp > 0
		}
		return cmp < 0
	})
}

func healthRank(h HealthState) int {
	switch h {
	case HealthUnhealthy:
		return 0
	case HealthUnknown:
		return 1
	case HealthPaused:
		return 2
	case HealthHealthy:
		return 3
	default:
		return 4
	}
}

func compareTimePtr(a, b *time.Time) int {
	if a == nil && b == nil {
		return 0
	}
	if a == nil {
		return -1
	}
	if b == nil {
		return 1
	}
	return a.Compare(*b)
}
