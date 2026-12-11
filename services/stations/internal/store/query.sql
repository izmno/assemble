-- name: ListStations :many
SELECT id, name, artifact, position, created_at
FROM stations
ORDER BY position ASC;

-- name: ListStationsForUpdate :many
SELECT id, name, artifact, position, created_at
FROM stations
ORDER BY position ASC
FOR UPDATE;

-- name: InsertStation :exec
INSERT INTO stations (
    id,
    name,
    name_key,
    artifact,
    position,
    created_at
) VALUES (
    ?, ?, ?, ?, ?, ?
);
