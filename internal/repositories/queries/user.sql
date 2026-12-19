-- name: CreateUser :exec
INSERT INTO users (user_name, email, phone, password_hash)
VALUES ($1, NULLIF(sqlc.arg(email)::text, ''), $2, $3);

-- name: GetUserByEmailOrPhone :one
SELECT * FROM users
WHERE LOWER(email) = LOWER($1) OR phone = $1
LIMIT 1;

-- name: GetUserByID :one
SELECT * FROM users
WHERE ID = $1 LIMIT 1;
-- name: GetUserByEmail :one
SELECT * FROM users
WHERE email = $1 LIMIT 1;

-- name: IncrementTokenVersion :one
UPDATE users
SET token_version = token_version + 1
WHERE id = $1
RETURNING token_version;
-- name: ListUsers :many
SELECT
    u.id,
    u.user_name,
    u.email,
    u.avatar_url,
    u.role,
    u.is_banned,
    u.ban_reason,
    u.created_at,
    COUNT(*) OVER() AS total
FROM users u
WHERE
    -- Search (empty string = no filter)
    (
        sqlc.arg(search)::text = ''
        OR u.user_name ILIKE '%' || escape_like(sqlc.arg(search)::text) || '%' ESCAPE '\'
        OR u.email     ILIKE '%' || escape_like(sqlc.arg(search)::text) || '%' ESCAPE '\'
    )
    -- Role filter
    AND (sqlc.arg(role)::text = '' OR u.role = sqlc.arg(role)::text)
    -- Status filter
    AND (
        sqlc.arg(status)::text = ''
        OR (sqlc.arg(status)::text = 'banned' AND u.is_banned)
        OR (sqlc.arg(status)::text = 'active' AND NOT u.is_banned)
    )
ORDER BY u.created_at DESC, u.id DESC
LIMIT  sqlc.arg(page_limit)::int
OFFSET sqlc.arg(page_offset)::int;
-- name: GetUserCounts :one
SELECT
    COUNT(*) AS total,
    COUNT(*) FILTER (WHERE is_banned) AS banned,
    COUNT(*) FILTER (WHERE role = 'staff') AS staff,
    COUNT(*) FILTER (WHERE role = 'admin') AS admins
FROM users;

-- name: BanUserByID :exec
UPDATE users
SET is_banned = TRUE, ban_reason = $2, banned_at = NOW(),
    token_version = token_version + 1
WHERE id = $1;

-- name: UnbanUserByID :exec
UPDATE users
SET is_banned = FALSE, ban_reason = NULL, banned_at = NULL
WHERE id = $1;

-- name: UpdateUserRole :exec
UPDATE users SET role = $2, token_version = token_version + 1 WHERE id = $1;

-- name: DeleteUserByID :exec
DELETE FROM users WHERE id = $1;


-- name: UpdateAvatar :exec
UPDATE users
SET avatar_url = $2
WHERE id = $1
RETURNING avatar_url;
