-- +goose Up
CREATE UNIQUE INDEX idx_users_external_subject
    ON users(external_subject)
    WHERE external_subject IS NOT NULL AND external_subject != '';

CREATE TABLE auth_oidc_config (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    enabled INTEGER NOT NULL DEFAULT 0,
    display_name TEXT NOT NULL DEFAULT 'SSO',
    issuer_url TEXT NOT NULL DEFAULT '',
    client_id TEXT NOT NULL DEFAULT '',
    client_secret_ciphertext TEXT NOT NULL DEFAULT '',
    client_secret_updated_at TEXT,
    scopes TEXT NOT NULL DEFAULT 'openid profile email',
    auto_provision INTEGER NOT NULL DEFAULT 1,
    default_role TEXT NOT NULL DEFAULT 'user',
    updated_at TEXT NOT NULL
);

CREATE TABLE auth_oidc_states (
    state_hash TEXT PRIMARY KEY,
    nonce TEXT NOT NULL,
    code_verifier TEXT NOT NULL DEFAULT '',
    redirect_uri TEXT NOT NULL,
    return_to TEXT NOT NULL DEFAULT '/',
    expires_at TEXT NOT NULL,
    created_at TEXT NOT NULL
);

CREATE INDEX idx_auth_oidc_states_expires_at ON auth_oidc_states(expires_at);

CREATE TABLE auth_forward_auth_config (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    enabled INTEGER NOT NULL DEFAULT 0,
    user_header TEXT NOT NULL DEFAULT 'Remote-User',
    email_header TEXT NOT NULL DEFAULT 'Remote-Email',
    name_header TEXT NOT NULL DEFAULT 'Remote-Name',
    trusted_proxy_cidrs_json TEXT NOT NULL DEFAULT '[]',
    auto_provision INTEGER NOT NULL DEFAULT 1,
    default_role TEXT NOT NULL DEFAULT 'user',
    updated_at TEXT NOT NULL
);

-- +goose Down
DROP TABLE IF EXISTS auth_forward_auth_config;
DROP INDEX IF EXISTS idx_auth_oidc_states_expires_at;
DROP TABLE IF EXISTS auth_oidc_states;
DROP TABLE IF EXISTS auth_oidc_config;
DROP INDEX IF EXISTS idx_users_external_subject;
