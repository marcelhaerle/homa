-- name: CreateService :one
INSERT INTO services (
    id,
    name,
    node_id,
    ip_allocation_id,
    port,
    protocol,
    url,
    app_type,
    status,
    notes,
    created_at,
    updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: GetServiceByID :one
SELECT *
FROM services
WHERE id = ?;

-- name: ListAllServices :many
SELECT *
FROM services
ORDER BY LOWER(name) ASC, id ASC;

-- name: ListServicesByNode :many
SELECT *
FROM services
WHERE node_id = ?
ORDER BY LOWER(name) ASC, id ASC;

-- name: ListServicesByIPAllocation :many
SELECT *
FROM services
WHERE ip_allocation_id = ?
ORDER BY LOWER(name) ASC, id ASC;

-- name: ListDistinctServiceAppTypes :many
SELECT DISTINCT app_type
FROM services
WHERE app_type != ''
ORDER BY LOWER(app_type) ASC;

-- name: UpdateService :one
UPDATE services
SET name = ?,
    node_id = ?,
    ip_allocation_id = ?,
    port = ?,
    protocol = ?,
    url = ?,
    app_type = ?,
    status = ?,
    notes = ?,
    updated_at = ?
WHERE id = ?
RETURNING *;

-- name: UpdateServiceTelemetry :exec
UPDATE services
SET online = ?,
    last_seen_at = COALESCE(?, last_seen_at)
WHERE id = ?;

-- name: DeleteService :execrows
DELETE FROM services
WHERE id = ?;
