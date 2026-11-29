-- name: CreateTag :one
INSERT INTO tags (id, name, slug, color, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: ListTags :many
SELECT *
FROM tags
ORDER BY LOWER(name) ASC, id ASC;

-- name: GetTagByID :one
SELECT *
FROM tags
WHERE id = ?;

-- name: UpdateTag :one
UPDATE tags
SET name = ?, slug = ?, color = ?, updated_at = ?
WHERE id = ?
RETURNING *;

-- name: DeleteTag :execrows
DELETE FROM tags
WHERE id = ?;

-- name: CreateNode :one
INSERT INTO nodes (
    id,
    name,
    node_type,
    status,
    parent_node_id,
    notes,
    created_at,
    updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: GetNodeByID :one
SELECT *
FROM nodes
WHERE id = ?;

-- name: ListAllNodes :many
SELECT *
FROM nodes
ORDER BY LOWER(name) ASC, id ASC;

-- name: ListChildNodes :many
SELECT *
FROM nodes
WHERE parent_node_id = ?
ORDER BY LOWER(name) ASC, id ASC;

-- name: UpdateNode :one
UPDATE nodes
SET name = ?,
    node_type = ?,
    status = ?,
    parent_node_id = ?,
    notes = ?,
    updated_at = ?
WHERE id = ?
RETURNING *;

-- name: UpdateNodeTelemetry :exec
UPDATE nodes
SET online = ?,
    last_seen_at = COALESCE(?, last_seen_at)
WHERE id = ?;

-- name: DeleteNode :execrows
DELETE FROM nodes
WHERE id = ?;

-- name: DeleteEntityTags :exec
DELETE FROM entity_tags
WHERE entity_type = ? AND entity_id = ?;

-- name: InsertEntityTag :exec
INSERT OR IGNORE INTO entity_tags (entity_type, entity_id, tag_id)
VALUES (?, ?, ?);

-- name: ListTagsForEntity :many
SELECT t.*
FROM tags t
JOIN entity_tags et ON et.tag_id = t.id
WHERE et.entity_type = ? AND et.entity_id = ?
ORDER BY LOWER(t.name) ASC, t.id ASC;

-- name: ListAllEntityTagsByType :many
SELECT
    et.entity_id,
    t.id,
    t.name,
    t.slug,
    t.color,
    t.created_at,
    t.updated_at
FROM entity_tags et
JOIN tags t ON t.id = et.tag_id
WHERE et.entity_type = ?
ORDER BY LOWER(t.name) ASC, t.id ASC;
