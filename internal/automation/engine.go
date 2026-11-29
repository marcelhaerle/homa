package automation

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	"homa/internal/db"
	"homa/internal/inventory"
	"homa/internal/jobs"
	"homa/internal/webhooks"
)

// Actor identifies the authenticated operator or system component initiating a Plan or Apply run.
type Actor struct {
	UserID *string
	Name   string
}

// Plan represents an immutable persisted Plan snapshot and its lifecycle metadata.
type Plan struct {
	ID              string       `json:"id" doc:"Unique immutable plan snapshot identifier"`
	TargetID        string       `json:"target_id" doc:"Automation target identifier"`
	TargetName      string       `json:"target_name" doc:"Human-readable automation target name"`
	ProviderType    string       `json:"provider_type" doc:"Automation provider type"`
	Status          string       `json:"status" doc:"Plan lifecycle status (pending, no_changes, applied, stale, superseded, failed)"`
	TriggerSource   string       `json:"trigger_source" doc:"How this plan was created (manual, auto_sync, schedule)"`
	PlanJobRunID    *string      `json:"plan_job_run_id,omitempty" doc:"Job run ID that generated this plan"`
	ApplyJobRunID   *string      `json:"apply_job_run_id,omitempty" doc:"Job run ID that applied this plan, if any"`
	DesiredChecksum string       `json:"desired_checksum" doc:"Canonical SHA-256 checksum of Homa desired state at plan time"`
	RemoteChecksum  string       `json:"remote_checksum" doc:"Canonical SHA-256 checksum of live remote state at plan time"`
	Plan            PlanResult   `json:"plan" doc:"Structured diff snapshot detailing creates, updates, deletes, no-ops, drift, and unmanaged entries"`
	ApplyResult     *ApplyResult `json:"apply_result,omitempty" doc:"Execution outcome once applied"`
	StaleReason     string       `json:"stale_reason,omitempty" doc:"Actionable reason when plan status is stale"`
	CreatedByName   string       `json:"created_by_name,omitempty" doc:"Operator or system actor who generated the plan"`
	AppliedByName   string       `json:"applied_by_name,omitempty" doc:"Operator or system actor who applied the plan"`
	CreatedAt       time.Time    `json:"created_at" doc:"UTC timestamp when the plan snapshot was persisted"`
	AppliedAt       *time.Time   `json:"applied_at,omitempty" doc:"UTC timestamp when the plan was applied"`
	UpdatedAt       time.Time    `json:"updated_at" doc:"UTC last-updated timestamp"`
}

// PlanListResult holds a paginated list of persisted Plan snapshots for an automation target.
type PlanListResult struct {
	Items      []Plan `json:"items" doc:"Persisted plan snapshots ordered newest first"`
	Total      int    `json:"total" doc:"Total number of persisted plans for this target"`
	Page       int    `json:"page" doc:"Current 1-indexed page number"`
	PageSize   int    `json:"page_size" doc:"Items per page"`
	TotalPages int    `json:"total_pages" doc:"Total number of available pages"`
}

// ConfigureEngine attaches inventory reading and background job runner handlers for Plan, Apply, and Auto-Sync.
func (s *Service) ConfigureEngine(inv *inventory.Service, runner *jobs.Runner) {
	s.inv = inv
	s.runner = runner
	if runner != nil {
		runner.RegisterHandler(JobTypePlan, s.runPlanJob)
		runner.RegisterHandler(JobTypeApply, s.runApplyJob)
		runner.RegisterHandler(JobTypeAutoSync, s.runAutoSyncJob)
		runner.OnRunComplete(s.handleJobRunComplete)
	}
}

func (s *Service) handleJobRunComplete(run jobs.JobRun) {
	if run.TargetType != "automation_target" || run.TargetID == nil || *run.TargetID == "" {
		return
	}
	s.flushPendingAutoSync(*run.TargetID)
}

// TriggerPlan enqueues an asynchronous Plan job for an automation target via the in-process job runner.
func (s *Service) TriggerPlan(ctx context.Context, targetID string, actor Actor) (jobs.JobRun, error) {
	if s.runner == nil || s.inv == nil {
		return jobs.JobRun{}, fmt.Errorf("%w: automation engine is not configured", ErrNotImplemented)
	}

	target, err := s.repo.GetTargetByID(ctx, targetID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return jobs.JobRun{}, ErrNotFound
		}
		return jobs.JobRun{}, err
	}
	if !target.Enabled {
		return jobs.JobRun{}, fmt.Errorf("%w: enable target %q before running Plan", ErrTargetDisabled, target.Name)
	}
	if _, ok := s.registry.Get(target.ProviderType); !ok {
		return jobs.JobRun{}, fmt.Errorf("%w: unsupported automation provider %q", ErrValidation, target.ProviderType)
	}

	tid := target.ID
	run, err := s.runner.Enqueue(ctx, jobs.EnqueueInput{
		JobType:           JobTypePlan,
		TargetType:        "automation_target",
		TargetID:          &tid,
		TargetName:        target.Name,
		DedupeKey:         targetDedupeKey(target.ID),
		TriggerSource:     jobs.TriggerManual,
		TriggeredByUserID: actor.UserID,
		TriggeredByName:   actor.Name,
		Payload: map[string]any{
			"target_id": target.ID,
		},
	})
	if err != nil {
		if errors.Is(err, jobs.ErrOverlap) {
			return jobs.JobRun{}, ErrJobOverlap
		}
		return jobs.JobRun{}, err
	}
	return run, nil
}

