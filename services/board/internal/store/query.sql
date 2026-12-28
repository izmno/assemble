-- name: InsertItem :execlastid
INSERT INTO board_items (
    id,
    title,
    description,
    source,
    created_by,
    created_at,
    station_id,
    status,
    status_changed_at,
    revision
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, ?, ?, ?
);

-- name: ListItems :many
-- Newest first. scope is all, inbox, or station. An empty q skips text
-- match. has_status 0 skips the status list. project_scope is all, none,
-- or id. before_at and before_seq are the exclusive cursor; a before_at
-- past any row is the first page.
SELECT
    id,
    title,
    description,
    source,
    created_by,
    created_at,
    station_id,
    status,
    status_changed_at,
    revision,
    rejected_at,
    seq
FROM board_items
WHERE (
        sqlc.arg(scope) = 'all'
        OR (sqlc.arg(scope) = 'inbox' AND station_id IS NULL)
        OR (sqlc.arg(scope) = 'station' AND station_id = sqlc.arg(station_id))
    )
    AND (
        sqlc.arg(has_status) = 0
        OR status IN (sqlc.slice('statuses'))
    )
    AND (
        sqlc.arg(q) = ''
        OR LOCATE(LOWER(sqlc.arg(q)), LOWER(title)) > 0
        OR LOCATE(LOWER(sqlc.arg(q)), LOWER(COALESCE(description, ''))) > 0
        OR (sqlc.arg(has_number) = 1 AND seq = sqlc.arg(item_number))
    )
    AND (
        sqlc.arg(project_scope) = 'all'
        OR (sqlc.arg(project_scope) = 'none' AND project_id IS NULL)
        OR (sqlc.arg(project_scope) = 'id' AND project_id = sqlc.arg(project_id))
    )
    AND (
        created_at < sqlc.arg(before_at)
        OR (created_at = sqlc.arg(before_at) AND seq < sqlc.arg(before_seq))
    )
ORDER BY created_at DESC, seq DESC
LIMIT ?;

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

-- name: ItemExists :one
SELECT id FROM board_items WHERE id = ?;

-- name: LockItem :one
SELECT id, station_id, status
FROM board_items
WHERE id = ?
FOR UPDATE;

-- name: MaxArtifactVersion :one
SELECT CAST(COALESCE(MAX(version), 0) AS SIGNED) AS version
FROM board_artifacts
WHERE item_id = ? AND station_id = ?;

-- name: SupersedeArtifacts :exec
UPDATE board_artifacts
SET status = 'superseded'
WHERE item_id = ? AND station_id = ? AND status = 'current';

-- name: ListItemArtifacts :many
SELECT version, station_id, type, status, note, created_by, created_at, artifact_id, artifact_version, media_type, agent_id, agent_name
FROM board_artifacts
WHERE item_id = ?
ORDER BY created_at DESC, seq DESC
LIMIT 500;

-- name: GetItemArtifact :one
SELECT version, station_id, type, status, note, created_by, created_at, artifact_id, artifact_version, media_type, agent_id, agent_name
FROM board_artifacts
WHERE item_id = ? AND station_id = ? AND version = ?;

-- name: InsertArtifact :exec
INSERT INTO board_artifacts (
    id,
    item_id,
    station_id,
    version,
    type,
    status,
    note,
    created_by,
    created_at,
    artifact_id,
    artifact_version,
    media_type,
    agent_id,
    agent_name
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?
);

-- name: GetArtifactAt :one
SELECT version, station_id, type, status, note, created_by, created_at, artifact_id, artifact_version, media_type, agent_id, agent_name
FROM board_artifacts
WHERE item_id = ? AND station_id = ? AND version = ?;

-- name: SupersedeInspection :exec
UPDATE board_inspections
SET superseded_at = ?
WHERE item_id = ? AND station_id = ? AND artifact_version = ?
    AND created_by = ? AND superseded_at IS NULL
    AND agent_id <=> ?;

-- name: InsertInspection :exec
INSERT INTO board_inspections (
    id,
    item_id,
    station_id,
    artifact_version,
    created_by,
    agent_id,
    agent_name,
    kind,
    verdict,
    findings,
    major_findings,
    summary,
    created_at
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?
);

-- name: ListActiveInspections :many
SELECT created_by, kind, verdict, findings, summary, created_at, agent_id, agent_name
FROM board_inspections
WHERE item_id = ? AND station_id = ? AND artifact_version = ? AND superseded_at IS NULL
ORDER BY created_at ASC, seq ASC;

-- name: CountBlockingInspections :one
SELECT COUNT(*) FROM board_inspections
WHERE item_id = ? AND station_id = ? AND artifact_version = ?
    AND superseded_at IS NULL AND major_findings > 0;

-- name: SetItemStatus :exec
UPDATE board_items
SET status = ?, status_changed_at = ?
WHERE id = ?;

