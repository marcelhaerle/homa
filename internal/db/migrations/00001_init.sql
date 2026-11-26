-- +goose Up
CREATE TABLE system_meta (
    key TEXT PRIMARY KEY,
    value TEXT NOT NULL,
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

INSERT INTO system_meta (key, value) VALUES ('schema_initialized', 'true');

-- +goose Down
DROP TABLE IF EXISTS system_meta;
