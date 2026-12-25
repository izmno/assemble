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

-- name: InsertVersion :exec
INSERT INTO artifacts_versions (
    artifact_id,
    version,
    type_id,
    type_version,
    media_type,
    size_bytes,
    sha256,
    object_key,
    created_by,
    created_at
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, ?, ?, ?
);

-- name: GetVersion :one
SELECT
    artifact_id,
    version,
    type_id,
    type_version,
    media_type,
    size_bytes,
    sha256,
    object_key,
    created_by,
    created_at
FROM artifacts_versions
WHERE artifact_id = ? AND version = ?;