// ListPlans returns paginated persisted Plan snapshots for an automation target.
func (s *Service) ListPlans(ctx context.Context, targetID string, page, pageSize int) (PlanListResult, error) {
	target, err := s.repo.GetTargetByID(ctx, targetID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return PlanListResult{}, ErrNotFound
		}
		return PlanListResult{}, err
	}

	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 20
	}
	if pageSize > maxPageSize {
		pageSize = maxPageSize
	}

	offset := (page - 1) * pageSize
	rows, total, err := s.repo.ListPlansByTarget(ctx, target.ID, pageSize, offset)
	if err != nil {
		return PlanListResult{}, err
	}

	items := make([]Plan, 0, len(rows))
	for _, row := range rows {
		items = append(items, hydrateAutomationPlan(row, target.Name))
	}

	totalPages := 0
	if total > 0 {
		totalPages = (total + pageSize - 1) / pageSize
	}
	return PlanListResult{
		Items:      items,
		Total:      total,
		Page:       page,
		PageSize:   pageSize,
		TotalPages: totalPages,
	}, nil
}

// GetPlan retrieves a single immutable persisted Plan snapshot by ID.
func (s *Service) GetPlan(ctx context.Context, planID string) (Plan, error) {
	row, err := s.repo.GetPlanByID(ctx, planID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Plan{}, ErrNotFound
		}
		return Plan{}, err
	}
	targetName := row.TargetID
	if target, tErr := s.repo.GetTargetByID(ctx, row.TargetID); tErr == nil {
		targetName = target.Name
	}
	return hydrateAutomationPlan(row, targetName), nil
}

// TriggerApply validates plan freshness against both current Homa desired state and live remote target state,
// rejecting stale plans with ErrPlanStale and otherwise enqueuing an asynchronous Apply job.
func (s *Service) TriggerApply(ctx context.Context, planID string, actor Actor) (jobs.JobRun, error) {
	if s.runner == nil || s.inv == nil {
		return jobs.JobRun{}, fmt.Errorf("%w: automation engine is not configured", ErrNotImplemented)
	}

	planRec, err := s.repo.GetPlanByID(ctx, planID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return jobs.JobRun{}, ErrNotFound
		}
		return jobs.JobRun{}, err
	}

	switch planRec.Status {
	case PlanStatusApplied:
		return jobs.JobRun{}, fmt.Errorf("%w: plan %s has already been applied", ErrConflict, planRec.ID)
	case PlanStatusNoChanges:
		return jobs.JobRun{}, fmt.Errorf("%w: plan %s has no changes to apply", ErrValidation, planRec.ID)
	case PlanStatusStale:
		reason := planRec.StaleReason
		if reason == "" {
			reason = "state has changed since this plan was generated; please re-plan before applying"
		}
		return jobs.JobRun{}, fmt.Errorf("%w: %s", ErrPlanStale, reason)
	case PlanStatusSuperseded:
		return jobs.JobRun{}, fmt.Errorf("%w: plan %s has been superseded by a newer plan; please review and apply the latest plan", ErrPlanStale, planRec.ID)
	case PlanStatusFailed:
		return jobs.JobRun{}, fmt.Errorf("%w: plan %s previously failed; please re-plan before applying again", ErrPlanStale, planRec.ID)
	case PlanStatusPending:
		if !planRec.HasChanges {
			return jobs.JobRun{}, fmt.Errorf("%w: plan %s has no changes to apply", ErrValidation, planRec.ID)
		}
	default:
		return jobs.JobRun{}, fmt.Errorf("%w: plan %s cannot be applied in status %q", ErrConflict, planRec.ID, planRec.Status)
	}

	target, provider, runtimeTarget, snapshot, err := s.prepareTargetExecution(ctx, planRec.TargetID)
	if err != nil {
		return jobs.JobRun{}, err
	}
	if !target.Enabled {
		return jobs.JobRun{}, fmt.Errorf("%w: enable target %q before applying changes", ErrTargetDisabled, target.Name)
	}

	// Verify desired and remote state checksums before dispatching Apply so stale plans are immediately blocked.
	if staleReason, staleErr := s.verifyPlanFreshness(ctx, provider, runtimeTarget, snapshot, planRec); staleErr != nil {
		return jobs.JobRun{}, staleErr
	} else if staleReason != "" {
		_, _ = s.repo.MarkPlanStale(ctx, planRec.ID, staleReason, time.Now().UTC())
		return jobs.JobRun{}, fmt.Errorf("%w: %s", ErrPlanStale, staleReason)
	}

	tid := target.ID
	run, err := s.runner.Enqueue(ctx, jobs.EnqueueInput{
		JobType:           JobTypeApply,
		TargetType:        "automation_target",
		TargetID:          &tid,
		TargetName:        target.Name,
		DedupeKey:         targetDedupeKey(target.ID),
		TriggerSource:     jobs.TriggerManual,
		TriggeredByUserID: actor.UserID,
		TriggeredByName:   actor.Name,
		Payload: map[string]any{
			"target_id": target.ID,
			"plan_id":   planRec.ID,
		},
	})
	if err != nil {
		if errors.Is(err, jobs.ErrOverlap) {
			return jobs.JobRun{}, ErrJobOverlap
		}
		return jobs.JobRun{}, err
	}

	runID := run.ID
	_, _ = s.repo.MarkPlanApplying(ctx, planRec.ID, &runID, actor.UserID, actor.Name, time.Now().UTC())
	return run, nil
}

