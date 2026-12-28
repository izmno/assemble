-- name: ListStations :many
SELECT s.id, s.line_id, s.name, s.artifact, s.position, s.created_at, s.wip_limit, s.worker_id, a.name AS worker_name
FROM stations_stations s
LEFT JOIN stations_agents a ON a.id = s.worker_id
WHERE s.deleted_at IS NULL
ORDER BY s.position ASC;

-- name: ListStationsForUpdate :many
SELECT s.id, s.line_id, s.name, s.artifact, s.position, s.created_at, s.wip_limit, s.worker_id, a.name AS worker_name
FROM stations_stations s
LEFT JOIN stations_agents a ON a.id = s.worker_id
WHERE s.deleted_at IS NULL
ORDER BY s.position ASC
FOR UPDATE;

-- name: AgentID :one
SELECT id FROM stations_agents WHERE id = ?;

-- name: SetStationWorker :exec
UPDATE stations_stations
SET worker_id = ?
WHERE id = ? AND deleted_at IS NULL;

-- name: InsertStation :exec
INSERT INTO stations_stations (
    id,
    name,
    name_key,
    artifact,
    position,
    created_at,
    wip_limit,
    line_id
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, ?
);

-- name: StationID :one
SELECT id FROM stations_stations WHERE id = ? AND deleted_at IS NULL;

-- name: UpdateStationLabels :exec
UPDATE stations_stations
SET name = ?, name_key = ?, artifact = ?
WHERE id = ? AND deleted_at IS NULL;

-- name: SetStationPosition :exec
UPDATE stations_stations
SET position = ?
WHERE id = ? AND deleted_at IS NULL;

-- name: SetStationWipLimit :exec
UPDATE stations_stations
SET wip_limit = ?
WHERE id = ? AND deleted_at IS NULL;

-- name: SoftDeleteStation :execrows
UPDATE stations_stations
SET deleted_at = ?
WHERE id = ? AND deleted_at IS NULL;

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

-- name: InsertConfigRevision :exec
INSERT INTO stations_config_revisions (
    station_id,
    revision,
    guidelines,
    builder_instructions,
    inspector_enabled,
    inspector_instructions,
    inspector_blocks_approval,
    send_back,
    saved_by,
    saved_at,
    changed
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?
);

-- name: ListConfigRevisions :many
SELECT revision, saved_by, saved_at, changed
FROM stations_config_revisions
WHERE station_id = ?
ORDER BY revision DESC
LIMIT 100;

-- name: GetConfigRevision :one
SELECT
    station_id,
    revision,
    guidelines,
    builder_instructions,
    inspector_enabled,
    inspector_instructions,
    inspector_blocks_approval,
    send_back,
    saved_by,
    saved_at,
    changed
FROM stations_config_revisions
WHERE station_id = ? AND revision = ?;