-- name: GetItem :one
SELECT id, title, description, source, created_by, created_at, seq, station_id, status, status_changed_at, revision, rejected_at
FROM board_items WHERE id = ?;

-- name: GetItemByNumber :one
SELECT id, title, description, source, created_by, created_at, seq, station_id, status, status_changed_at, revision, rejected_at
FROM board_items WHERE seq = ?;

-- name: LockItemForEdit :one
SELECT id, title, description, source, created_by, created_at, seq, station_id, status, status_changed_at, revision, rejected_at
FROM board_items
WHERE id = ?
FOR UPDATE;

-- name: InsertItemRevision :exec
INSERT INTO board_item_revisions (
    item_id, revision, title, description, source, edited_by, edited_at
) VALUES (
    ?, ?, ?, ?, ?, ?, ?
);

-- name: UpdateItemText :execrows
UPDATE board_items
SET title = ?, description = ?, source = ?, revision = revision + 1
WHERE id = ? AND revision = ?;

-- name: ListItemRevisions :many
SELECT revision, title, description, source, edited_by, edited_at
FROM board_item_revisions
WHERE item_id = ?
ORDER BY revision DESC
LIMIT 100;

-- name: GetCurrentArtifactVersion :one
SELECT version FROM board_artifacts WHERE item_id = ? AND station_id = ? AND status = 'current';

-- name: CountOpenQuestions :one
SELECT COUNT(*) FROM board_messages q
WHERE q.item_id = ? AND q.station_id = ? AND q.kind = 'question'
    AND NOT EXISTS (SELECT 1 FROM board_messages a WHERE a.reply_to = q.id);