// HandleDNSInventoryChange reacts to managed DNS inventory mutations and triggers asynchronous
// Auto-Sync for any matching target with enabled=true and auto_sync=true.
func (s *Service) HandleDNSInventoryChange(ctx context.Context, targetRef, reason string) {
	s.handleTargetInventoryChange(ctx, targetRef, reason)
}

// HandleProxyInventoryChange reacts to reverse proxy route mutations and triggers asynchronous
// Auto-Sync for any matching target with enabled=true and auto_sync=true.
func (s *Service) HandleProxyInventoryChange(ctx context.Context, targetRef, reason string) {
	s.handleTargetInventoryChange(ctx, targetRef, reason)
}

func (s *Service) handleTargetInventoryChange(ctx context.Context, targetRef, reason string) {
	if s.runner == nil || s.inv == nil || strings.TrimSpace(targetRef) == "" {
		return
	}

	target, ok := s.resolveTargetByIDOrName(ctx, targetRef)
	if !ok || !target.Enabled || !target.AutoSync {
		return
	}

	provider, exists := s.registry.Get(target.ProviderType)
	if !exists || !provider.Descriptor().SupportsAutoSync {
		return
	}

	s.enqueueAutoSyncForTarget(ctx, target, reason)
}

func (s *Service) enqueueAutoSyncForTarget(ctx context.Context, target db.AutomationTargetRecord, reason string) {
	tid := target.ID
	_, err := s.runner.Enqueue(ctx, jobs.EnqueueInput{
		JobType:         JobTypeAutoSync,
		TargetType:      "automation_target",
		TargetID:        &tid,
		TargetName:      target.Name,
		DedupeKey:       targetDedupeKey(target.ID),
		TriggerSource:   jobs.TriggerAutoSync,
		TriggeredByName: "Auto-Sync",
		Payload: map[string]any{
			"target_id": target.ID,
			"reason":    reason,
		},
	})
	if errors.Is(err, jobs.ErrOverlap) {
		// Coalesce concurrent edits into a single follow-up Auto-Sync once the in-flight run completes.
		s.autoSyncMu.Lock()
		s.pendingAutoSync[target.ID] = reason
		s.autoSyncMu.Unlock()
		return
	}
	if err != nil {
		slog.Warn("failed to enqueue auto-sync job", "target_id", target.ID, "target_name", target.Name, "error", err)
	}
}

