-- +goose Up
ALTER TABLE checks ADD COLUMN reminder_interval_seconds INTEGER NOT NULL DEFAULT 0;
ALTER TABLE checks ADD COLUMN last_alerted_at TEXT;

-- +goose Down
ALTER TABLE checks DROP COLUMN last_alerted_at;
ALTER TABLE checks DROP COLUMN reminder_interval_seconds;
