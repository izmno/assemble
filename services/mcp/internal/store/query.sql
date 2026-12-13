-- name: GetConnection :one
SELECT id, user_id, client_key, client_name, client_version, connected_at, last_activity_at, ended_at, revoked_before FROM mcp_connections WHERE user_id = ? AND client_key = ?;

-- name: UpsertConnection :exec
INSERT INTO mcp_connections (id, user_id, client_key, client_name, client_version, connected_at, last_activity_at) VALUES (?, ?, ?, ?, ?, ?, ?) ON DUPLICATE KEY UPDATE client_name = VALUES(client_name), client_version = VALUES(client_version), connected_at = VALUES(connected_at), last_activity_at = VALUES(last_activity_at), ended_at = IF(revoked_before IS NULL OR revoked_before < sqlc.arg(issued_at), NULL, ended_at);

-- name: ListConnections :many
SELECT id, user_id, client_key, client_name, client_version, connected_at, last_activity_at, ended_at, revoked_before FROM mcp_connections WHERE user_id = ? AND ended_at IS NULL AND last_activity_at >= ? ORDER BY last_activity_at DESC, id LIMIT 50;

-- name: EndConnection :execrows
UPDATE mcp_connections SET ended_at = ?, revoked_before = ? WHERE id = ? AND user_id = ? AND ended_at IS NULL AND last_activity_at >= ?;
