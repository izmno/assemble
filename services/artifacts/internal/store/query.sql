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
    t.id,
    t.name,
    t.kind,
    t.version,
    t.media_type,
    t.max_bytes,
    t.created_by,
    t.created_at
FROM artifacts_types AS t
INNER JOIN (
    SELECT id, MAX(version) AS version
    FROM artifacts_types
    GROUP BY id
) AS latest ON t.id = latest.id AND t.version = latest.version
ORDER BY t.name ASC;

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
WHERE id = ?
ORDER BY version DESC
LIMIT 1;

-- name: GetTypeVersion :one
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
WHERE id = ? AND version = ?;

-- name: LockTypeVersions :many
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
WHERE id = ?
FOR UPDATE;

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

-- name: GetLatestVersion :one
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
WHERE artifact_id = ?
ORDER BY version DESC
LIMIT 1;

-- name: ListVersions :many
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
WHERE artifact_id = ?
ORDER BY version DESC;

-- name: LockArtifactVersions :many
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
WHERE artifact_id = ?
FOR UPDATE;
