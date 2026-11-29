-- +goose Up
ALTER TABLE nodes ADD COLUMN online INTEGER;
ALTER TABLE nodes ADD COLUMN last_seen_at TEXT;

ALTER TABLE ip_allocations ADD COLUMN online INTEGER;
ALTER TABLE ip_allocations ADD COLUMN last_seen_at TEXT;

ALTER TABLE services ADD COLUMN online INTEGER;
ALTER TABLE services ADD COLUMN last_seen_at TEXT;

CREATE TABLE discovery_inbox_items (
    id TEXT PRIMARY KEY,
    dedupe_key TEXT NOT NULL UNIQUE,
    item_type TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending',
    provider_type TEXT NOT NULL DEFAULT 'pure_go_active',
    profile_id TEXT REFERENCES scan_profiles(id) ON DELETE SET NULL,
    last_scan_run_id TEXT REFERENCES scan_runs(id) ON DELETE SET NULL,
    subnet_id TEXT REFERENCES subnets(id) ON DELETE SET NULL,
    ip_address TEXT NOT NULL,
    mac_address TEXT NOT NULL DEFAULT '',
    hostname TEXT NOT NULL DEFAULT '',
    hostnames_json TEXT NOT NULL DEFAULT '[]',
    port INTEGER,
    protocol TEXT NOT NULL DEFAULT '',
    url TEXT NOT NULL DEFAULT '',
    app_type TEXT NOT NULL DEFAULT '',
    app_name TEXT NOT NULL DEFAULT '',
    tls_sans_json TEXT NOT NULL DEFAULT '[]',
    open_ports_json TEXT NOT NULL DEFAULT '[]',
    fingerprint_summary TEXT NOT NULL DEFAULT '',
    matched_node_id TEXT REFERENCES nodes(id) ON DELETE SET NULL,
    matched_ip_allocation_id TEXT REFERENCES ip_allocations(id) ON DELETE SET NULL,
    resolved_node_id TEXT REFERENCES nodes(id) ON DELETE SET NULL,
    resolved_ip_allocation_id TEXT REFERENCES ip_allocations(id) ON DELETE SET NULL,
    resolved_service_id TEXT REFERENCES services(id) ON DELETE SET NULL,
    resolution_note TEXT NOT NULL DEFAULT '',
    seen_count INTEGER NOT NULL DEFAULT 1,
    first_seen_at TEXT NOT NULL,
    last_seen_at TEXT NOT NULL,
    resolved_at TEXT,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE INDEX idx_discovery_inbox_status_last_seen ON discovery_inbox_items(status, last_seen_at DESC);
CREATE INDEX idx_discovery_inbox_ip_type ON discovery_inbox_items(ip_address, item_type);
CREATE INDEX idx_discovery_inbox_mac ON discovery_inbox_items(mac_address);

-- +goose Down
DROP TABLE IF EXISTS discovery_inbox_items;
