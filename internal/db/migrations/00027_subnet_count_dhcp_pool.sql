-- +goose Up
ALTER TABLE subnets ADD COLUMN count_dhcp_pool INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE subnets DROP COLUMN count_dhcp_pool;
