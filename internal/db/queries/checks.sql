-- name: CreateCheck :one
INSERT INTO checks (
    id,
    name,
    type,
    target,
    http_method,
    verify_tls,
    dns_record_type,
    dns_resolver,
    interval_seconds,
    timeout_seconds,
    conditions_json,
    failure_threshold,
    success_threshold,
    reminder_interval_seconds,
    enabled,
    snooze_until,
    paused_since,
    entity_type,
    entity_id,
    orphaned,
    notes,
    health,
    consecutive_failures,
    consecutive_successes,
    created_at,
    updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: GetCheckByID :one
SELECT *
FROM checks
WHERE id = ?;

-- name: ListAllChecks :many
SELECT *
FROM checks
ORDER BY LOWER(name) ASC, id ASC;

-- name: ListChecksByEntity :many
SELECT *
FROM checks
WHERE entity_type = ? AND entity_id = ?
ORDER BY LOWER(name) ASC, id ASC;

-- name: UpdateCheck :one
UPDATE checks
SET name = ?,
    type = ?,
    target = ?,
    http_method = ?,
    verify_tls = ?,
    dns_record_type = ?,
    dns_resolver = ?,
    interval_seconds = ?,
    timeout_seconds = ?,
    conditions_json = ?,
    failure_threshold = ?,
    success_threshold = ?,
    reminder_interval_seconds = ?,
    enabled = ?,
    snooze_until = ?,
    paused_since = ?,
    entity_type = ?,
    entity_id = ?,
    orphaned = ?,
    notes = ?,
    updated_at = ?
WHERE id = ?
RETURNING *;

-- name: OrphanChecksByEntity :execrows
UPDATE checks
SET entity_type = '',
    entity_id = '',
    orphaned = 1,
    updated_at = ?
WHERE entity_type = ? AND entity_id = ?;

-- name: UpdateCheckPauseState :one
UPDATE checks
SET enabled = ?,
    snooze_until = ?,
    paused_since = ?,
    updated_at = ?
WHERE id = ?
RETURNING *;

-- name: UpdateCheckState :exec
UPDATE checks
SET health = ?,
    consecutive_failures = ?,
    consecutive_successes = ?,
    last_run_at = ?,
    last_state_change_at = ?,
    last_alerted_at = ?,
    last_response_time_ms = ?,
    last_passed = ?,
    last_error = ?
WHERE id = ?;

-- name: DeleteCheck :execrows
DELETE FROM checks
WHERE id = ?;

-- name: InsertCheckResult :exec
INSERT INTO check_results (
    id,
    check_id,
    checked_at,
    passed,
    response_time_ms,
    status_code,
    error_message,
    condition_results_json
) VALUES (?, ?, ?, ?, ?, ?, ?, ?);

-- name: ListCheckResultsByCheckID :many
SELECT *
FROM check_results
WHERE check_id = ?
ORDER BY checked_at DESC, id DESC
LIMIT ? OFFSET ?;

-- name: CountCheckResultsByCheckID :one
SELECT COUNT(*)
FROM check_results
WHERE check_id = ?;

-- name: ListCheckResultsBefore :many
SELECT *
FROM check_results
WHERE checked_at < ?
ORDER BY check_id ASC, checked_at ASC, id ASC;

-- name: ListCheckResultsByCheckIDSince :many
SELECT *
FROM check_results
WHERE check_id = ? AND checked_at >= ?
ORDER BY checked_at ASC, id ASC;

-- name: DeleteCheckResultsBefore :execrows
DELETE FROM check_results
WHERE checked_at < ?;

-- name: GetCheckResultRollup :one
SELECT *
FROM check_result_rollups
WHERE check_id = ? AND bucket_start = ?;

-- name: UpsertCheckResultRollup :exec
INSERT INTO check_result_rollups (
    check_id,
    bucket_start,
    total_count,
    passed_count,
    failed_count,
    pass_rate,
    min_response_time_ms,
    avg_response_time_ms,
    max_response_time_ms
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(check_id, bucket_start) DO UPDATE SET
    total_count = excluded.total_count,
    passed_count = excluded.passed_count,
    failed_count = excluded.failed_count,
    pass_rate = excluded.pass_rate,
    min_response_time_ms = excluded.min_response_time_ms,
    avg_response_time_ms = excluded.avg_response_time_ms,
    max_response_time_ms = excluded.max_response_time_ms;

-- name: ListCheckResultRollupsByCheckIDSince :many
SELECT *
FROM check_result_rollups
WHERE check_id = ? AND bucket_start >= ?
ORDER BY bucket_start ASC;

-- name: DeleteCheckResultRollupsBefore :execrows
DELETE FROM check_result_rollups
WHERE bucket_start < ?;

-- name: InsertCheckStateTransition :exec
INSERT INTO check_state_transitions (
    id,
    check_id,
    from_health,
    to_health,
    occurred_at,
    reason
) VALUES (?, ?, ?, ?, ?, ?);

-- name: ListCheckStateTransitionsByCheckID :many
SELECT *
FROM check_state_transitions
WHERE check_id = ?
ORDER BY occurred_at DESC, id DESC
LIMIT ?;

-- name: InsertCheckGap :exec
INSERT INTO check_gaps (
    id,
    check_id,
    started_at,
    ended_at,
    reason
) VALUES (?, ?, ?, ?, ?);

-- name: ListCheckGapsByCheckID :many
SELECT *
FROM check_gaps
WHERE check_id = ?
ORDER BY ended_at DESC, id DESC
LIMIT ?;

-- name: ListCheckGapsByCheckIDSince :many
SELECT *
FROM check_gaps
WHERE check_id = ? AND ended_at >= ?
ORDER BY started_at ASC, id ASC;

-- name: ListCheckSecretsByCheckID :many
SELECT *
FROM check_secrets
WHERE check_id = ?
ORDER BY secret_key ASC;

-- name: ListAllCheckSecrets :many
SELECT *
FROM check_secrets
ORDER BY check_id ASC, secret_key ASC;

-- name: UpsertCheckSecret :exec
INSERT INTO check_secrets (
    check_id,
    secret_key,
    ciphertext,
    updated_at
) VALUES (?, ?, ?, ?)
ON CONFLICT(check_id, secret_key) DO UPDATE SET
    ciphertext = excluded.ciphertext,
    updated_at = excluded.updated_at;

-- name: DeleteCheckSecretsByCheckID :exec
DELETE FROM check_secrets
WHERE check_id = ?;

-- name: InsertIgnoredCheckSuggestion :exec
INSERT INTO ignored_check_suggestions (
    entity_type,
    entity_id,
    check_type,
    target,
    dns_record_type,
    created_at
) VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT(entity_type, entity_id, check_type, target, dns_record_type) DO NOTHING;

-- name: DeleteIgnoredCheckSuggestion :exec
DELETE FROM ignored_check_suggestions
WHERE entity_type = ?
  AND entity_id = ?
  AND check_type = ?
  AND target = ?
  AND dns_record_type = ?;

-- name: DeleteIgnoredCheckSuggestionsByEntity :exec
DELETE FROM ignored_check_suggestions
WHERE entity_type = ? AND entity_id = ?;

-- name: ListIgnoredCheckSuggestions :many
SELECT *
FROM ignored_check_suggestions;

-- name: ListIgnoredCheckSuggestionsByEntity :many
SELECT *
FROM ignored_check_suggestions
WHERE entity_type = ? AND entity_id = ?;