func (s *Service) flushPendingAutoSync(targetID string) {
	s.autoSyncMu.Lock()
	reason, pending := s.pendingAutoSync[targetID]
	if pending {
		delete(s.pendingAutoSync, targetID)
	}
	s.autoSyncMu.Unlock()
	if !pending {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	target, err := s.repo.GetTargetByID(ctx, targetID)
	if err != nil || !target.Enabled || !target.AutoSync {
		return
	}
	s.enqueueAutoSyncForTarget(ctx, target, reason)
}

func (s *Service) runPlanJob(ctx context.Context, rc *jobs.RunContext) (map[string]any, error) {
	targetID := strings.TrimSpace(stringFromMap(rc.Payload(), "target_id"))
	if targetID == "" {
		return nil, errors.New("missing target_id in automation_plan payload")
	}

	_ = rc.SetProgress(ctx, 0, 3)
	_ = rc.Log(ctx, jobs.LogLevelInfo, "Loading target configuration, credentials, and desired inventory state.", nil)

	target, provider, runtimeTarget, snapshot, err := s.prepareTargetExecution(ctx, targetID)
	if err != nil {
		return nil, err
	}

	desired, err := provider.RenderDesiredState(ctx, runtimeTarget, snapshot)
	if err != nil {
		return nil, fmt.Errorf("render desired state: %w", err)
	}
	_ = rc.SetProgress(ctx, 1, 3)
	_ = rc.Log(ctx, jobs.LogLevelInfo, fmt.Sprintf("Rendered desired state (%d managed resources). Inspecting live remote state...", len(desired.Resources)), nil)

	remote, err := provider.InspectRemoteState(ctx, runtimeTarget)
	if err != nil {
		return nil, fmt.Errorf("inspect remote state: %w", err)
	}
	_ = rc.SetProgress(ctx, 2, 3)
	_ = rc.Log(ctx, jobs.LogLevelInfo, fmt.Sprintf("Fetched live remote state (%d remote records). Computing diff...", len(remote.Resources)), nil)

	planResult, err := provider.ComputePlan(ctx, runtimeTarget, desired, remote)
	if err != nil {
		return nil, fmt.Errorf("compute plan: %w", err)
	}

	persisted, err := s.persistPlanSnapshot(ctx, target, rc.Run(), desired, planResult)
	if err != nil {
		return nil, err
	}

	// Reflect sync/drift posture on the target row.
	now := time.Now().UTC()
	if planResult.HasDrift || planResult.HasChanges {
		_, _ = s.repo.UpdateTargetSyncStatus(ctx, target.ID, SyncStatusDrift, nil, now)
	} else {
		_, _ = s.repo.UpdateTargetSyncStatus(ctx, target.ID, SyncStatusOK, &now, now)
	}
	if planResult.HasDrift {
		s.emitAutomationEvent(
			webhooks.EventAutomationDriftDetected,
			webhooks.SeverityWarning,
			fmt.Sprintf("Drift detected on %s", target.Name),
			fmt.Sprintf("Plan %s detected external drift (%d drift(s); %d create(s), %d update(s), %d delete(s)) on %s.", persisted.ID, planResult.Summary.Drifts, planResult.Summary.Creates, planResult.Summary.Updates, planResult.Summary.Deletes, target.Name),
			now,
			target.ID, target.Name, target.ProviderType, persisted.ID, rc.Run().ID,
			map[string]any{
				"has_drift":   planResult.HasDrift,
				"has_changes": planResult.HasChanges,
				"creates":     planResult.Summary.Creates,
				"updates":     planResult.Summary.Updates,
				"deletes":     planResult.Summary.Deletes,
				"drifts":      planResult.Summary.Drifts,
			},
		)
	}

	_ = rc.SetProgress(ctx, 3, 3)
	_ = rc.Log(ctx, jobs.LogLevelInfo, formatPlanSummaryLog(persisted.ID, planResult), map[string]any{
		"plan_id":   persisted.ID,
		"creates":   planResult.Summary.Creates,
		"updates":   planResult.Summary.Updates,
		"deletes":   planResult.Summary.Deletes,
		"drifts":    planResult.Summary.Drifts,
		"unmanaged": planResult.Summary.Unmanaged,
	})

	return map[string]any{
		"plan_id":     persisted.ID,
		"status":      persisted.Status,
		"has_changes": planResult.HasChanges,
		"has_drift":   planResult.HasDrift,
		"creates":     planResult.Summary.Creates,
		"updates":     planResult.Summary.Updates,
		"deletes":     planResult.Summary.Deletes,
		"no_ops":      planResult.Summary.NoOps,
		"drifts":      planResult.Summary.Drifts,
		"unmanaged":   planResult.Summary.Unmanaged,
	}, nil
}

func (s *Service) runApplyJob(ctx context.Context, rc *jobs.RunContext) (map[string]any, error) {
	targetID := strings.TrimSpace(stringFromMap(rc.Payload(), "target_id"))
	planID := strings.TrimSpace(stringFromMap(rc.Payload(), "plan_id"))
	if targetID == "" || planID == "" {
		return nil, errors.New("missing target_id or plan_id in automation_apply payload")
	}

	planRec, err := s.repo.GetPlanByID(ctx, planID)
	if err != nil {
		s.emitApplyFailure(targetID, rc.Run().TargetName, "", planID, rc.Run().ID, err)
		return nil, fmt.Errorf("load plan %s: %w", planID, err)
	}

	target, provider, runtimeTarget, snapshot, err := s.prepareTargetExecution(ctx, targetID)
	if err != nil {
		s.emitApplyFailure(targetID, rc.Run().TargetName, planRec.ProviderType, planRec.ID, rc.Run().ID, err)
		return nil, err
	}

	_ = rc.Log(ctx, jobs.LogLevelInfo, fmt.Sprintf("Re-verifying plan %s against desired and live remote state before apply...", planID), nil)
	if staleReason, staleErr := s.verifyPlanFreshness(ctx, provider, runtimeTarget, snapshot, planRec); staleErr != nil {
		s.emitApplyFailure(target.ID, target.Name, target.ProviderType, planRec.ID, rc.Run().ID, staleErr)
		return nil, staleErr
	} else if staleReason != "" {
		now := time.Now().UTC()
		_, _ = s.repo.CompletePlanApply(ctx, planRec.ID, PlanStatusStale, "", staleReason, nil, now)
		_ = rc.Log(ctx, jobs.LogLevelWarn, "Blocked apply: "+staleReason, map[string]any{"plan_id": planRec.ID})
		s.emitAutomationEvent(
			webhooks.EventAutomationApplyFailed,
			webhooks.SeverityError,
			fmt.Sprintf("Apply blocked on %s (stale plan)", target.Name),
			staleReason,
			now,
			target.ID, target.Name, target.ProviderType, planRec.ID, rc.Run().ID,
			map[string]any{"error": staleReason},
		)
		return nil, fmt.Errorf("%w: %s", ErrPlanStale, staleReason)
	}

	var planResult PlanResult
	if err := json.Unmarshal([]byte(planRec.PlanJSON), &planResult); err != nil {
		return nil, fmt.Errorf("decode plan snapshot: %w", err)
	}

	applyResult, applyErr := s.applyAndFinalizePlan(ctx, rc, target, provider, runtimeTarget, planRec, planResult)
	if applyErr != nil {
		return nil, applyErr
	}

	_ = rc.Log(ctx, jobs.LogLevelInfo, fmt.Sprintf("Apply succeeded: %d resource changes applied to %s.", applyResult.Applied, target.Name), map[string]any{
		"plan_id": planRec.ID,
		"applied": applyResult.Applied,
	})

	return map[string]any{
		"plan_id": planRec.ID,
		"applied": applyResult.Applied,
		"failed":  applyResult.Failed,
		"creates": planResult.Summary.Creates,
		"updates": planResult.Summary.Updates,
		"deletes": planResult.Summary.Deletes,
	}, nil
}

func (s *Service) runAutoSyncJob(ctx context.Context, rc *jobs.RunContext) (map[string]any, error) {
	targetID := strings.TrimSpace(stringFromMap(rc.Payload(), "target_id"))
	reason := strings.TrimSpace(stringFromMap(rc.Payload(), "reason"))
	if targetID == "" {
		return nil, errors.New("missing target_id in automation_auto_sync payload")
	}

	if reason != "" {
		_ = rc.Log(ctx, jobs.LogLevelInfo, fmt.Sprintf("Auto-Sync triggered: %s", reason), nil)
	} else {
		_ = rc.Log(ctx, jobs.LogLevelInfo, "Auto-Sync triggered by inventory update.", nil)
	}

	target, provider, runtimeTarget, snapshot, err := s.prepareTargetExecution(ctx, targetID)
	if err != nil {
		s.emitApplyFailure(targetID, rc.Run().TargetName, "", "", rc.Run().ID, err)
		return nil, err
	}
	if !target.Enabled || !target.AutoSync {
		_ = rc.Log(ctx, jobs.LogLevelInfo, "Skipping Auto-Sync because target is disabled or Auto-Sync was turned off.", nil)
		return map[string]any{"skipped": true}, nil
	}

	desired, err := provider.RenderDesiredState(ctx, runtimeTarget, snapshot)
	if err != nil {
		s.emitApplyFailure(target.ID, target.Name, target.ProviderType, "", rc.Run().ID, err)
		return nil, fmt.Errorf("render desired state: %w", err)
	}
	remote, err := provider.InspectRemoteState(ctx, runtimeTarget)
	if err != nil {
		s.emitApplyFailure(target.ID, target.Name, target.ProviderType, "", rc.Run().ID, err)
		return nil, fmt.Errorf("inspect remote state: %w", err)
	}
	planResult, err := provider.ComputePlan(ctx, runtimeTarget, desired, remote)
	if err != nil {
		s.emitApplyFailure(target.ID, target.Name, target.ProviderType, "", rc.Run().ID, err)
		return nil, fmt.Errorf("compute plan: %w", err)
	}

	persisted, err := s.persistPlanSnapshot(ctx, target, rc.Run(), desired, planResult)
	if err != nil {
		s.emitApplyFailure(target.ID, target.Name, target.ProviderType, "", rc.Run().ID, err)
		return nil, err
	}

	now := time.Now().UTC()
	if planResult.HasDrift {
		s.emitAutomationEvent(
			webhooks.EventAutomationDriftDetected,
			webhooks.SeverityWarning,
			fmt.Sprintf("Drift detected on %s", target.Name),
			fmt.Sprintf("Auto-Sync detected external drift (%d drift(s)) on %s.", planResult.Summary.Drifts, target.Name),
			now,
			target.ID, target.Name, target.ProviderType, persisted.ID, rc.Run().ID,
			map[string]any{
				"has_drift":   planResult.HasDrift,
				"has_changes": planResult.HasChanges,
				"creates":     planResult.Summary.Creates,
				"updates":     planResult.Summary.Updates,
				"deletes":     planResult.Summary.Deletes,
				"drifts":      planResult.Summary.Drifts,
			},
		)
	}
	if !planResult.HasChanges {
		_, _ = s.repo.UpdateTargetSyncStatus(ctx, target.ID, SyncStatusOK, &now, now)
		_ = rc.Log(ctx, jobs.LogLevelInfo, "Auto-Sync complete: target is already in sync (0 changes).", map[string]any{
			"plan_id": persisted.ID,
		})
		return map[string]any{
			"plan_id":     persisted.ID,
			"has_changes": false,
			"applied":     0,
		}, nil
	}

	runID := rc.Run().ID
	_, _ = s.repo.MarkPlanApplying(ctx, persisted.ID, &runID, nil, "Auto-Sync", now)
	_ = rc.Log(ctx, jobs.LogLevelInfo, formatPlanSummaryLog(persisted.ID, planResult), map[string]any{
		"plan_id": persisted.ID,
	})

	applyResult, applyErr := s.applyAndFinalizePlan(ctx, rc, target, provider, runtimeTarget, persisted, planResult)
	if applyErr != nil {
		return nil, applyErr
	}

	_ = rc.Log(ctx, jobs.LogLevelInfo, fmt.Sprintf("Auto-Sync applied %d changes to %s.", applyResult.Applied, target.Name), map[string]any{
		"plan_id": persisted.ID,
		"applied": applyResult.Applied,
	})

	return map[string]any{
		"plan_id":     persisted.ID,
		"has_changes": true,
		"applied":     applyResult.Applied,
		"failed":      applyResult.Failed,
		"creates":     planResult.Summary.Creates,
		"updates":     planResult.Summary.Updates,
		"deletes":     planResult.Summary.Deletes,
	}, nil
}

func (s *Service) applyAndFinalizePlan(
	ctx context.Context,
	rc *jobs.RunContext,
	target db.AutomationTargetRecord,
	provider Provider,
	runtimeTarget TargetRuntime,
	planRec db.AutomationPlanRecord,
	planResult PlanResult,
) (ApplyResult, error) {
	applyResult, applyErr := s.executeProviderApply(ctx, rc, provider, runtimeTarget, planResult)
	applyResultBytes, _ := json.Marshal(applyResult)
	now := time.Now().UTC()

	if applyErr != nil {
		_, _ = s.repo.CompletePlanApply(ctx, planRec.ID, PlanStatusFailed, string(applyResultBytes), "", nil, now)
		_, _ = s.repo.UpdateTargetSyncStatus(ctx, target.ID, SyncStatusError, nil, now)
		s.emitAutomationEvent(
			webhooks.EventAutomationApplyFailed,
			webhooks.SeverityError,
			fmt.Sprintf("Apply failed on %s", target.Name),
			fmt.Sprintf("Apply of plan %s on %s failed: %s", planRec.ID, target.Name, applyErr.Error()),
			now,
			target.ID, target.Name, target.ProviderType, planRec.ID, rc.Run().ID,
			map[string]any{
				"applied": applyResult.Applied,
				"failed":  applyResult.Failed,
				"error":   applyErr.Error(),
			},
		)
		return applyResult, applyErr
	}

	updatedRemoteChecksum := planRec.RemoteChecksum
	if postRemote, rErr := provider.InspectRemoteState(ctx, runtimeTarget); rErr == nil {
		updatedRemoteChecksum = postRemote.Checksum
		applyResult.RemoteChecksum = postRemote.Checksum
		applyResultBytes, _ = json.Marshal(applyResult)
	}

	planIDCopy := planRec.ID
	_, _ = s.repo.UpsertTargetState(ctx, db.AutomationTargetStateRecord{
		TargetID:         target.ID,
		ManagedStateJSON: planRec.DesiredSnapshotJSON,
		DesiredChecksum:  planRec.DesiredChecksum,
		RemoteChecksum:   updatedRemoteChecksum,
		LastPlanID:       &planIDCopy,
		UpdatedAt:        now,
	})
	_, _ = s.repo.CompletePlanApply(ctx, planRec.ID, PlanStatusApplied, string(applyResultBytes), "", &now, now)
	_, _ = s.repo.UpdateTargetSyncStatus(ctx, target.ID, SyncStatusOK, &now, now)
	s.emitAutomationEvent(
		webhooks.EventAutomationApplySucceeded,
		webhooks.SeverityInfo,
		fmt.Sprintf("Apply succeeded on %s", target.Name),
		fmt.Sprintf("Applied %d resource change(s) to %s (plan %s).", applyResult.Applied, target.Name, planRec.ID),
		now,
		target.ID, target.Name, target.ProviderType, planRec.ID, rc.Run().ID,
		map[string]any{
			"applied": applyResult.Applied,
			"creates": planResult.Summary.Creates,
			"updates": planResult.Summary.Updates,
			"deletes": planResult.Summary.Deletes,
		},
	)
	return applyResult, nil
}

func (s *Service) emitAutomationEvent(
	eventType, severity, title, message string,
	ts time.Time,
	targetID, targetName, providerType, planID, jobRunID string,
	extra map[string]any,
) {
	data := map[string]any{
		"target_id":   targetID,
		"target_name": targetName,
		"job_run_id":  jobRunID,
	}
	if providerType != "" {
		data["provider_type"] = providerType
	}
	if planID != "" {
		data["plan_id"] = planID
	}
	for k, v := range extra {
		data[k] = v
	}
	s.emitWebhookEvent(webhooks.Event{
		Type:      eventType,
		Title:     title,
		Message:   message,
		Severity:  severity,
		Timestamp: ts,
		Data:      data,
	})
}

func (s *Service) emitApplyFailure(targetID, targetName, providerType, planID, jobRunID string, err error) {
	label := targetName
	if label == "" {
		label = targetID
	}
	s.emitAutomationEvent(
		webhooks.EventAutomationApplyFailed,
		webhooks.SeverityError,
		fmt.Sprintf("Apply failed on %s", label),
		fmt.Sprintf("Apply on %s failed: %s", label, err.Error()),
		time.Now().UTC(),
		targetID, label, providerType, planID, jobRunID,
		map[string]any{"error": err.Error()},
	)
}

func (s *Service) executeProviderApply(
	ctx context.Context,
	rc *jobs.RunContext,
	provider Provider,
	runtimeTarget TargetRuntime,
	planResult PlanResult,
) (ApplyResult, error) {
	return provider.ApplyPlan(ctx, runtimeTarget, planResult, func(ev ProgressEvent) {
		level := strings.TrimSpace(ev.Level)
		if level == "" {
			level = jobs.LogLevelInfo
		}
		var fields map[string]any
		if ev.ResourceKey != "" {
			fields = map[string]any{"resource": ev.ResourceKey}
		}
		if ev.Total > 0 {
			_ = rc.SetProgress(ctx, ev.Completed, ev.Total)
		}
		_ = rc.Log(ctx, level, ev.Message, fields)
	})
}

func (s *Service) prepareTargetExecution(
	ctx context.Context,
	targetID string,
) (db.AutomationTargetRecord, Provider, TargetRuntime, InventorySnapshot, error) {
	rec, err := s.repo.GetTargetByID(ctx, targetID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return db.AutomationTargetRecord{}, nil, TargetRuntime{}, InventorySnapshot{}, ErrNotFound
		}
		return db.AutomationTargetRecord{}, nil, TargetRuntime{}, InventorySnapshot{}, err
	}

	provider, ok := s.registry.Get(rec.ProviderType)
	if !ok {
		return db.AutomationTargetRecord{}, nil, TargetRuntime{}, InventorySnapshot{}, fmt.Errorf("%w: unsupported automation provider %q", ErrValidation, rec.ProviderType)
	}

	decrypted, err := s.decryptTargetSecrets(ctx, rec.ID)
	if err != nil {
		return db.AutomationTargetRecord{}, nil, TargetRuntime{}, InventorySnapshot{}, err
	}

	scope := map[string]any{}
	snapshot := InventorySnapshot{
		TargetID: rec.ID,
		Data:     map[string]any{},
	}

	if stateRec, stateErr := s.repo.GetTargetState(ctx, rec.ID); stateErr == nil {
		if stateRec.ManagedStateJSON != "" {
			var lastApplied []map[string]any
			if unmarshalErr := json.Unmarshal([]byte(stateRec.ManagedStateJSON), &lastApplied); unmarshalErr == nil {
				scope["last_applied"] = lastApplied
			}
		}
		if stateRec.DesiredChecksum != "" {
			scope["last_applied_desired_checksum"] = stateRec.DesiredChecksum
		}
		if stateRec.RemoteChecksum != "" {
			scope["last_applied_remote_checksum"] = stateRec.RemoteChecksum
		}
		if stateRec.LastPlanID != nil && *stateRec.LastPlanID != "" {
			if lastPlanRec, lpErr := s.repo.GetPlanByID(ctx, *stateRec.LastPlanID); lpErr == nil && lastPlanRec.PlanJSON != "" {
				var lastPlan PlanResult
				if unmarshalErr := json.Unmarshal([]byte(lastPlanRec.PlanJSON), &lastPlan); unmarshalErr == nil && lastPlan.RenderedDocument != "" {
					scope["last_applied_document"] = lastPlan.RenderedDocument
				}
			}
		}
	}

	if provider.Descriptor().Category == CategoryDNS && s.inv != nil {
		dnsState, dnsErr := s.inv.ListDNSStateForTarget(ctx, rec.ID, rec.Name)
		if dnsErr != nil {
			return db.AutomationTargetRecord{}, nil, TargetRuntime{}, InventorySnapshot{}, fmt.Errorf("load DNS inventory state for target: %w", dnsErr)
		}

		zoneNames := make([]string, 0, len(dnsState.Zones))
		for _, z := range dnsState.Zones {
			zoneNames = append(zoneNames, strings.ToLower(strings.TrimSuffix(strings.TrimSpace(z.Name), ".")))
		}

		managedRecords := make([]map[string]any, 0, len(dnsState.Records))
		unmanagedIDs := make(map[string]bool)
		unmanagedKeys := make(map[string]bool)
		for _, r := range dnsState.Records {
			zName := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(r.ZoneName), "."))
			fqdn := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(r.FQDN), "."))
			recType := strings.ToUpper(strings.TrimSpace(string(r.RecordType)))
			val := normalizeDNSValue(recType, r.ResolvedValue)

			if !r.Managed {
				unmanagedIDs[r.ID] = true
				unmanagedKeys[recordTupleKey(techDNSRecord{Zone: zName, FQDN: fqdn, Type: recType, Value: val})] = true
				continue
			}
			if val == "" {
				// Skip managed records whose linked asset is currently unresolved.
				continue
			}
			managedRecords = append(managedRecords, map[string]any{
				"record_id":   r.ID,
				"zone":        zName,
				"fqdn":        fqdn,
				"record_type": recType,
				"value":       val,
				"ttl":         r.EffectiveTTL,
			})
		}

		scope["zones"] = zoneNames
		scope["unmanaged_record_ids"] = unmanagedIDs
		scope["unmanaged_record_keys"] = unmanagedKeys

		snapshot.Data["zones"] = zoneNames
		snapshot.Data["records"] = managedRecords
	}

	if provider.Descriptor().Category == CategoryReverseProxy && s.inv != nil {
		routes, routeErr := s.inv.ListReverseProxyRoutesForTarget(ctx, rec.ID, rec.Name)
		if routeErr != nil {
			return db.AutomationTargetRecord{}, nil, TargetRuntime{}, InventorySnapshot{}, fmt.Errorf("load reverse proxy routes for target: %w", routeErr)
		}

		routeMaps := make([]map[string]any, 0, len(routes))
		for _, r := range routes {
			routeMaps = append(routeMaps, map[string]any{
				"route_id":          r.ID,
				"hostname":          strings.ToLower(strings.TrimSuffix(strings.TrimSpace(r.Hostname), ".")),
				"upstream":          strings.TrimSpace(r.ResolvedUpstream),
				"tls_mode":          string(r.TLSMode),
				"custom_directives": r.CustomDirectives,
				"enabled":           r.Enabled,
				"service_name":      r.ServiceName,
			})
		}
		snapshot.Data["routes"] = routeMaps
	}

	runtimeTarget := TargetRuntime{
		ID:           rec.ID,
		Name:         rec.Name,
		ProviderType: rec.ProviderType,
		Config:       decodeConfigJSON(rec.ConfigJSON),
		Secrets:      decrypted,
		Scope:        scope,
	}
	return rec, provider, runtimeTarget, snapshot, nil
}

