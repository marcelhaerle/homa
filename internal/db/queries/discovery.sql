-- name: CreateScanProfile :one
INSERT INTO scan_profiles (
    id,
    name,
    description,
    provider_type,
    subnet_ids_json,
    cidrs_json,
    ports_json,
    icmp_ping,
    concurrency,
    timeout_ms,
    cron_expr,
    enabled,
    schedule_id,
    last_run_id,
    last_run_status,
    last_run_at,
    created_at,
    updated_at
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?
) RETURNING *;

-- name: GetScanProfileByID :one
SELECT * FROM scan_profiles
WHERE id = ?
LIMIT 1;

-- name: ListAllScanProfiles :many
SELECT * FROM scan_profiles
ORDER BY LOWER(name) ASC, created_at ASC;

-- name: UpdateScanProfile :one
UPDATE scan_profiles
SET name = ?,
    description = ?,
    provider_type = ?,
    subnet_ids_json = ?,
    cidrs_json = ?,
    ports_json = ?,
    icmp_ping = ?,
    concurrency = ?,
    timeout_ms = ?,
    cron_expr = ?,
    enabled = ?,
    schedule_id = ?,
    updated_at = ?
WHERE id = ?
RETURNING *;

-- name: UpdateScanProfileLastRun :one
UPDATE scan_profiles
SET last_run_id = ?,
    last_run_status = ?,
    last_run_at = ?,
    updated_at = ?
WHERE id = ?
RETURNING *;

-- name: DeleteScanProfile :execrows
DELETE FROM scan_profiles
WHERE id = ?;

-- name: CreateScanRun :one
INSERT INTO scan_runs (
    id,
    profile_id,
    profile_name,
    provider_type,
    job_run_id,
    status,
    trigger_source,
    triggered_by_name,
    discovery_mode,
    discovery_mode_reason,
    targets_json,
    ports_json,
    hosts_total,
    hosts_checked,
    live_hosts,
    ports_total,
    ports_checked,
    open_ports,
    findings_count,
    error_message,
    started_at,
    finished_at,
    created_at,
    updated_at
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?
) RETURNING *;

-- name: GetScanRunByID :one
SELECT * FROM scan_runs
WHERE id = ?
LIMIT 1;

-- name: GetScanRunByJobRunID :one
SELECT * FROM scan_runs
WHERE job_run_id = ?
LIMIT 1;

-- name: ListAllScanRuns :many
SELECT * FROM scan_runs
ORDER BY created_at DESC, id DESC;

-- name: ListScanRunsByProfileID :many
SELECT * FROM scan_runs
WHERE profile_id = ?
ORDER BY created_at DESC, id DESC;

-- name: ListScanRunsByStatus :many
SELECT * FROM scan_runs
WHERE status = ?
ORDER BY created_at ASC;

-- name: UpdateScanRunProgress :one
UPDATE scan_runs
SET status = ?,
    discovery_mode = ?,
    discovery_mode_reason = ?,
    targets_json = ?,
    ports_json = ?,
    hosts_total = ?,
    hosts_checked = ?,
    live_hosts = ?,
    ports_total = ?,
    ports_checked = ?,
    open_ports = ?,
    findings_count = ?,
    started_at = COALESCE(started_at, ?),
    updated_at = ?
WHERE id = ?
RETURNING *;

-- name: CompleteScanRun :one
UPDATE scan_runs
SET status = ?,
    discovery_mode = ?,
    discovery_mode_reason = ?,
    hosts_total = ?,
    hosts_checked = ?,
    live_hosts = ?,
    ports_total = ?,
    ports_checked = ?,
    open_ports = ?,
    findings_count = ?,
    error_message = ?,
    finished_at = ?,
    updated_at = ?
WHERE id = ?
RETURNING *;

-- name: InsertScanFinding :one
INSERT INTO scan_findings (
    id,
    scan_run_id,
    profile_id,
    provider_type,
    subnet_id,
    ip_address,
    mac_address,
    hostnames_json,
    reverse_dns,
    mdns_hostname,
    discovery_method,
    rtt_ms,
    open_ports_json,
    tls_sans_json,
    primary_app,
    fingerprint_summary,
    discovered_at,
    created_at
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?
) RETURNING *;

-- name: ListScanFindingsByRunID :many
SELECT * FROM scan_findings
WHERE scan_run_id = ?
ORDER BY ip_address ASC, id ASC;

-- name: CreateDiscoveryInboxItem :one
INSERT INTO discovery_inbox_items (
    id,
    dedupe_key,
    item_type,
    status,
    provider_type,
    profile_id,
    last_scan_run_id,
    subnet_id,
    ip_address,
    mac_address,
    hostname,
    hostnames_json,
    port,
    protocol,
    url,
    app_type,
    app_name,
    tls_sans_json,
    open_ports_json,
    fingerprint_summary,
    matched_node_id,
    matched_ip_allocation_id,
    resolved_node_id,
    resolved_ip_allocation_id,
    resolved_service_id,
    resolution_note,
    seen_count,
    first_seen_at,
    last_seen_at,
    resolved_at,
    created_at,
    updated_at
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?
) RETURNING *;

-- name: GetDiscoveryInboxItemByID :one
SELECT * FROM discovery_inbox_items
WHERE id = ?
LIMIT 1;

-- name: GetDiscoveryInboxItemByDedupeKey :one
SELECT * FROM discovery_inbox_items
WHERE dedupe_key = ?
LIMIT 1;

-- name: FindHostInboxItemByIP :one
SELECT * FROM discovery_inbox_items
WHERE item_type = 'host' AND ip_address = ?
ORDER BY updated_at DESC
LIMIT 1;

-- name: ListAllDiscoveryInboxItems :many
SELECT * FROM discovery_inbox_items
ORDER BY last_seen_at DESC, id DESC;

-- name: UpdateDiscoveryInboxItemObservation :one
UPDATE discovery_inbox_items
SET dedupe_key = ?,
    status = ?,
    provider_type = ?,
    profile_id = ?,
    last_scan_run_id = ?,
    subnet_id = ?,
    ip_address = ?,
    mac_address = ?,
    hostname = ?,
    hostnames_json = ?,
    port = ?,
    protocol = ?,
    url = ?,
    app_type = ?,
    app_name = ?,
    tls_sans_json = ?,
    open_ports_json = ?,
    fingerprint_summary = ?,
    matched_node_id = ?,
    matched_ip_allocation_id = ?,
    seen_count = ?,
    last_seen_at = ?,
    updated_at = ?
WHERE id = ?
RETURNING *;

-- name: UpdateDiscoveryInboxItemResolution :one
UPDATE discovery_inbox_items
SET status = ?,
    resolved_node_id = ?,
    resolved_ip_allocation_id = ?,
    resolved_service_id = ?,
    resolution_note = ?,
    resolved_at = ?,
    updated_at = ?
WHERE id = ?
RETURNING *;
