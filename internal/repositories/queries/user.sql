-- name: CreateUser :one
INSERT INTO users (user_name, email, password_hash, avatar_url)
VALUES ($1, $2, $3, $4)
RETURNING id, user_name, role, email, avatar_url, created_at;
-- name: GetUserByEmail :one
SELECT * FROM users
WHERE email = $1 LIMIT 1;

-- name: GetUserByID :one
SELECT * FROM users
WHERE ID = $1 LIMIT 1;
-- name: GetUserNameByID :one
SELECT user_name FROM users
WHERE ID = $1 LIMIT 1;

-- name: GetUserWithStatsByUserID :one
SELECT
    u.user_name,
    u.role,
    u.email,
    u.avatar_url,
    COUNT(st.id) AS test_completed,
    COALESCE(MAX(st.wpm), 0)::FLOAT AS best_wpm,
    COALESCE(AVG(st.accuracy), 0)::FLOAT AS average_accuracy
FROM users u
LEFT JOIN test_results st ON u.id = st.user_id
WHERE u.id = $1
GROUP BY u.id, u.user_name, u.role, u.email, u.avatar_url;

-- name: IncrementTokenVersion :one
UPDATE users
SET token_version = token_version + 1
WHERE id = $1
RETURNING token_version;
-- name: ListUsers :many
SELECT
    u.id, u.user_name, u.email, u.avatar_url, u.role,
    u.is_banned, u.ban_reason, u.created_at,
    (SELECT COUNT(*) FROM test_results t WHERE t.user_id = u.id) AS tests_completed,
    COUNT(*) OVER() AS total
FROM users u
WHERE (sqlc.arg(search)::text = ''
        OR u.user_name ILIKE '%' || sqlc.arg(search)::text || '%'
        OR u.email ILIKE '%' || sqlc.arg(search)::text || '%')
  AND (sqlc.arg(role)::text = '' OR u.role = sqlc.arg(role)::text)
  AND (sqlc.arg(status)::text = ''
        OR (sqlc.arg(status)::text = 'banned' AND u.is_banned)
        OR (sqlc.arg(status)::text = 'active' AND NOT u.is_banned))
ORDER BY u.created_at DESC
LIMIT sqlc.arg(page_limit)::int OFFSET sqlc.arg(page_offset)::int;

-- name: GetUserCounts :one
SELECT
    COUNT(*) AS total,
    COUNT(*) FILTER (WHERE is_banned) AS banned,
    COUNT(*) FILTER (WHERE role <> 'user') AS staff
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