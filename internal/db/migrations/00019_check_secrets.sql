-- +goose Up
CREATE TABLE check_secrets (
    check_id TEXT NOT NULL REFERENCES checks(id) ON DELETE CASCADE,
    secret_key TEXT NOT NULL,
    ciphertext TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    PRIMARY KEY (check_id, secret_key)
);

CREATE INDEX idx_check_secrets_check_id ON check_secrets(check_id);

-- +goose Down
DROP TABLE IF EXISTS check_secrets;
