-- name: ListStations :many
SELECT id, name, artifact, position, created_at
FROM stations_stations
ORDER BY position ASC;

-- name: ListStationsForUpdate :many
SELECT id, name, artifact, position, created_at
FROM stations_stations
ORDER BY position ASC
FOR UPDATE;

-- name: InsertStation :exec
INSERT INTO stations_stations (
    id,
    name,
    name_key,
    artifact,
    position,
    created_at
) VALUES (
    ?, ?, ?, ?, ?, ?
);

-- name: StationID :one
SELECT id FROM stations_stations WHERE id = ?;

-- name: GetStationConfig :one
SELECT
    station_id,
    guidelines,
    builder_instructions,
    inspector_enabled,
    inspector_instructions,
    inspector_blocks_approval,
    send_back,
    revision,
    updated_at
FROM stations_station_configs
WHERE station_id = ?;

-- name: InsertStationConfig :exec
INSERT INTO stations_station_configs (
    station_id,
    guidelines,
    builder_instructions,
    inspector_enabled,
    inspector_instructions,
    inspector_blocks_approval,
    send_back,
    revision,
    updated_at
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, ?, ?
);

-- name: UpdateStationConfig :execrows
UPDATE stations_station_configs
SET
    guidelines = ?,
    builder_instructions = ?,
    inspector_enabled = ?,
    inspector_instructions = ?,
    inspector_blocks_approval = ?,
    send_back = ?,
    revision = ?,
    updated_at = ?
WHERE station_id = ? AND revision = ?;