func (s *Service) decryptTargetSecrets(ctx context.Context, targetID string) (map[string]string, error) {
	secRows, err := s.repo.ListTargetSecrets(ctx, targetID)
	if err != nil {
		return nil, err
	}
	decrypted := make(map[string]string, len(secRows))
	if len(secRows) == 0 {
		return decrypted, nil
	}
	if err := s.requireVault(); err != nil {
		return nil, err
	}
	for _, sec := range secRows {
		plain, decErr := s.vault.Decrypt(sec.Ciphertext, secretAAD(targetID, sec.SecretKey))
		if decErr != nil {
			return nil, fmt.Errorf("%w: %w", ErrVaultUnavailable, decErr)
		}
		decrypted[sec.SecretKey] = plain
	}
	return decrypted, nil
}

func (s *Service) verifyPlanFreshness(
	ctx context.Context,
	provider Provider,
	runtimeTarget TargetRuntime,
	snapshot InventorySnapshot,
	planRec db.AutomationPlanRecord,
) (string, error) {
	desired, err := provider.RenderDesiredState(ctx, runtimeTarget, snapshot)
	if err != nil {
		return "", fmt.Errorf("re-render desired state for freshness check: %w", err)
	}
	if desired.Checksum != planRec.DesiredChecksum {
		return "Desired inventory state changed since this plan was generated. Re-run Plan to review updated changes before applying.", nil
	}

	remote, err := provider.InspectRemoteState(ctx, runtimeTarget)
	if err != nil {
		return "", fmt.Errorf("re-inspect remote state for freshness check: %w", err)
	}
	if remote.Checksum != planRec.RemoteChecksum {
		return "Remote target state changed since this plan was generated. Re-run Plan to inspect live drift before applying.", nil
	}

	return "", nil
}

