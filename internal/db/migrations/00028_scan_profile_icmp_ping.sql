-- +goose Up
ALTER TABLE scan_profiles ADD COLUMN icmp_ping INTEGER NOT NULL DEFAULT 1;

-- +goose Down
ALTER TABLE scan_profiles DROP COLUMN icmp_ping;
