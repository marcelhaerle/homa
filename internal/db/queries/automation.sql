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
