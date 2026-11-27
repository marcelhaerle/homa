-- +goose Up
CREATE TABLE services (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    node_id TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    ip_allocation_id TEXT REFERENCES ip_allocations(id) ON DELETE SET NULL,
    port INTEGER,
    protocol TEXT NOT NULL DEFAULT 'tcp',
    url TEXT NOT NULL DEFAULT '',
    app_type TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'active',
    notes TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE INDEX idx_services_name ON services(name);
CREATE INDEX idx_services_node_id ON services(node_id);
CREATE INDEX idx_services_ip_allocation_id ON services(ip_allocation_id);
CREATE INDEX idx_services_port ON services(port);
CREATE INDEX idx_services_protocol ON services(protocol);
CREATE INDEX idx_services_app_type ON services(app_type);
CREATE INDEX idx_services_status ON services(status);

-- +goose Down
DROP TABLE IF EXISTS services;
