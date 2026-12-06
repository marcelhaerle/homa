-- +goose Up
ALTER TABLE checks ADD COLUMN verify_tls INTEGER NOT NULL DEFAULT 1;

-- +goose Down
ALTER TABLE checks DROP COLUMN verify_tls;
