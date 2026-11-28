-- +goose Up
CREATE TABLE automation_targets (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL UNIQUE,
    provider_type TEXT NOT NULL,
    config_json TEXT NOT NULL DEFAULT '{}',
    enabled INTEGER NOT NULL DEFAULT 1,
    auto_sync INTEGER NOT NULL DEFAULT 0,
    last_test_status TEXT NOT NULL DEFAULT 'untested',
    last_test_message TEXT NOT NULL DEFAULT '',
    last_tested_at TEXT,
    last_sync_status TEXT NOT NULL DEFAULT 'never',
    last_synced_at TEXT,
    notes TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE INDEX idx_automation_targets_provider_type ON automation_targets(provider_type);
CREATE INDEX idx_automation_targets_enabled ON automation_targets(enabled);
CREATE INDEX idx_automation_targets_auto_sync ON automation_targets(auto_sync);

CREATE TABLE target_secrets (
    target_id TEXT NOT NULL REFERENCES automation_targets(id) ON DELETE CASCADE,
    secret_key TEXT NOT NULL,
    ciphertext TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    PRIMARY KEY (target_id, secret_key)
);

CREATE INDEX idx_target_secrets_target_id ON target_secrets(target_id);

-- +goose Down
DROP TABLE IF EXISTS target_secrets;
DROP TABLE IF EXISTS automation_targets;
