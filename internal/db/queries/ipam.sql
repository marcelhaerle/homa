-- name: CreateSubnet :one
INSERT INTO subnets (
    id,
    name,
    vlan_id,
    cidr,
    ip_version,
    gateway,
    dhcp_start,
    dhcp_end,
    count_dhcp_pool,
    description,
    notes,
    created_at,
    updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: GetSubnetByID :one
SELECT *
FROM subnets
WHERE id = ?;

-- name: ListAllSubnets :many
SELECT *
FROM subnets
ORDER BY LOWER(name) ASC, id ASC;

-- name: UpdateSubnet :one
UPDATE subnets
SET name = ?,
    vlan_id = ?,
    cidr = ?,
    ip_version = ?,
    gateway = ?,
    dhcp_start = ?,
    dhcp_end = ?,
    count_dhcp_pool = ?,
    description = ?,
    notes = ?,
    updated_at = ?
WHERE id = ?
RETURNING *;

-- name: DeleteSubnet :execrows
DELETE FROM subnets
WHERE id = ?;

-- name: CreateIPAllocation :one
INSERT INTO ip_allocations (
    id,
    subnet_id,
    address,
    address_sort,
    mac_address,
    allocation_type,
    status,
    node_id,
    notes,
    created_at,
    updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: GetIPAllocationByID :one
SELECT *
FROM ip_allocations
WHERE id = ?;

-- name: ListIPAllocationsBySubnet :many
SELECT *
FROM ip_allocations
WHERE subnet_id = ?
ORDER BY address_sort ASC, id ASC;

-- name: ListIPAllocationsByNode :many
SELECT *
FROM ip_allocations
WHERE node_id = ?
ORDER BY address_sort ASC, id ASC;

-- name: ListAllIPAllocations :many
SELECT *
FROM ip_allocations
ORDER BY address_sort ASC, id ASC;

-- name: UpdateIPAllocation :one
UPDATE ip_allocations
SET address = ?,
    address_sort = ?,
    mac_address = ?,
    allocation_type = ?,
    status = ?,
    node_id = ?,
    notes = ?,
    updated_at = ?
WHERE id = ?
RETURNING *;

-- name: UpdateIPAllocationTelemetry :exec
UPDATE ip_allocations
SET online = ?,
    last_seen_at = COALESCE(?, last_seen_at)
WHERE id = ?;

-- name: DeleteIPAllocation :execrows
DELETE FROM ip_allocations
WHERE id = ?;
