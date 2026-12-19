-- name: ListAdminUsers :many
SELECT
    u.id, u.user_name, u.email, u.phone, u.avatar_url, u.role,
    u.email_verified, u.phone_verified, u.is_banned, u.ban_reason, u.banned_at, u.created_at,
    (SELECT COUNT(*) FROM bookings b WHERE b.user_id = u.id OR b.phone = u.phone)::bigint AS booking_count,
    (SELECT MAX(b.created_at) FROM bookings b WHERE b.user_id = u.id OR b.phone = u.phone) AS last_booking_at
FROM users u
WHERE
    (
        sqlc.arg(search)::text = ''
        OR u.user_name ILIKE '%' || escape_like(sqlc.arg(search)::text) || '%' ESCAPE '\'
        OR COALESCE(u.email, '') ILIKE '%' || escape_like(sqlc.arg(search)::text) || '%' ESCAPE '\'
        OR u.phone ILIKE '%' || escape_like(sqlc.arg(search)::text) || '%' ESCAPE '\'
    )
    AND (sqlc.arg(role)::text = '' OR u.role = sqlc.arg(role)::text)
    AND (sqlc.narg(email_verified)::bool IS NULL OR u.email_verified = sqlc.narg(email_verified)::bool)
    AND (sqlc.narg(phone_verified)::bool IS NULL OR u.phone_verified = sqlc.narg(phone_verified)::bool)
    AND (
        sqlc.arg(ban_filter)::text = ''
        OR (sqlc.arg(ban_filter)::text = 'banned' AND u.is_banned)
        OR (sqlc.arg(ban_filter)::text = 'active' AND NOT u.is_banned)
    )
    AND (sqlc.narg(date_from)::date IS NULL OR u.created_at >= sqlc.narg(date_from)::date)
    AND (sqlc.narg(date_to)::date IS NULL OR u.created_at < (sqlc.narg(date_to)::date + INTERVAL '1 day'))
ORDER BY
    CASE WHEN sqlc.arg(sort)::text = 'oldest' THEN u.created_at END ASC,
    CASE WHEN sqlc.arg(sort)::text = 'name_asc' THEN lower(u.user_name) END ASC,
    CASE WHEN sqlc.arg(sort)::text = 'name_desc' THEN lower(u.user_name) END DESC,
    CASE WHEN sqlc.arg(sort)::text = 'role_asc' THEN u.role END ASC,
    CASE WHEN sqlc.arg(sort)::text = 'bookings_desc' THEN (SELECT COUNT(*) FROM bookings b WHERE b.user_id = u.id OR b.phone = u.phone) END DESC,
    CASE WHEN sqlc.arg(sort)::text = 'last_booking_desc' THEN (SELECT MAX(b.created_at) FROM bookings b WHERE b.user_id = u.id OR b.phone = u.phone) END DESC NULLS LAST,
    u.created_at DESC, u.id DESC
LIMIT sqlc.arg(page_limit)::int
OFFSET sqlc.arg(page_offset)::int;

-- name: CountAdminUsers :one
SELECT COUNT(*)::bigint
FROM users u
WHERE
    (
        sqlc.arg(search)::text = ''
        OR u.user_name ILIKE '%' || escape_like(sqlc.arg(search)::text) || '%' ESCAPE '\'
        OR COALESCE(u.email, '') ILIKE '%' || escape_like(sqlc.arg(search)::text) || '%' ESCAPE '\'
        OR u.phone ILIKE '%' || escape_like(sqlc.arg(search)::text) || '%' ESCAPE '\'
    )
    AND (sqlc.arg(role)::text = '' OR u.role = sqlc.arg(role)::text)
    AND (sqlc.narg(email_verified)::bool IS NULL OR u.email_verified = sqlc.narg(email_verified)::bool)
    AND (sqlc.narg(phone_verified)::bool IS NULL OR u.phone_verified = sqlc.narg(phone_verified)::bool)
    AND (
        sqlc.arg(ban_filter)::text = ''
        OR (sqlc.arg(ban_filter)::text = 'banned' AND u.is_banned)
        OR (sqlc.arg(ban_filter)::text = 'active' AND NOT u.is_banned)
    )
    AND (sqlc.narg(date_from)::date IS NULL OR u.created_at >= sqlc.narg(date_from)::date)
    AND (sqlc.narg(date_to)::date IS NULL OR u.created_at < (sqlc.narg(date_to)::date + INTERVAL '1 day'));

-- name: GetAdminUserDetail :one
SELECT
    u.id, u.user_name, u.email, u.phone, u.avatar_url, u.role,
    u.email_verified, u.phone_verified, u.is_banned, u.ban_reason, u.banned_at,
    u.admin_notes, u.created_at,
    (SELECT COUNT(*) FROM bookings b WHERE b.user_id = u.id OR b.phone = u.phone)::bigint AS booking_count,
    (SELECT COALESCE(SUM(p.amount), 0) FROM payments p
       JOIN bookings b ON b.id = p.booking_id
      WHERE p.status = 'Verified' AND (b.user_id = u.id OR b.phone = u.phone))::bigint AS total_spent
FROM users u
WHERE u.id = $1;

-- name: ListAdminBookingsForUser :many
SELECT b.*, r.number AS room_number
FROM bookings b
JOIN rooms r ON r.id = b.room_id
WHERE b.user_id = sqlc.arg(user_id) OR b.phone = sqlc.arg(phone)::text
ORDER BY b.check_in DESC, b.created_at DESC;

-- name: CountAdmins :one
SELECT COUNT(*)::bigint FROM users WHERE role = 'admin';

-- name: CountBookingsForUser :one
SELECT COUNT(*)::bigint FROM bookings WHERE user_id = $1 OR phone = $2;

-- name: SetUserEmailVerified :one
UPDATE users SET email_verified = TRUE, updated_at = NOW() WHERE id = $1 RETURNING id, email_verified;

-- name: SetUserPhoneVerified :one
UPDATE users SET phone_verified = TRUE, updated_at = NOW() WHERE id = $1 RETURNING id, phone_verified;

-- name: UpdateUserAdminNotes :one
UPDATE users SET admin_notes = $2, updated_at = NOW() WHERE id = $1 RETURNING id, admin_notes;

-- name: LookupUsers :many
SELECT id, user_name, email, phone, role
FROM users
WHERE
    sqlc.arg(search)::text = ''
    OR phone LIKE sqlc.arg(search)::text || '%'
    OR user_name ILIKE '%' || escape_like(sqlc.arg(search)::text) || '%' ESCAPE '\'
    OR COALESCE(email, '') ILIKE '%' || escape_like(sqlc.arg(search)::text) || '%' ESCAPE '\'
ORDER BY created_at DESC
LIMIT 8;

-- name: GetUserByPhone :one
SELECT * FROM users WHERE phone = $1 LIMIT 1;

-- name: CreateStaffUser :one
INSERT INTO users (user_name, email, phone, password_hash, role, email_verified, phone_verified)
VALUES ($1, NULLIF(sqlc.arg(email)::text, ''), $2, $3, $4, TRUE, TRUE)
RETURNING id, user_name, email, phone, role, created_at;
