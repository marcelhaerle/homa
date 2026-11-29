-- +goose Up
CREATE TABLE scan_profiles (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL UNIQUE,
    description TEXT NOT NULL DEFAULT '',
    provider_type TEXT NOT NULL DEFAULT 'pure_go_active',
    subnet_ids_json TEXT NOT NULL DEFAULT '[]',
    cidrs_json TEXT NOT NULL DEFAULT '[]',
    ports_json TEXT NOT NULL DEFAULT '[]',
    concurrency INTEGER NOT NULL DEFAULT 64,
    timeout_ms INTEGER NOT NULL DEFAULT 1500,
    cron_expr TEXT NOT NULL DEFAULT '',
    enabled INTEGER NOT NULL DEFAULT 1,
    schedule_id TEXT REFERENCES job_schedules(id) ON DELETE SET NULL,
    last_run_id TEXT,
    last_run_status TEXT NOT NULL DEFAULT 'never',
    last_run_at TEXT,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE INDEX idx_scan_profiles_enabled ON scan_profiles(enabled);
CREATE INDEX idx_scan_profiles_provider_type ON scan_profiles(provider_type);

CREATE TABLE scan_runs (
    id TEXT PRIMARY KEY,
    profile_id TEXT NOT NULL REFERENCES scan_profiles(id) ON DELETE CASCADE,
    profile_name TEXT NOT NULL,
    provider_type TEXT NOT NULL,
    job_run_id TEXT REFERENCES job_runs(id) ON DELETE SET NULL,
    status TEXT NOT NULL,
    trigger_source TEXT NOT NULL DEFAULT 'manual',
    triggered_by_name TEXT NOT NULL DEFAULT '',
    discovery_mode TEXT NOT NULL DEFAULT '',
    discovery_mode_reason TEXT NOT NULL DEFAULT '',
    targets_json TEXT NOT NULL DEFAULT '[]',
    ports_json TEXT NOT NULL DEFAULT '[]',
    hosts_total INTEGER NOT NULL DEFAULT 0,
    hosts_checked INTEGER NOT NULL DEFAULT 0,
    live_hosts INTEGER NOT NULL DEFAULT 0,
    ports_total INTEGER NOT NULL DEFAULT 0,
    ports_checked INTEGER NOT NULL DEFAULT 0,
    open_ports INTEGER NOT NULL DEFAULT 0,
    findings_count INTEGER NOT NULL DEFAULT 0,
    error_message TEXT NOT NULL DEFAULT '',
    started_at TEXT,
    finished_at TEXT,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE INDEX idx_scan_runs_profile_created ON scan_runs(profile_id, created_at DESC);
CREATE INDEX idx_scan_runs_status ON scan_runs(status);
CREATE INDEX idx_scan_runs_job_run_id ON scan_runs(job_run_id);

CREATE TABLE scan_findings (
    id TEXT PRIMARY KEY,
    scan_run_id TEXT NOT NULL REFERENCES scan_runs(id) ON DELETE CASCADE,
    profile_id TEXT NOT NULL REFERENCES scan_profiles(id) ON DELETE CASCADE,
    provider_type TEXT NOT NULL,
    subnet_id TEXT,
    ip_address TEXT NOT NULL,
    mac_address TEXT NOT NULL DEFAULT '',
    hostnames_json TEXT NOT NULL DEFAULT '[]',
    reverse_dns TEXT NOT NULL DEFAULT '',
    mdns_hostname TEXT NOT NULL DEFAULT '',
    discovery_method TEXT NOT NULL DEFAULT '',
    rtt_ms INTEGER,
    open_ports_json TEXT NOT NULL DEFAULT '[]',
    tls_sans_json TEXT NOT NULL DEFAULT '[]',
    primary_app TEXT NOT NULL DEFAULT '',
    fingerprint_summary TEXT NOT NULL DEFAULT '',
    discovered_at TEXT NOT NULL,
    created_at TEXT NOT NULL
);

CREATE INDEX idx_scan_findings_run_id ON scan_findings(scan_run_id);
CREATE INDEX idx_scan_findings_profile_ip ON scan_findings(profile_id, ip_address);

-- +goose Down
DROP TABLE IF EXISTS scan_findings;
DROP TABLE IF EXISTS scan_runs;
DROP TABLE IF EXISTS scan_profiles;
