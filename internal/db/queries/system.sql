-- name: GetSystemMeta :one
SELECT key, value, updated_at
FROM system_meta
WHERE key = ?;

-- name: UpsertSystemMeta :exec
INSERT INTO system_meta (key, value, updated_at)
VALUES (?, ?, ?)
ON CONFLICT(key) DO UPDATE SET
    value = excluded.value,
    updated_at = excluded.updated_at;

-- name: Ping :one
SELECT 1;
