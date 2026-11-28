-- +goose Up
CREATE TABLE job_schedules (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL UNIQUE,
    job_type TEXT NOT NULL,
    target_key TEXT NOT NULL,
    cron_expr TEXT NOT NULL,
    payload_json TEXT NOT NULL DEFAULT '{}',
    enabled INTEGER NOT NULL DEFAULT 1,
    last_run_at TEXT,
    next_run_at TEXT,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE INDEX idx_job_schedules_enabled_next_run ON job_schedules(enabled, next_run_at);
CREATE INDEX idx_job_schedules_target_key ON job_schedules(target_key);

CREATE TABLE job_runs (
    id TEXT PRIMARY KEY,
    job_type TEXT NOT NULL,
    status TEXT NOT NULL,
    target_type TEXT NOT NULL DEFAULT '',
    target_id TEXT,
    target_name TEXT NOT NULL DEFAULT '',
    dedupe_key TEXT NOT NULL DEFAULT '',
    trigger_source TEXT NOT NULL,
    triggered_by_user_id TEXT,
    triggered_by_name TEXT NOT NULL DEFAULT '',
    schedule_id TEXT REFERENCES job_schedules(id) ON DELETE SET NULL,
    schedule_name TEXT NOT NULL DEFAULT '',
    payload_json TEXT NOT NULL DEFAULT '{}',
    summary_json TEXT NOT NULL DEFAULT '{}',
    error_message TEXT NOT NULL DEFAULT '',
    progress_completed INTEGER NOT NULL DEFAULT 0,
    progress_total INTEGER NOT NULL DEFAULT 0,
    queued_at TEXT NOT NULL,
    started_at TEXT,
    finished_at TEXT,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE INDEX idx_job_runs_status ON job_runs(status);
CREATE INDEX idx_job_runs_job_type ON job_runs(job_type);
CREATE INDEX idx_job_runs_dedupe_status ON job_runs(dedupe_key, status);
CREATE INDEX idx_job_runs_created_at ON job_runs(created_at DESC);

CREATE TABLE job_logs (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    run_id TEXT NOT NULL REFERENCES job_runs(id) ON DELETE CASCADE,
    level TEXT NOT NULL,
    message TEXT NOT NULL,
    fields_json TEXT NOT NULL DEFAULT '{}',
    created_at TEXT NOT NULL
);

CREATE INDEX idx_job_logs_run_id_id ON job_logs(run_id, id);

-- +goose Down
DROP TABLE IF EXISTS job_logs;
DROP TABLE IF EXISTS job_runs;
DROP TABLE IF EXISTS job_schedules;
