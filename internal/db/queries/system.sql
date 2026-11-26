-- name: GetSystemMeta :one
SELECT key, value, updated_at
FROM system_meta
WHERE key = ?;

-- name: Ping :one
SELECT 1;
