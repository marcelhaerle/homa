-- +goose Up
CREATE TABLE wiki_pages (
    id TEXT PRIMARY KEY,
    title TEXT NOT NULL,
    slug TEXT NOT NULL,
    body TEXT NOT NULL DEFAULT '',
    parent_page_id TEXT REFERENCES wiki_pages(id) DEFERRABLE INITIALLY DEFERRED,
    last_edited_by TEXT REFERENCES users(id) ON DELETE SET NULL,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE UNIQUE INDEX idx_wiki_pages_root_slug
    ON wiki_pages(slug)
    WHERE parent_page_id IS NULL;

CREATE UNIQUE INDEX idx_wiki_pages_child_slug
    ON wiki_pages(parent_page_id, slug)
    WHERE parent_page_id IS NOT NULL;

CREATE INDEX idx_wiki_pages_parent_page_id ON wiki_pages(parent_page_id);
CREATE INDEX idx_wiki_pages_updated_at ON wiki_pages(updated_at DESC);

-- +goose Down
DROP TABLE IF EXISTS wiki_pages;