func (s *Service) persistPlanSnapshot(
	ctx context.Context,
	target db.AutomationTargetRecord,
	run jobs.JobRun,
	desired DesiredState,
	planResult PlanResult,
) (db.AutomationPlanRecord, error) {
	planBytes, err := json.Marshal(planResult)
	if err != nil {
		return db.AutomationPlanRecord{}, fmt.Errorf("marshal plan result: %w", err)
	}
	desiredBytes, err := json.Marshal(desired.Resources)
	if err != nil {
		return db.AutomationPlanRecord{}, fmt.Errorf("marshal desired snapshot: %w", err)
	}

	status := PlanStatusNoChanges
	if planResult.HasChanges {
		status = PlanStatusPending
	}

	now := time.Now().UTC()
	runID := run.ID
	triggerSource := run.TriggerSource
	if triggerSource == "" {
		triggerSource = jobs.TriggerManual
	}

	return s.repo.CreatePlan(ctx, db.AutomationPlanRecord{
		ID:                  uuid.NewString(),
		TargetID:            target.ID,
		ProviderType:        target.ProviderType,
		Status:              status,
		TriggerSource:       triggerSource,
		PlanJobRunID:        &runID,
		DesiredChecksum:     planResult.DesiredChecksum,
		RemoteChecksum:      planResult.RemoteChecksum,
		HasChanges:          planResult.HasChanges,
		HasDrift:            planResult.HasDrift,
		CreatesCount:        planResult.Summary.Creates,
		UpdatesCount:        planResult.Summary.Updates,
		DeletesCount:        planResult.Summary.Deletes,
		NoOpsCount:          planResult.Summary.NoOps,
		DriftsCount:         planResult.Summary.Drifts,
		UnmanagedCount:      planResult.Summary.Unmanaged,
		PlanJSON:            string(planBytes),
		DesiredSnapshotJSON: string(desiredBytes),
		CreatedByUserID:     run.TriggeredByUserID,
		CreatedByName:       run.TriggeredByName,
		CreatedAt:           now,
		UpdatedAt:           now,
	}, true)
}

