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

-- name: GetItemPlacement :one
SELECT id, station_id
FROM board_items
WHERE id = ?;

-- name: GetMessage :one
SELECT
    m.id,
    m.item_id,
    m.station_id,
    m.kind,
    m.role,
    m.created_by,
    m.body,
    m.reply_to,
    m.created_at,
    EXISTS (SELECT 1 FROM board_messages a WHERE a.reply_to = m.id) AS resolved
FROM board_messages m
WHERE m.id = ?;

-- name: InsertMessage :exec
INSERT INTO board_messages (
    id,
    item_id,
    station_id,
    kind,
    role,
    created_by,
    body,
    reply_to,
    created_at
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, ?, ?
);

-- name: ListInboxMessages :many
SELECT
    m.id,
    m.item_id,
    m.station_id,
    m.kind,
    m.role,
    m.created_by,
    m.body,
    m.reply_to,
    m.created_at,
    EXISTS (SELECT 1 FROM board_messages a WHERE a.reply_to = m.id) AS resolved
FROM board_messages m
WHERE m.item_id = ? AND m.station_id IS NULL
ORDER BY m.created_at ASC, m.seq ASC;

-- name: ListStationMessages :many
SELECT
    m.id,
    m.item_id,
    m.station_id,
    m.kind,
    m.role,
    m.created_by,
    m.body,
    m.reply_to,
    m.created_at,
    EXISTS (SELECT 1 FROM board_messages a WHERE a.reply_to = m.id) AS resolved
FROM board_messages m
WHERE m.item_id = ? AND m.station_id = ?
ORDER BY m.created_at ASC, m.seq ASC;
