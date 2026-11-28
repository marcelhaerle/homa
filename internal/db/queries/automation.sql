-- name: CreateAutomationTarget :one
INSERT INTO automation_targets (
    id, name, provider_type, config_json, enabled, auto_sync,
    last_test_status, last_test_message, last_tested_at,
    last_sync_status, last_synced_at, notes, created_at, updated_at
)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING id, name, provider_type, config_json, enabled, auto_sync,
          last_test_status, last_test_message, last_tested_at,
          last_sync_status, last_synced_at, notes, created_at, updated_at;

-- name: GetAutomationTargetByID :one
SELECT id, name, provider_type, config_json, enabled, auto_sync,
       last_test_status, last_test_message, last_tested_at,
       last_sync_status, last_synced_at, notes, created_at, updated_at
FROM automation_targets
WHERE id = ?;

-- name: ListAllAutomationTargets :many
SELECT id, name, provider_type, config_json, enabled, auto_sync,
       last_test_status, last_test_message, last_tested_at,
       last_sync_status, last_synced_at, notes, created_at, updated_at
FROM automation_targets
ORDER BY LOWER(name) ASC, id ASC;

-- name: UpdateAutomationTarget :one
UPDATE automation_targets
SET name = ?, config_json = ?, enabled = ?, auto_sync = ?, notes = ?, updated_at = ?
WHERE id = ?
RETURNING id, name, provider_type, config_json, enabled, auto_sync,
          last_test_status, last_test_message, last_tested_at,
          last_sync_status, last_synced_at, notes, created_at, updated_at;

-- name: UpdateAutomationTargetTestStatus :one
UPDATE automation_targets
SET last_test_status = ?, last_test_message = ?, last_tested_at = ?, updated_at = ?
WHERE id = ?
RETURNING id, name, provider_type, config_json, enabled, auto_sync,
          last_test_status, last_test_message, last_tested_at,
          last_sync_status, last_synced_at, notes, created_at, updated_at;

-- name: DeleteAutomationTarget :execrows
DELETE FROM automation_targets
WHERE id = ?;

-- name: UpsertTargetSecret :exec
INSERT INTO target_secrets (target_id, secret_key, ciphertext, updated_at)
VALUES (?, ?, ?, ?)
ON CONFLICT(target_id, secret_key)
DO UPDATE SET ciphertext = excluded.ciphertext, updated_at = excluded.updated_at;

-- name: DeleteTargetSecret :exec
DELETE FROM target_secrets
WHERE target_id = ? AND secret_key = ?;

-- name: ListTargetSecretsByTargetID :many
SELECT target_id, secret_key, ciphertext, updated_at
FROM target_secrets
WHERE target_id = ?
ORDER BY secret_key ASC;

-- name: ListAllTargetSecretMetadata :many
SELECT target_id, secret_key, updated_at
FROM target_secrets
ORDER BY target_id ASC, secret_key ASC;

-- name: UpdateAutomationTargetSyncStatus :one
UPDATE automation_targets
SET last_sync_status = ?,
    last_synced_at = COALESCE(?, last_synced_at),
    updated_at = ?
WHERE id = ?
RETURNING id, name, provider_type, config_json, enabled, auto_sync,
          last_test_status, last_test_message, last_tested_at,
          last_sync_status, last_synced_at, notes, created_at, updated_at;

-- name: CreateAutomationPlan :one
INSERT INTO automation_plans (
    id, target_id, provider_type, status, trigger_source,
    plan_job_run_id, apply_job_run_id,
    desired_checksum, remote_checksum,
    has_changes, has_drift,
    creates_count, updates_count, deletes_count, no_ops_count, drifts_count, unmanaged_count,
    plan_json, desired_snapshot_json, apply_result_json, stale_reason,
    created_by_user_id, created_by_name, applied_by_user_id, applied_by_name,
    created_at, applied_at, updated_at
)
VALUES (
    ?, ?, ?, ?, ?,
    ?, ?,
    ?, ?,
    ?, ?,
    ?, ?, ?, ?, ?, ?,
    ?, ?, ?, ?,
    ?, ?, ?, ?,
    ?, ?, ?
)
RETURNING id, target_id, provider_type, status, trigger_source,
          plan_job_run_id, apply_job_run_id,
          desired_checksum, remote_checksum,
          has_changes, has_drift,
          creates_count, updates_count, deletes_count, no_ops_count, drifts_count, unmanaged_count,
          plan_json, desired_snapshot_json, apply_result_json, stale_reason,
          created_by_user_id, created_by_name, applied_by_user_id, applied_by_name,
          created_at, applied_at, updated_at;

