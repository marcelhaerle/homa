-- +goose Up
CREATE TABLE wiki_mentions (
    source_page_id TEXT NOT NULL REFERENCES wiki_pages(id) ON DELETE CASCADE,
    target_type TEXT NOT NULL,
    target_id TEXT NOT NULL,
    label TEXT NOT NULL,
    PRIMARY KEY (source_page_id, target_type, target_id)
);

CREATE INDEX idx_wiki_mentions_target ON wiki_mentions(target_type, target_id);

-- +goose Down
DROP TABLE IF EXISTS wiki_mentions;
