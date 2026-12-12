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
