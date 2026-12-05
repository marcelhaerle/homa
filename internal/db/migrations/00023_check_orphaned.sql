-- +goose Up
ALTER TABLE checks ADD COLUMN orphaned INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE checks DROP COLUMN orphaned;
