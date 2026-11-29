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

-- name: GetUserByExternalSubject :one
SELECT *
FROM users
WHERE external_subject = ?;

-- name: UpdateUserExternalIdentity :one
UPDATE users
SET external_subject = COALESCE(external_subject, ?),
    updated_at = ?
WHERE id = ?
RETURNING *;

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

-- name: GetOIDCConfig :one
SELECT *
FROM auth_oidc_config
WHERE id = 1;

-- name: UpsertOIDCConfig :one
INSERT INTO auth_oidc_config (
    id,
    enabled,
    display_name,
    issuer_url,
    client_id,
    client_secret_ciphertext,
    client_secret_updated_at,
    scopes,
    auto_provision,
    default_role,
    updated_at
) VALUES (1, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
    enabled = excluded.enabled,
    display_name = excluded.display_name,
    issuer_url = excluded.issuer_url,
    client_id = excluded.client_id,
    client_secret_ciphertext = excluded.client_secret_ciphertext,
    client_secret_updated_at = excluded.client_secret_updated_at,
    scopes = excluded.scopes,
    auto_provision = excluded.auto_provision,
    default_role = excluded.default_role,
    updated_at = excluded.updated_at
RETURNING *;

-- name: CreateOIDCState :exec
INSERT INTO auth_oidc_states (
    state_hash,
    nonce,
    code_verifier,
    redirect_uri,
    return_to,
    expires_at,
    created_at
) VALUES (?, ?, ?, ?, ?, ?, ?);

-- name: GetOIDCStateByHash :one
SELECT *
FROM auth_oidc_states
WHERE state_hash = ?;

-- name: DeleteOIDCStateByHash :execrows
DELETE FROM auth_oidc_states
WHERE state_hash = ?;

-- name: DeleteExpiredOIDCStates :exec
DELETE FROM auth_oidc_states
WHERE expires_at <= ?;

-- name: GetForwardAuthConfig :one
SELECT *
FROM auth_forward_auth_config
WHERE id = 1;

-- name: UpsertForwardAuthConfig :one
INSERT INTO auth_forward_auth_config (
    id,
    enabled,
    user_header,
    email_header,
    name_header,
    trusted_proxy_cidrs_json,
    auto_provision,
    default_role,
    updated_at
) VALUES (1, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
    enabled = excluded.enabled,
    user_header = excluded.user_header,
    email_header = excluded.email_header,
    name_header = excluded.name_header,
    trusted_proxy_cidrs_json = excluded.trusted_proxy_cidrs_json,
    auto_provision = excluded.auto_provision,
    default_role = excluded.default_role,
    updated_at = excluded.updated_at
RETURNING *;
