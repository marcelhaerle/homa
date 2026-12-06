-- +goose Up
ALTER TABLE checks ADD COLUMN dns_record_type TEXT NOT NULL DEFAULT '';
ALTER TABLE checks ADD COLUMN dns_resolver TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE checks DROP COLUMN dns_resolver;
ALTER TABLE checks DROP COLUMN dns_record_type;
