-- name: CountUsers :one
SELECT COUNT(*) FROM users;

-- name: InsertBootstrapLock :exec
INSERT INTO system_meta (key, value, updated_at)
VALUES ('bootstrap_completed', 'true', ?);

-- name: CreateUser :one
INSERT INTO users (
    id,
    email,
    display_name,
    password_hash,
    role,
    auth_source,
    external_subject,
    created_at,
    updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: GetUserByEmail :one
SELECT *
FROM users
WHERE email = ?;

-- name: CreateSession :one
INSERT INTO sessions (
    id,
    user_id,
    token_hash,
    ip_address,
    user_agent,
    expires_at,
    last_seen_at,
    created_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: GetSessionWithUserByTokenHash :one
SELECT
    s.id AS session_id,
    s.user_id AS session_user_id,
    s.expires_at AS session_expires_at,
    s.last_seen_at AS session_last_seen_at,
    s.created_at AS session_created_at,
    u.id AS user_id,
    u.email AS user_email,
    u.display_name AS user_display_name,
    u.role AS user_role,
    u.auth_source AS user_auth_source,
    u.created_at AS user_created_at,
    u.updated_at AS user_updated_at
FROM sessions s
JOIN users u ON u.id = s.user_id
WHERE s.token_hash = ?;

-- name: TouchSession :exec
UPDATE sessions
SET last_seen_at = ?
WHERE id = ?;

-- name: DeleteSessionByTokenHash :exec
DELETE FROM sessions
WHERE token_hash = ?;

-- name: DeleteSessionByID :exec
DELETE FROM sessions
WHERE id = ?;

-- name: CreateAPIToken :one
INSERT INTO api_tokens (
    id,
    user_id,
    name,
    token_prefix,
    token_hash,
    scopes,
    last_used_at,
    last_used_ip,
    expires_at,
    revoked_at,
    created_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: ListAPITokensByUserID :many
SELECT *
FROM api_tokens
WHERE user_id = ?
ORDER BY created_at DESC, id DESC;

-- name: GetAPITokenByIDForUser :one
SELECT *
FROM api_tokens
WHERE id = ? AND user_id = ?;

-- name: GetAPITokenWithUserByHash :one
SELECT
    t.id AS token_id,
    t.user_id AS token_user_id,
    t.name AS token_name,
    t.token_prefix AS token_prefix,
    t.scopes AS token_scopes,
    t.last_used_at AS token_last_used_at,
    t.last_used_ip AS token_last_used_ip,
    t.expires_at AS token_expires_at,
    t.revoked_at AS token_revoked_at,
    t.created_at AS token_created_at,
    u.id AS user_id,
    u.email AS user_email,
    u.display_name AS user_display_name,
    u.role AS user_role,
    u.auth_source AS user_auth_source,
    u.created_at AS user_created_at,
    u.updated_at AS user_updated_at
FROM api_tokens t
JOIN users u ON u.id = t.user_id
WHERE t.token_hash = ?;

-- name: TouchAPITokenUsage :exec
UPDATE api_tokens
SET last_used_at = ?, last_used_ip = ?
WHERE id = ?;

-- name: RevokeAPIToken :execrows
UPDATE api_tokens
SET revoked_at = ?
WHERE id = ? AND user_id = ? AND revoked_at IS NULL;
