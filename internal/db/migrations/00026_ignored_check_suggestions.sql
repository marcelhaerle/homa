-- +goose Up
CREATE TABLE ignored_check_suggestions (
    entity_type TEXT NOT NULL,
    entity_id TEXT NOT NULL,
    check_type TEXT NOT NULL,
    target TEXT NOT NULL,
    dns_record_type TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    PRIMARY KEY (entity_type, entity_id, check_type, target, dns_record_type)
);

-- +goose Down
DROP TABLE IF EXISTS ignored_check_suggestions;
