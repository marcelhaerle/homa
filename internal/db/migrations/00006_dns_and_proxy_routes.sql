-- +goose Up
CREATE TABLE dns_zones (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL UNIQUE,
    default_ttl INTEGER NOT NULL DEFAULT 300,
    target_id TEXT,
    notes TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE INDEX idx_dns_zones_name ON dns_zones(name);
CREATE INDEX idx_dns_zones_target_id ON dns_zones(target_id);

CREATE TABLE dns_records (
    id TEXT PRIMARY KEY,
    zone_id TEXT NOT NULL REFERENCES dns_zones(id) ON DELETE CASCADE,
    record_type TEXT NOT NULL,
    name TEXT NOT NULL,
    value TEXT NOT NULL DEFAULT '',
    ip_allocation_id TEXT REFERENCES ip_allocations(id) ON DELETE SET NULL,
    service_id TEXT REFERENCES services(id) ON DELETE SET NULL,
    last_resolved_value TEXT NOT NULL DEFAULT '',
    ttl INTEGER,
    managed INTEGER NOT NULL DEFAULT 1,
    notes TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE INDEX idx_dns_records_zone_id ON dns_records(zone_id);
CREATE INDEX idx_dns_records_record_type ON dns_records(record_type);
CREATE INDEX idx_dns_records_name ON dns_records(name);
CREATE INDEX idx_dns_records_ip_allocation_id ON dns_records(ip_allocation_id);
CREATE INDEX idx_dns_records_service_id ON dns_records(service_id);
CREATE INDEX idx_dns_records_managed ON dns_records(managed);

CREATE TABLE reverse_proxy_routes (
    id TEXT PRIMARY KEY,
    hostname TEXT NOT NULL,
    service_id TEXT REFERENCES services(id) ON DELETE SET NULL,
    upstream_url TEXT NOT NULL DEFAULT '',
    target_id TEXT,
    tls_mode TEXT NOT NULL DEFAULT 'auto',
    custom_directives TEXT NOT NULL DEFAULT '',
    enabled INTEGER NOT NULL DEFAULT 1,
    notes TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE UNIQUE INDEX idx_reverse_proxy_routes_target_hostname
    ON reverse_proxy_routes(LOWER(COALESCE(target_id, '')), LOWER(hostname));
CREATE INDEX idx_reverse_proxy_routes_hostname ON reverse_proxy_routes(hostname);
CREATE INDEX idx_reverse_proxy_routes_service_id ON reverse_proxy_routes(service_id);
CREATE INDEX idx_reverse_proxy_routes_target_id ON reverse_proxy_routes(target_id);
CREATE INDEX idx_reverse_proxy_routes_tls_mode ON reverse_proxy_routes(tls_mode);
CREATE INDEX idx_reverse_proxy_routes_enabled ON reverse_proxy_routes(enabled);

-- +goose Down
DROP TABLE IF EXISTS reverse_proxy_routes;
DROP TABLE IF EXISTS dns_records;
DROP TABLE IF EXISTS dns_zones;
