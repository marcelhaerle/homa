-- +goose Up
CREATE VIRTUAL TABLE wiki_pages_fts USING fts5(
    title,
    body,
    content='wiki_pages',
    content_rowid='rowid',
    tokenize='unicode61'
);

-- Backfill any existing Wiki Pages into the FTS5 index.
INSERT INTO wiki_pages_fts(wiki_pages_fts) VALUES('rebuild');

-- +goose StatementBegin
CREATE TRIGGER wiki_pages_fts_ai AFTER INSERT ON wiki_pages BEGIN
    INSERT INTO wiki_pages_fts(rowid, title, body)
    VALUES (new.rowid, new.title, new.body);
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER wiki_pages_fts_ad AFTER DELETE ON wiki_pages BEGIN
    INSERT INTO wiki_pages_fts(wiki_pages_fts, rowid, title, body)
    VALUES ('delete', old.rowid, old.title, old.body);
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER wiki_pages_fts_au AFTER UPDATE OF title, body ON wiki_pages BEGIN
    INSERT INTO wiki_pages_fts(wiki_pages_fts, rowid, title, body)
    VALUES ('delete', old.rowid, old.title, old.body);
    INSERT INTO wiki_pages_fts(rowid, title, body)
    VALUES (new.rowid, new.title, new.body);
END;
-- +goose StatementEnd

-- +goose Down
DROP TRIGGER IF EXISTS wiki_pages_fts_au;
DROP TRIGGER IF EXISTS wiki_pages_fts_ad;
DROP TRIGGER IF EXISTS wiki_pages_fts_ai;
DROP TABLE IF EXISTS wiki_pages_fts;
