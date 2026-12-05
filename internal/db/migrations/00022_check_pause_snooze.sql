-- +goose Up
ALTER TABLE checks ADD COLUMN snooze_until TEXT;
ALTER TABLE checks ADD COLUMN paused_since TEXT;
ALTER TABLE checks ADD COLUMN entity_type TEXT NOT NULL DEFAULT '';
ALTER TABLE checks ADD COLUMN entity_id TEXT NOT NULL DEFAULT '';
CREATE INDEX idx_checks_entity ON checks(entity_type, entity_id);

-- +goose Down
DROP INDEX IF EXISTS idx_checks_entity;
ALTER TABLE checks DROP COLUMN entity_id;
ALTER TABLE checks DROP COLUMN entity_type;
ALTER TABLE checks DROP COLUMN paused_since;
ALTER TABLE checks DROP COLUMN snooze_until;