-- name: InsertDecision :exec
INSERT INTO board_decisions (
    id, item_id, station_id, artifact_version, decision, target_station_id, comment, decided_by, created_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: OutdateArtifact :exec
UPDATE board_artifacts SET status = 'outdated' WHERE item_id = ? AND station_id = ? AND status = 'current';

-- name: MoveItem :exec
UPDATE board_items SET station_id = ?, status = ?, status_changed_at = ? WHERE id = ?;

-- name: ListDecisions :many
SELECT item_id, station_id, artifact_version, decision, target_station_id, comment, decided_by, created_at, seq
FROM board_decisions
WHERE created_at >= sqlc.arg(since)
    AND (created_at < sqlc.arg(before_at) OR (created_at = sqlc.arg(before_at) AND seq < sqlc.arg(before_seq)))
ORDER BY created_at DESC, seq DESC
LIMIT 101;

-- name: ListDecisionsByType :many
SELECT item_id, station_id, artifact_version, decision, target_station_id, comment, decided_by, created_at, seq
FROM board_decisions
WHERE decision = sqlc.arg(decision)
    AND created_at >= sqlc.arg(since)
    AND (created_at < sqlc.arg(before_at) OR (created_at = sqlc.arg(before_at) AND seq < sqlc.arg(before_seq)))
ORDER BY created_at DESC, seq DESC
LIMIT 101;

-- name: ListDecisionsByItem :many
SELECT item_id, station_id, artifact_version, decision, target_station_id, comment, decided_by, created_at, seq
FROM board_decisions
WHERE item_id = sqlc.arg(item_id)
    AND (sqlc.arg(decision) = '' OR decision = sqlc.arg(decision))
    AND created_at >= sqlc.arg(since)
    AND (created_at < sqlc.arg(before_at) OR (created_at = sqlc.arg(before_at) AND seq < sqlc.arg(before_seq)))
ORDER BY created_at DESC, seq DESC
LIMIT 101;

-- name: ListBuilderWork :many
SELECT id, title, description, source, created_by, created_at, station_id, status, status_changed_at, revision, rejected_at, seq
FROM board_items
WHERE station_id IS NOT NULL
    AND status IN ('in_progress', 'changes_requested')
ORDER BY status_changed_at ASC, seq ASC;

-- name: ListInboxBuilderWork :many
SELECT id, title, description, source, created_by, created_at, station_id, status, status_changed_at, revision, rejected_at, seq
FROM board_items
WHERE station_id IS NULL
    AND status = 'in_progress'
ORDER BY status_changed_at ASC, seq ASC;

-- name: AssignInboxMessages :exec
UPDATE board_messages
SET station_id = ?
WHERE item_id = ? AND station_id IS NULL;

-- name: ListInspectorWork :many
SELECT id, title, description, source, created_by, created_at, station_id, status, status_changed_at, revision, rejected_at, seq
FROM board_items
WHERE station_id IS NOT NULL
    AND status IN ('inspecting', 'awaiting_review')
ORDER BY status_changed_at ASC, seq ASC;

-- name: GetCurrentStationArtifact :one
SELECT version, station_id, type, status, note, created_by, created_at, artifact_id, artifact_version, media_type, agent_id, agent_name
FROM board_artifacts
WHERE item_id = ? AND station_id = ? AND status = 'current';

-- name: GetClaim :one
SELECT item_id, station_id, role, claimed_by, claimed_at, expires_at, agent_id, agent_name
FROM board_claims
WHERE item_id = ?;

-- name: ListClaims :many
SELECT item_id, station_id, role, claimed_by, claimed_at, expires_at, agent_id, agent_name
FROM board_claims
WHERE item_id IN (sqlc.slice('item_ids'));

-- name: UpsertClaim :exec
INSERT INTO board_claims (
    item_id, station_id, role, claimed_by, agent_id, agent_name, claimed_at, expires_at
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, ?
)
ON DUPLICATE KEY UPDATE
    station_id = VALUES(station_id),
    role = VALUES(role),
    claimed_by = VALUES(claimed_by),
    agent_id = VALUES(agent_id),
    agent_name = VALUES(agent_name),
    claimed_at = VALUES(claimed_at),
    expires_at = VALUES(expires_at);

-- name: DeleteClaim :exec
DELETE FROM board_claims WHERE item_id = ?;

-- name: LockChangeLog :one
SELECT CAST(expired_seq AS SIGNED) AS expired_seq
FROM board_change_log
WHERE id = 1
FOR UPDATE;

-- name: InsertChange :exec
INSERT INTO board_changes (kind, item_id, station_id, created_at)
VALUES (?, ?, ?, ?);

-- name: MaxExpiredChangeSeq :one
SELECT CAST(COALESCE(MAX(seq), 0) AS SIGNED) AS seq
FROM board_changes
WHERE created_at < ?;

-- name: MaxChangeSeq :one
SELECT CAST(COALESCE(MAX(seq), 0) AS SIGNED) AS seq FROM board_changes;

-- name: DeleteExpiredChanges :exec
DELETE FROM board_changes WHERE created_at < ?;

-- name: SetChangeWatermark :exec
UPDATE board_change_log SET expired_seq = ? WHERE id = 1;

-- name: RejectItem :execrows
UPDATE board_items
SET status_before_reject = status,
    status = 'rejected',
    rejected_at = ?,
    status_changed_at = ?
WHERE id = ? AND status <> 'rejected';

-- name: ReopenItem :execrows
UPDATE board_items
SET status = status_before_reject,
    status_changed_at = ?,
    status_before_reject = NULL,
    rejected_at = NULL
WHERE id = ? AND status = 'rejected' AND status_before_reject IS NOT NULL;

-- name: ItemHasArtifact :one
SELECT id FROM board_artifacts WHERE item_id = ? LIMIT 1;

-- name: ItemHasDecision :one
SELECT id FROM board_decisions WHERE item_id = ? LIMIT 1;

-- name: ItemHasInspection :one
SELECT id FROM board_inspections WHERE item_id = ? LIMIT 1;

-- name: ClearItemReplies :exec
UPDATE board_messages SET reply_to = NULL WHERE item_id = ?;

-- name: DeleteItemMessages :exec
DELETE FROM board_messages WHERE item_id = ?;

-- name: DeleteItemRevisions :exec
DELETE FROM board_item_revisions WHERE item_id = ?;

-- name: DeleteItemRow :exec
DELETE FROM board_items WHERE id = ?;

-- name: ListItemProperties :many
SELECT item_id, prop_key, kind, value
FROM board_item_properties
WHERE item_id IN (sqlc.slice('item_ids'))
ORDER BY item_id, prop_key;

-- name: UpsertItemProperty :exec
INSERT INTO board_item_properties (item_id, prop_key, kind, value)
VALUES (?, ?, ?, ?)
ON DUPLICATE KEY UPDATE
    kind = VALUES(kind),
    value = VALUES(value);

-- name: DeleteItemProperty :exec
DELETE FROM board_item_properties
WHERE item_id = ? AND prop_key = ?;

-- name: ListChangesAfter :many
SELECT CAST(seq AS SIGNED) AS seq, kind, item_id, station_id, created_at
FROM board_changes
WHERE seq > ?
ORDER BY seq ASC
LIMIT ?;

-- name: LockLinks :many
SELECT item_id, link_type, target_id, created_at, seq
FROM board_item_links
ORDER BY created_at ASC, seq ASC
FOR UPDATE;

-- name: ListLinksTouching :many
SELECT item_id, link_type, target_id, created_at, seq
FROM board_item_links
WHERE item_id = ? OR target_id = ?
ORDER BY created_at ASC, seq ASC;

-- name: InsertItemLink :exec
INSERT INTO board_item_links (item_id, link_type, target_id, created_by, created_at)
VALUES (?, ?, ?, ?, ?);

-- name: DeleteItemLink :execrows
DELETE FROM board_item_links
WHERE item_id = ? AND link_type = ? AND target_id = ?;
