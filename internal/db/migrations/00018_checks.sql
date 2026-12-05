-- +goose Up
CREATE TABLE checks (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    type TEXT NOT NULL,
    target TEXT NOT NULL,
    http_method TEXT NOT NULL DEFAULT '',
    interval_seconds INTEGER NOT NULL,
    timeout_seconds INTEGER NOT NULL,
    conditions_json TEXT NOT NULL,
    failure_threshold INTEGER NOT NULL DEFAULT 3,
    success_threshold INTEGER NOT NULL DEFAULT 2,
    enabled INTEGER NOT NULL DEFAULT 1,
    notes TEXT NOT NULL DEFAULT '',
    health TEXT NOT NULL DEFAULT 'unknown',
    consecutive_failures INTEGER NOT NULL DEFAULT 0,
    consecutive_successes INTEGER NOT NULL DEFAULT 0,
    last_run_at TEXT,
    last_state_change_at TEXT,
    last_response_time_ms INTEGER,
    last_passed INTEGER,
    last_error TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE INDEX idx_checks_type ON checks(type);
CREATE INDEX idx_checks_health ON checks(health);

CREATE TABLE check_results (
    id TEXT PRIMARY KEY,
    check_id TEXT NOT NULL REFERENCES checks(id) ON DELETE CASCADE,
    checked_at TEXT NOT NULL,
    passed INTEGER NOT NULL,
    response_time_ms INTEGER NOT NULL,
    status_code INTEGER,
    error_message TEXT NOT NULL DEFAULT '',
    condition_results_json TEXT NOT NULL
);

CREATE INDEX idx_check_results_check_id_checked_at
    ON check_results(check_id, checked_at DESC);

CREATE TABLE check_state_transitions (
    id TEXT PRIMARY KEY,
    check_id TEXT NOT NULL REFERENCES checks(id) ON DELETE CASCADE,
    from_health TEXT NOT NULL,
    to_health TEXT NOT NULL,
    occurred_at TEXT NOT NULL,
    reason TEXT NOT NULL DEFAULT ''
);

CREATE INDEX idx_check_state_transitions_check_id_occurred_at
    ON check_state_transitions(check_id, occurred_at DESC);

CREATE TABLE check_gaps (
    id TEXT PRIMARY KEY,
    check_id TEXT NOT NULL REFERENCES checks(id) ON DELETE CASCADE,
    started_at TEXT NOT NULL,
    ended_at TEXT NOT NULL,
    reason TEXT NOT NULL
);

CREATE INDEX idx_check_gaps_check_id_ended_at
    ON check_gaps(check_id, ended_at DESC);

-- +goose Down
DROP TABLE IF EXISTS check_gaps;
DROP TABLE IF EXISTS check_state_transitions;
DROP TABLE IF EXISTS check_results;
DROP TABLE IF EXISTS checks;
