-- name: CreateJobRun :one
INSERT INTO job_runs (
    id, job_type, status, target_type, target_id, target_name, dedupe_key,
    trigger_source, triggered_by_user_id, triggered_by_name,
    schedule_id, schedule_name, payload_json, summary_json, error_message,
    progress_completed, progress_total, queued_at, started_at, finished_at,
    created_at, updated_at
)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING id, job_type, status, target_type, target_id, target_name, dedupe_key,
          trigger_source, triggered_by_user_id, triggered_by_name,
          schedule_id, schedule_name, payload_json, summary_json, error_message,
          progress_completed, progress_total, queued_at, started_at, finished_at,
          created_at, updated_at;

-- name: GetJobRunByID :one
SELECT id, job_type, status, target_type, target_id, target_name, dedupe_key,
       trigger_source, triggered_by_user_id, triggered_by_name,
       schedule_id, schedule_name, payload_json, summary_json, error_message,
       progress_completed, progress_total, queued_at, started_at, finished_at,
       created_at, updated_at
FROM job_runs
WHERE id = ?;

-- name: ListAllJobRuns :many
SELECT id, job_type, status, target_type, target_id, target_name, dedupe_key,
       trigger_source, triggered_by_user_id, triggered_by_name,
       schedule_id, schedule_name, payload_json, summary_json, error_message,
       progress_completed, progress_total, queued_at, started_at, finished_at,
       created_at, updated_at
FROM job_runs
ORDER BY created_at DESC, id DESC;

-- name: ListJobRunsByStatus :many
SELECT id, job_type, status, target_type, target_id, target_name, dedupe_key,
       trigger_source, triggered_by_user_id, triggered_by_name,
       schedule_id, schedule_name, payload_json, summary_json, error_message,
       progress_completed, progress_total, queued_at, started_at, finished_at,
       created_at, updated_at
FROM job_runs
WHERE status = ?
ORDER BY created_at ASC, id ASC;

-- name: CountActiveJobRunsByDedupeKey :one
SELECT COUNT(*)
FROM job_runs
WHERE dedupe_key = ? AND status IN ('queued', 'running');

-- name: MarkJobRunRunning :one
UPDATE job_runs
SET status = 'running', started_at = ?, updated_at = ?
WHERE id = ? AND status = 'queued'
RETURNING id, job_type, status, target_type, target_id, target_name, dedupe_key,
          trigger_source, triggered_by_user_id, triggered_by_name,
          schedule_id, schedule_name, payload_json, summary_json, error_message,
          progress_completed, progress_total, queued_at, started_at, finished_at,
          created_at, updated_at;

-- name: UpdateJobRunProgress :one
UPDATE job_runs
SET progress_completed = ?, progress_total = ?, updated_at = ?
WHERE id = ?
RETURNING id, job_type, status, target_type, target_id, target_name, dedupe_key,
          trigger_source, triggered_by_user_id, triggered_by_name,
          schedule_id, schedule_name, payload_json, summary_json, error_message,
          progress_completed, progress_total, queued_at, started_at, finished_at,
          created_at, updated_at;

-- name: CompleteJobRun :one
UPDATE job_runs
SET status = ?, summary_json = ?, error_message = ?, finished_at = ?, updated_at = ?
WHERE id = ?
RETURNING id, job_type, status, target_type, target_id, target_name, dedupe_key,
          trigger_source, triggered_by_user_id, triggered_by_name,
          schedule_id, schedule_name, payload_json, summary_json, error_message,
          progress_completed, progress_total, queued_at, started_at, finished_at,
          created_at, updated_at;

-- name: InsertJobLog :one
INSERT INTO job_logs (run_id, level, message, fields_json, created_at)
VALUES (?, ?, ?, ?, ?)
RETURNING id, run_id, level, message, fields_json, created_at;

-- name: ListJobLogsByRunID :many
SELECT id, run_id, level, message, fields_json, created_at
FROM job_logs
WHERE run_id = ? AND id > ?
ORDER BY id ASC;

-- name: CreateJobSchedule :one
INSERT INTO job_schedules (
    id, name, job_type, target_key, cron_expr, payload_json, enabled,
    last_run_at, next_run_at, created_at, updated_at
)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING id, name, job_type, target_key, cron_expr, payload_json, enabled,
          last_run_at, next_run_at, created_at, updated_at;

-- name: GetJobScheduleByID :one
SELECT id, name, job_type, target_key, cron_expr, payload_json, enabled,
       last_run_at, next_run_at, created_at, updated_at
FROM job_schedules
WHERE id = ?;

-- name: ListAllJobSchedules :many
SELECT id, name, job_type, target_key, cron_expr, payload_json, enabled,
       last_run_at, next_run_at, created_at, updated_at
FROM job_schedules
ORDER BY LOWER(name) ASC, id ASC;

-- name: ListDueJobSchedules :many
SELECT id, name, job_type, target_key, cron_expr, payload_json, enabled,
       last_run_at, next_run_at, created_at, updated_at
FROM job_schedules
WHERE enabled = 1 AND next_run_at IS NOT NULL AND next_run_at <= ?
ORDER BY next_run_at ASC, id ASC;

-- name: UpdateJobSchedule :one
UPDATE job_schedules
SET name = ?, job_type = ?, target_key = ?, cron_expr = ?, payload_json = ?,
    enabled = ?, next_run_at = ?, updated_at = ?
WHERE id = ?
RETURNING id, name, job_type, target_key, cron_expr, payload_json, enabled,
          last_run_at, next_run_at, created_at, updated_at;

-- name: UpdateJobScheduleRunTimes :one
UPDATE job_schedules
SET last_run_at = ?, next_run_at = ?, updated_at = ?
WHERE id = ?
RETURNING id, name, job_type, target_key, cron_expr, payload_json, enabled,
          last_run_at, next_run_at, created_at, updated_at;

-- name: DeleteJobSchedule :execrows
DELETE FROM job_schedules
WHERE id = ?;
