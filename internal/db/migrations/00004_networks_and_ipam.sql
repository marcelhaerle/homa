-- +goose Up
CREATE TABLE subnets (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    vlan_id INTEGER,
    cidr TEXT NOT NULL,
    ip_version INTEGER NOT NULL,
    gateway TEXT NOT NULL DEFAULT '',
    dhcp_start TEXT NOT NULL DEFAULT '',
    dhcp_end TEXT NOT NULL DEFAULT '',
    description TEXT NOT NULL DEFAULT '',
    notes TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE INDEX idx_subnets_name ON subnets(name);
CREATE INDEX idx_subnets_vlan_id ON subnets(vlan_id);
CREATE INDEX idx_subnets_ip_version ON subnets(ip_version);
CREATE INDEX idx_subnets_cidr ON subnets(cidr);

CREATE TABLE ip_allocations (
    id TEXT PRIMARY KEY,
    subnet_id TEXT NOT NULL REFERENCES subnets(id) ON DELETE CASCADE,
    address TEXT NOT NULL,
    address_sort TEXT NOT NULL,
    mac_address TEXT NOT NULL DEFAULT '',
    allocation_type TEXT NOT NULL DEFAULT 'static',
    status TEXT NOT NULL DEFAULT 'active',
    node_id TEXT REFERENCES nodes(id) ON DELETE SET NULL,
    notes TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    UNIQUE (subnet_id, address)
);

CREATE INDEX idx_ip_allocations_subnet_id ON ip_allocations(subnet_id);
CREATE INDEX idx_ip_allocations_node_id ON ip_allocations(node_id);
CREATE INDEX idx_ip_allocations_address ON ip_allocations(address);
CREATE INDEX idx_ip_allocations_address_sort ON ip_allocations(address_sort);
CREATE INDEX idx_ip_allocations_mac_address ON ip_allocations(mac_address);
CREATE INDEX idx_ip_allocations_status ON ip_allocations(status);
CREATE INDEX idx_ip_allocations_allocation_type ON ip_allocations(allocation_type);

-- +goose Down
DROP TABLE IF EXISTS ip_allocations;
DROP TABLE IF EXISTS subnets;
