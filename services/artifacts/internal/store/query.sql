-- name: InsertType :exec
INSERT INTO artifacts_types (
    id,
    name,
    kind,
    version,
    media_type,
    max_bytes,
    created_by,
    created_at
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, ?
);

-- name: ListTypes :many
SELECT
    id,
    name,
    kind,
    version,
    media_type,
    max_bytes,
    created_by,
    created_at
FROM artifacts_types
ORDER BY name ASC;

-- name: GetType :one
SELECT
    id,
    name,
    kind,
    version,
    media_type,
    max_bytes,
    created_by,
    created_at
FROM artifacts_types
WHERE id = ?;