func (s *Service) resolveTargetByIDOrName(ctx context.Context, targetRef string) (db.AutomationTargetRecord, bool) {
	trimmed := strings.TrimSpace(targetRef)
	if trimmed == "" {
		return db.AutomationTargetRecord{}, false
	}
	if rec, err := s.repo.GetTargetByID(ctx, trimmed); err == nil {
		return rec, true
	}
	all, err := s.repo.ListAllTargets(ctx)
	if err != nil {
		return db.AutomationTargetRecord{}, false
	}
	for _, rec := range all {
		if strings.EqualFold(rec.Name, trimmed) {
			return rec, true
		}
	}
	return db.AutomationTargetRecord{}, false
}

func hydrateAutomationPlan(rec db.AutomationPlanRecord, targetName string) Plan {
	var planResult PlanResult
	if rec.PlanJSON != "" {
		_ = json.Unmarshal([]byte(rec.PlanJSON), &planResult)
	}
	if planResult.Changes == nil {
		planResult.Changes = []ResourceChange{}
	}

	var applyResult *ApplyResult
	if strings.TrimSpace(rec.ApplyResultJSON) != "" {
		var parsed ApplyResult
		if err := json.Unmarshal([]byte(rec.ApplyResultJSON), &parsed); err == nil {
			applyResult = &parsed
		}
	}

	return Plan{
		ID:              rec.ID,
		TargetID:        rec.TargetID,
		TargetName:      targetName,
		ProviderType:    rec.ProviderType,
		Status:          rec.Status,
		TriggerSource:   rec.TriggerSource,
		PlanJobRunID:    rec.PlanJobRunID,
		ApplyJobRunID:   rec.ApplyJobRunID,
		DesiredChecksum: rec.DesiredChecksum,
		RemoteChecksum:  rec.RemoteChecksum,
		Plan:            planResult,
		ApplyResult:     applyResult,
		StaleReason:     rec.StaleReason,
		CreatedByName:   rec.CreatedByName,
		AppliedByName:   rec.AppliedByName,
		CreatedAt:       rec.CreatedAt,
		AppliedAt:       rec.AppliedAt,
		UpdatedAt:       rec.UpdatedAt,
	}
}

func targetDedupeKey(targetID string) string {
	return "automation:target:" + targetID
}

func formatPlanSummaryLog(planID string, res PlanResult) string {
	return fmt.Sprintf(
		"Plan %s complete: +%d create, ~%d update, -%d delete, %d unchanged (%d drift, %d unmanaged).",
		planID,
		res.Summary.Creates,
		res.Summary.Updates,
		res.Summary.Deletes,
		res.Summary.NoOps,
		res.Summary.Drifts,
		res.Summary.Unmanaged,
	)
}
