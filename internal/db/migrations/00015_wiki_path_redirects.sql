-- +goose Up
CREATE TABLE wiki_path_redirects (
    old_path TEXT PRIMARY KEY,
    page_id TEXT NOT NULL REFERENCES wiki_pages(id) ON DELETE CASCADE,
    created_at TEXT NOT NULL
);

CREATE INDEX idx_wiki_path_redirects_page_id ON wiki_path_redirects(page_id);

-- +goose Down
DROP TABLE IF EXISTS wiki_path_redirects;
