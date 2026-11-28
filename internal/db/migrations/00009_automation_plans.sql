-- +goose Up
CREATE TABLE automation_plans (
    id TEXT PRIMARY KEY,
    target_id TEXT NOT NULL REFERENCES automation_targets(id) ON DELETE CASCADE,
    provider_type TEXT NOT NULL,
    status TEXT NOT NULL,
    trigger_source TEXT NOT NULL DEFAULT 'manual',
    plan_job_run_id TEXT REFERENCES job_runs(id) ON DELETE SET NULL,
    apply_job_run_id TEXT REFERENCES job_runs(id) ON DELETE SET NULL,
    desired_checksum TEXT NOT NULL,
    remote_checksum TEXT NOT NULL,
    has_changes INTEGER NOT NULL DEFAULT 0,
    has_drift INTEGER NOT NULL DEFAULT 0,
    creates_count INTEGER NOT NULL DEFAULT 0,
    updates_count INTEGER NOT NULL DEFAULT 0,
    deletes_count INTEGER NOT NULL DEFAULT 0,
    no_ops_count INTEGER NOT NULL DEFAULT 0,
    drifts_count INTEGER NOT NULL DEFAULT 0,
    unmanaged_count INTEGER NOT NULL DEFAULT 0,
    plan_json TEXT NOT NULL,
    desired_snapshot_json TEXT NOT NULL DEFAULT '[]',
    apply_result_json TEXT NOT NULL DEFAULT '',
    stale_reason TEXT NOT NULL DEFAULT '',
    created_by_user_id TEXT,
    created_by_name TEXT NOT NULL DEFAULT '',
    applied_by_user_id TEXT,
    applied_by_name TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    applied_at TEXT,
    updated_at TEXT NOT NULL
);

CREATE INDEX idx_automation_plans_target_created ON automation_plans(target_id, created_at DESC);
CREATE INDEX idx_automation_plans_status ON automation_plans(status);
CREATE INDEX idx_automation_plans_plan_job_run_id ON automation_plans(plan_job_run_id);
CREATE INDEX idx_automation_plans_apply_job_run_id ON automation_plans(apply_job_run_id);

CREATE TABLE automation_target_states (
    target_id TEXT PRIMARY KEY REFERENCES automation_targets(id) ON DELETE CASCADE,
    managed_state_json TEXT NOT NULL DEFAULT '[]',
    desired_checksum TEXT NOT NULL DEFAULT '',
    remote_checksum TEXT NOT NULL DEFAULT '',
    last_plan_id TEXT,
    updated_at TEXT NOT NULL
);

-- +goose Down
DROP TABLE IF EXISTS automation_target_states;
DROP TABLE IF EXISTS automation_plans;
