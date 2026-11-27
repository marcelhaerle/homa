-- name: CreateReverseProxyRoute :one
INSERT INTO reverse_proxy_routes (
    id, hostname, service_id, upstream_url, target_id, tls_mode,
    custom_directives, enabled, notes, created_at, updated_at
)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING id, hostname, service_id, upstream_url, target_id, tls_mode,
          custom_directives, enabled, notes, created_at, updated_at;

-- name: GetReverseProxyRouteByID :one
SELECT id, hostname, service_id, upstream_url, target_id, tls_mode,
       custom_directives, enabled, notes, created_at, updated_at
FROM reverse_proxy_routes
WHERE id = ?;

-- name: ListAllReverseProxyRoutes :many
SELECT id, hostname, service_id, upstream_url, target_id, tls_mode,
       custom_directives, enabled, notes, created_at, updated_at
FROM reverse_proxy_routes
ORDER BY LOWER(hostname) ASC, id ASC;

-- name: ListReverseProxyRoutesByService :many
SELECT id, hostname, service_id, upstream_url, target_id, tls_mode,
       custom_directives, enabled, notes, created_at, updated_at
FROM reverse_proxy_routes
WHERE service_id = ?
ORDER BY LOWER(hostname) ASC, id ASC;

-- name: UpdateReverseProxyRoute :one
UPDATE reverse_proxy_routes
SET hostname = ?, service_id = ?, upstream_url = ?, target_id = ?, tls_mode = ?,
    custom_directives = ?, enabled = ?, notes = ?, updated_at = ?
WHERE id = ?
RETURNING id, hostname, service_id, upstream_url, target_id, tls_mode,
          custom_directives, enabled, notes, created_at, updated_at;

-- name: DeleteReverseProxyRoute :execrows
DELETE FROM reverse_proxy_routes
WHERE id = ?;
