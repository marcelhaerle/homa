-- name: CreateWikiPage :one
INSERT INTO wiki_pages (
    id,
    title,
    slug,
    body,
    parent_page_id,
    last_edited_by,
    created_at,
    updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: GetWikiPageByID :one
SELECT
    p.id,
    p.title,
    p.slug,
    p.body,
    p.parent_page_id,
    p.last_edited_by,
    u.display_name AS last_edited_by_name,
    u.email AS last_edited_by_email,
    p.created_at,
    p.updated_at
FROM wiki_pages p
LEFT JOIN users u ON u.id = p.last_edited_by
WHERE p.id = ?;

-- name: ListAllWikiPages :many
SELECT
    p.id,
    p.title,
    p.slug,
    p.body,
    p.parent_page_id,
    p.last_edited_by,
    u.display_name AS last_edited_by_name,
    u.email AS last_edited_by_email,
    p.created_at,
    p.updated_at
FROM wiki_pages p
LEFT JOIN users u ON u.id = p.last_edited_by
ORDER BY LOWER(p.title) ASC, p.id ASC;

-- name: ListRecentWikiPages :many
SELECT
    p.id,
    p.title,
    p.slug,
    p.body,
    p.parent_page_id,
    p.last_edited_by,
    u.display_name AS last_edited_by_name,
    u.email AS last_edited_by_email,
    p.created_at,
    p.updated_at
FROM wiki_pages p
LEFT JOIN users u ON u.id = p.last_edited_by
ORDER BY p.updated_at DESC, p.id ASC
LIMIT ?;

-- name: ListWikiPagesByParent :many
SELECT *
FROM wiki_pages
WHERE parent_page_id = ?
ORDER BY LOWER(title) ASC, id ASC;

-- name: ListRootWikiPages :many
SELECT *
FROM wiki_pages
WHERE parent_page_id IS NULL
ORDER BY LOWER(title) ASC, id ASC;

-- name: UpdateWikiPage :one
UPDATE wiki_pages
SET title = ?,
    slug = ?,
    body = ?,
    parent_page_id = ?,
    last_edited_by = ?,
    updated_at = ?
WHERE id = ?
RETURNING *;

-- name: UpdateWikiPageIfUpdatedAt :one
UPDATE wiki_pages
SET title = ?,
    slug = ?,
    body = ?,
    parent_page_id = ?,
    last_edited_by = ?,
    updated_at = ?
WHERE id = ? AND updated_at = sqlc.arg(expected_updated_at)
RETURNING *;

-- name: ReparentWikiPages :exec
UPDATE wiki_pages
SET parent_page_id = ?
WHERE parent_page_id = ?;

-- name: DeleteWikiPage :execrows
DELETE FROM wiki_pages
WHERE id = ?;

-- name: GetWikiPathRedirect :one
SELECT page_id
FROM wiki_path_redirects
WHERE old_path = ?;

-- name: UpsertWikiPathRedirect :exec
INSERT INTO wiki_path_redirects (
    old_path,
    page_id,
    created_at
) VALUES (?, ?, ?)
ON CONFLICT(old_path) DO UPDATE SET
    page_id = excluded.page_id,
    created_at = excluded.created_at;

-- name: DeleteWikiPathRedirect :exec
DELETE FROM wiki_path_redirects
WHERE old_path = ?;

-- name: DeleteWikiMentionsBySourcePage :exec
DELETE FROM wiki_mentions
WHERE source_page_id = ?;

-- name: UpsertWikiMention :exec
INSERT INTO wiki_mentions (
    source_page_id,
    target_type,
    target_id,
    label
) VALUES (?, ?, ?, ?)
ON CONFLICT(source_page_id, target_type, target_id) DO UPDATE SET
    label = excluded.label;

-- name: ListWikiBacklinkPageIDs :many
SELECT DISTINCT source_page_id
FROM wiki_mentions
WHERE target_type = ? AND target_id = ?
ORDER BY source_page_id ASC;
