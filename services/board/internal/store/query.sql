-- name: InsertItem :exec
INSERT INTO items (
    id,
    title,
    description,
    source,
    created_by,
    created_at
) VALUES (
    ?, ?, ?, ?, ?, ?
);

-- name: GetItem :one
SELECT
    items.id,
    items.title,
    items.description,
    items.source,
    users.display_name,
    items.created_at
FROM items
INNER JOIN users ON users.id = items.created_by
WHERE items.id = ?;

-- name: ListItems :many
SELECT
    items.id,
    items.title,
    items.description,
    items.source,
    users.display_name,
    items.created_at
FROM items
INNER JOIN users ON users.id = items.created_by
ORDER BY items.created_at DESC, items.seq DESC
LIMIT 200;
