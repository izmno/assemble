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

-- name: ListItems :many
SELECT
    id,
    title,
    description,
    source,
    created_by,
    created_at
FROM items
ORDER BY created_at DESC, seq DESC
LIMIT 200;
