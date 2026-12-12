-- name: InsertItem :exec
INSERT INTO board_items (
    id,
    title,
    description,
    source,
    created_by,
    created_at,
    station_id,
    status,
    status_changed_at
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, ?, ?
);

-- name: ListItems :many
SELECT
    id,
    title,
    description,
    source,
    created_by,
    created_at,
    station_id,
    status,
    status_changed_at
FROM board_items
ORDER BY created_at DESC, seq DESC
LIMIT 200;

-- name: ListInboxItems :many
SELECT
    id,
    title,
    description,
    source,
    created_by,
    created_at,
    station_id,
    status,
    status_changed_at
FROM board_items
WHERE station_id IS NULL
ORDER BY created_at DESC, seq DESC
LIMIT 200;

-- name: ListStationItems :many
SELECT
    id,
    title,
    description,
    source,
    created_by,
    created_at,
    station_id,
    status,
    status_changed_at
FROM board_items
WHERE station_id = ?
ORDER BY created_at DESC, seq DESC
LIMIT 200;