-- name: GetAutomationPlanByID :one
SELECT id, target_id, provider_type, status, trigger_source,
       plan_job_run_id, apply_job_run_id,
       desired_checksum, remote_checksum,
       has_changes, has_drift,
       creates_count, updates_count, deletes_count, no_ops_count, drifts_count, unmanaged_count,
       plan_json, desired_snapshot_json, apply_result_json, stale_reason,
       created_by_user_id, created_by_name, applied_by_user_id, applied_by_name,
       created_at, applied_at, updated_at
FROM automation_plans
WHERE id = ?;

-- name: ListAutomationPlansByTargetID :many
SELECT id, target_id, provider_type, status, trigger_source,
       plan_job_run_id, apply_job_run_id,
       desired_checksum, remote_checksum,
       has_changes, has_drift,
       creates_count, updates_count, deletes_count, no_ops_count, drifts_count, unmanaged_count,
       plan_json, desired_snapshot_json, apply_result_json, stale_reason,
       created_by_user_id, created_by_name, applied_by_user_id, applied_by_name,
       created_at, applied_at, updated_at
FROM automation_plans
WHERE target_id = ?
ORDER BY created_at DESC, id DESC
LIMIT ? OFFSET ?;

-- name: CountAutomationPlansByTargetID :one
SELECT COUNT(*) FROM automation_plans
WHERE target_id = ?;

-- name: SupersedePendingAutomationPlans :exec
UPDATE automation_plans
SET status = 'superseded',
    updated_at = ?
WHERE target_id = ?
  AND status = 'pending'
  AND id != ?;

-- name: MarkAutomationPlanStale :one
UPDATE automation_plans
SET status = 'stale',
    stale_reason = ?,
    updated_at = ?
WHERE id = ?
RETURNING id, target_id, provider_type, status, trigger_source,
          plan_job_run_id, apply_job_run_id,
          desired_checksum, remote_checksum,
          has_changes, has_drift,
          creates_count, updates_count, deletes_count, no_ops_count, drifts_count, unmanaged_count,
          plan_json, desired_snapshot_json, apply_result_json, stale_reason,
          created_by_user_id, created_by_name, applied_by_user_id, applied_by_name,
          created_at, applied_at, updated_at;

-- name: MarkAutomationPlanApplying :one
UPDATE automation_plans
SET apply_job_run_id = ?,
    applied_by_user_id = ?,
    applied_by_name = ?,
    updated_at = ?
WHERE id = ?
RETURNING id, target_id, provider_type, status, trigger_source,
          plan_job_run_id, apply_job_run_id,
          desired_checksum, remote_checksum,
          has_changes, has_drift,
          creates_count, updates_count, deletes_count, no_ops_count, drifts_count, unmanaged_count,
          plan_json, desired_snapshot_json, apply_result_json, stale_reason,
          created_by_user_id, created_by_name, applied_by_user_id, applied_by_name,
          created_at, applied_at, updated_at;

-- name: CompleteAutomationPlanApply :one
UPDATE automation_plans
SET status = ?,
    apply_result_json = ?,
    stale_reason = ?,
    applied_at = ?,
    updated_at = ?
WHERE id = ?
RETURNING id, target_id, provider_type, status, trigger_source,
          plan_job_run_id, apply_job_run_id,
          desired_checksum, remote_checksum,
          has_changes, has_drift,
          creates_count, updates_count, deletes_count, no_ops_count, drifts_count, unmanaged_count,
          plan_json, desired_snapshot_json, apply_result_json, stale_reason,
          created_by_user_id, created_by_name, applied_by_user_id, applied_by_name,
          created_at, applied_at, updated_at;

-- name: GetAutomationTargetState :one
SELECT target_id, managed_state_json, desired_checksum, remote_checksum, last_plan_id, updated_at
FROM automation_target_states
WHERE target_id = ?;

-- name: UpsertAutomationTargetState :one
INSERT INTO automation_target_states (
    target_id, managed_state_json, desired_checksum, remote_checksum, last_plan_id, updated_at
)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT(target_id) DO UPDATE SET
    managed_state_json = excluded.managed_state_json,
    desired_checksum = excluded.desired_checksum,
    remote_checksum = excluded.remote_checksum,
    last_plan_id = excluded.last_plan_id,
    updated_at = excluded.updated_at
RETURNING target_id, managed_state_json, desired_checksum, remote_checksum, last_plan_id, updated_at;
