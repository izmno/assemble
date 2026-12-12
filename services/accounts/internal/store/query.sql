-- name: InsertUser :exec
INSERT INTO accounts_users (
    id,
    issuer,
    subject,
    email,
    display_name,
    avatar_url,
    created_at,
    updated_at,
    last_login_at
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, ?, ?
);

-- name: UpdateUserOnLogin :exec
UPDATE accounts_users
SET email = ?,
    avatar_url = ?,
    last_login_at = ?,
    updated_at = ?
WHERE id = ?;

-- name: UpdateDisplayName :execresult
UPDATE accounts_users
SET display_name = ?,
    updated_at = ?
WHERE id = ?;

-- name: GetUserByIssuerSubject :one
SELECT
    id,
    issuer,
    subject,
    email,
    display_name,
    avatar_url,
    created_at,
    updated_at,
    last_login_at
FROM accounts_users
WHERE issuer = ? AND subject = ?;

-- name: GetUser :one
SELECT
    id,
    issuer,
    subject,
    email,
    display_name,
    avatar_url,
    created_at,
    updated_at,
    last_login_at
FROM accounts_users
WHERE id = ?;

-- name: ListUsersByID :many
SELECT
    id,
    issuer,
    subject,
    email,
    display_name,
    avatar_url,
    created_at,
    updated_at,
    last_login_at
FROM accounts_users
WHERE id IN (sqlc.slice('ids'));

-- name: InsertSession :exec
INSERT INTO accounts_sessions (
    id,
    user_id,
    expires_at,
    created_at
) VALUES (
    ?, ?, ?, ?
);

-- name: GetSession :one
SELECT id, user_id, expires_at, created_at
FROM accounts_sessions
WHERE id = ?;

-- name: DeleteSession :exec
DELETE FROM accounts_sessions
WHERE id = ?;

-- name: LockAccountsUser :one
SELECT id FROM accounts_users WHERE id = ? FOR UPDATE;

-- name: CountActiveApiKeys :one
SELECT COUNT(*)
FROM accounts_api_keys
WHERE user_id = ? AND deleted_at IS NULL AND expires_at > ?;

-- name: InsertApiKey :exec
INSERT INTO accounts_api_keys (
    id,
    user_id,
    name,
    prefix,
    key_hash,
    created_at,
    expires_at
) VALUES (
    ?, ?, ?, ?, ?, ?, ?
);

-- name: ListApiKeysByUser :many
SELECT id, user_id, name, prefix, created_at, expires_at, last_used_at
FROM accounts_api_keys
WHERE user_id = ? AND deleted_at IS NULL
ORDER BY created_at DESC;

-- name: SoftDeleteApiKey :execrows
UPDATE accounts_api_keys
SET deleted_at = ?
WHERE id = ? AND user_id = ? AND deleted_at IS NULL;

-- name: GetActiveApiKeyByHash :one
SELECT id, user_id, name, prefix, key_hash, created_at, expires_at, last_used_at
FROM accounts_api_keys
WHERE key_hash = ? AND deleted_at IS NULL AND expires_at > ?;

-- name: TouchApiKey :exec
UPDATE accounts_api_keys
SET last_used_at = ?
WHERE id = ? AND deleted_at IS NULL AND (last_used_at IS NULL OR last_used_at <= ?);
