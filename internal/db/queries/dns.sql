-- name: CreateDNSZone :one
INSERT INTO dns_zones (id, name, default_ttl, target_id, notes, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?)
RETURNING id, name, default_ttl, target_id, notes, created_at, updated_at;

-- name: GetDNSZoneByID :one
SELECT id, name, default_ttl, target_id, notes, created_at, updated_at
FROM dns_zones
WHERE id = ?;

-- name: ListAllDNSZones :many
SELECT id, name, default_ttl, target_id, notes, created_at, updated_at
FROM dns_zones
ORDER BY LOWER(name) ASC, id ASC;

-- name: UpdateDNSZone :one
UPDATE dns_zones
SET name = ?, default_ttl = ?, target_id = ?, notes = ?, updated_at = ?
WHERE id = ?
RETURNING id, name, default_ttl, target_id, notes, created_at, updated_at;

-- name: DeleteDNSZone :execrows
DELETE FROM dns_zones
WHERE id = ?;

-- name: CreateDNSRecord :one
INSERT INTO dns_records (
    id, zone_id, record_type, name, value, ip_allocation_id, service_id,
    last_resolved_value, ttl, managed, notes, created_at, updated_at
)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING id, zone_id, record_type, name, value, ip_allocation_id, service_id,
          last_resolved_value, ttl, managed, notes, created_at, updated_at;

-- name: GetDNSRecordByID :one
SELECT id, zone_id, record_type, name, value, ip_allocation_id, service_id,
       last_resolved_value, ttl, managed, notes, created_at, updated_at
FROM dns_records
WHERE id = ?;

-- name: ListAllDNSRecords :many
SELECT id, zone_id, record_type, name, value, ip_allocation_id, service_id,
       last_resolved_value, ttl, managed, notes, created_at, updated_at
FROM dns_records
ORDER BY LOWER(name) ASC, record_type ASC, id ASC;

-- name: ListDNSRecordsByZone :many
SELECT id, zone_id, record_type, name, value, ip_allocation_id, service_id,
       last_resolved_value, ttl, managed, notes, created_at, updated_at
FROM dns_records
WHERE zone_id = ?
ORDER BY LOWER(name) ASC, record_type ASC, id ASC;

-- name: ListDNSRecordsByIPAllocation :many
SELECT id, zone_id, record_type, name, value, ip_allocation_id, service_id,
       last_resolved_value, ttl, managed, notes, created_at, updated_at
FROM dns_records
WHERE ip_allocation_id = ?
ORDER BY LOWER(name) ASC, record_type ASC, id ASC;

-- name: ListDNSRecordsByService :many
SELECT id, zone_id, record_type, name, value, ip_allocation_id, service_id,
       last_resolved_value, ttl, managed, notes, created_at, updated_at
FROM dns_records
WHERE service_id = ?
ORDER BY LOWER(name) ASC, record_type ASC, id ASC;

-- name: UpdateDNSRecord :one
UPDATE dns_records
SET zone_id = ?, record_type = ?, name = ?, value = ?, ip_allocation_id = ?, service_id = ?,
    last_resolved_value = ?, ttl = ?, managed = ?, notes = ?, updated_at = ?
WHERE id = ?
RETURNING id, zone_id, record_type, name, value, ip_allocation_id, service_id,
          last_resolved_value, ttl, managed, notes, created_at, updated_at;

-- name: DeleteDNSRecord :execrows
DELETE FROM dns_records
WHERE id = ?;
