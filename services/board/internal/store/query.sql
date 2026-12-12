-- name: InsertItem :exec
INSERT INTO board_items (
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
FROM board_items
ORDER BY created_at DESC, seq DESC
LIMIT 200;
