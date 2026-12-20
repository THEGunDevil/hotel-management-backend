-- name: InsertAuditLog :exec
INSERT INTO audit_logs (actor_id, actor_name, actor_role, action, entity_type, entity_id, summary, details)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: ListAuditLogs :many
SELECT * FROM audit_logs
WHERE
    (sqlc.arg(entity_type)::text = '' OR entity_type = sqlc.arg(entity_type)::text)
    AND (
        sqlc.arg(actor)::text = ''
        OR actor_name ILIKE '%' || escape_like(sqlc.arg(actor)::text) || '%' ESCAPE '\'
    )
    AND (
        sqlc.arg(search)::text = ''
        OR summary ILIKE '%' || escape_like(sqlc.arg(search)::text) || '%' ESCAPE '\'
        OR action ILIKE '%' || escape_like(sqlc.arg(search)::text) || '%' ESCAPE '\'
    )
    AND (sqlc.narg(date_from)::date IS NULL OR created_at >= sqlc.narg(date_from)::date)
    AND (sqlc.narg(date_to)::date IS NULL OR created_at < (sqlc.narg(date_to)::date + INTERVAL '1 day'))
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg(page_limit)::int
OFFSET sqlc.arg(page_offset)::int;

-- name: CountAuditLogs :one
SELECT COUNT(*)::bigint FROM audit_logs
WHERE
    (sqlc.arg(entity_type)::text = '' OR entity_type = sqlc.arg(entity_type)::text)
    AND (
        sqlc.arg(actor)::text = ''
        OR actor_name ILIKE '%' || escape_like(sqlc.arg(actor)::text) || '%' ESCAPE '\'
    )
    AND (
        sqlc.arg(search)::text = ''
        OR summary ILIKE '%' || escape_like(sqlc.arg(search)::text) || '%' ESCAPE '\'
        OR action ILIKE '%' || escape_like(sqlc.arg(search)::text) || '%' ESCAPE '\'
    )
    AND (sqlc.narg(date_from)::date IS NULL OR created_at >= sqlc.narg(date_from)::date)
    AND (sqlc.narg(date_to)::date IS NULL OR created_at < (sqlc.narg(date_to)::date + INTERVAL '1 day'));

-- name: GetPaymentByID :one
SELECT * FROM payments WHERE id = $1;

-- name: CreatePaymentFull :one
INSERT INTO payments (booking_id, amount, method, kind, paid_date, trx_id, status, recorded_by)
VALUES ($1, $2, $3, $4, CURRENT_DATE, $5, $6, $7)
RETURNING *;

-- name: UpdatePaymentStatus :one
UPDATE payments SET status = $2 WHERE id = $1 RETURNING *;

-- name: ListPaymentsWithDetails :many
SELECT
    p.*,
    b.booking_reference,
    b.user_name,
    b.phone,
    r.number AS room_number
FROM payments p
JOIN bookings b ON b.id = p.booking_id
JOIN rooms r ON r.id = b.room_id
ORDER BY p.created_at DESC;

-- name: CreateStaffBooking :one
INSERT INTO bookings (
    user_id, user_name, phone, email, room_id, check_in, check_out,
    total, status, payment_plan, deposit_method, notes, source, created_by, phone_verified,
    checked_in_at, checked_in_by, guests
)
VALUES (
    sqlc.narg(user_id), sqlc.arg(user_name), sqlc.arg(phone), sqlc.narg(email), sqlc.arg(room_id),
    sqlc.arg(check_in), sqlc.arg(check_out), sqlc.arg(total), sqlc.arg(status), sqlc.arg(payment_plan),
    sqlc.narg(deposit_method), sqlc.arg(notes), sqlc.arg(source), sqlc.narg(created_by)::uuid, TRUE,
    CASE WHEN sqlc.arg(status)::text = 'Checked-in' THEN NOW() ELSE NULL END,
    CASE WHEN sqlc.arg(status)::text = 'Checked-in' THEN sqlc.narg(created_by)::uuid ELSE NULL END,
    sqlc.arg(guests)
)
RETURNING *;

-- name: DashboardStats :one
SELECT
    (SELECT COUNT(*) FROM bookings WHERE status IN ('Pending', 'Confirmed') AND check_in = CURRENT_DATE)::bigint AS arrivals_today,
    (SELECT COUNT(*) FROM bookings WHERE status = 'Checked-in' AND check_out = CURRENT_DATE)::bigint AS departures_today,
    (SELECT COUNT(*) FROM bookings WHERE status = 'Pending')::bigint AS pending_requests,
    (SELECT COUNT(*) FROM rooms)::bigint AS total_rooms,
    (SELECT COUNT(*) FROM rooms WHERE status = 'Occupied')::bigint AS occupied_rooms,
    (SELECT COALESCE(SUM(amount), 0) FROM payments WHERE status = 'Verified' AND paid_date = CURRENT_DATE)::bigint AS revenue_today,
    (SELECT COALESCE(SUM(amount), 0) FROM payments WHERE status = 'Verified' AND paid_date >= date_trunc('week', CURRENT_DATE)::date)::bigint AS revenue_week,
    (SELECT COALESCE(SUM(amount), 0) FROM payments WHERE status = 'Verified' AND paid_date >= date_trunc('month', CURRENT_DATE)::date)::bigint AS revenue_month,
    (SELECT COUNT(*) FROM payments WHERE status = 'Pending')::bigint AS pending_payments;

-- name: RevenueByDay :many
SELECT paid_date::text AS day, COALESCE(SUM(amount), 0)::bigint AS amount
FROM payments
WHERE status = 'Verified' AND paid_date >= CURRENT_DATE - INTERVAL '6 days'
GROUP BY paid_date
ORDER BY paid_date ASC;

-- name: ListCalendarBookings :many
SELECT
    b.id, b.booking_reference, b.user_name, b.phone, b.room_id,
    b.check_in::text AS check_in, b.check_out::text AS check_out,
    b.status, b.total, b.extra, b.source, b.notes, r.number AS room_number
FROM bookings b
JOIN rooms r ON r.id = b.room_id
WHERE b.status NOT IN ('Cancelled', 'No-show')
  AND b.check_out > sqlc.arg(range_start)::date
  AND b.check_in < sqlc.arg(range_end)::date
ORDER BY b.check_in ASC, r.number ASC;

-- name: ListGuestCRM :many
WITH g AS (
    SELECT
        b.phone,
        (ARRAY_AGG(b.user_name ORDER BY b.created_at DESC))[1] AS name,
        (ARRAY_AGG(b.email ORDER BY b.created_at DESC) FILTER (WHERE b.email IS NOT NULL AND b.email <> ''))[1] AS email,
        COUNT(*)::bigint AS booking_count,
        COUNT(*) FILTER (WHERE b.status = 'Completed')::bigint AS completed_stays,
        MAX(b.created_at) AS last_booking_at,
        BOOL_OR(b.user_id IS NOT NULL) AS has_account,
        (ARRAY_AGG(b.user_id ORDER BY b.created_at DESC) FILTER (WHERE b.user_id IS NOT NULL))[1] AS user_id,
        COALESCE(SUM(CASE WHEN b.status NOT IN ('Cancelled', 'No-show') THEN b.total + b.extra ELSE 0 END), 0)::bigint AS total_booked,
        COALESCE((
            SELECT SUM(p.amount)
            FROM payments p JOIN bookings bb ON bb.id = p.booking_id
            WHERE bb.phone = b.phone AND p.status = 'Verified'
        ), 0)::bigint AS total_spent
    FROM bookings b
    GROUP BY b.phone
)
SELECT
    g.phone,
    g.name,
    COALESCE(g.email, '')::text AS email,
    g.booking_count,
    g.completed_stays,
    g.last_booking_at,
    g.has_account,
    g.user_id,
    g.total_booked,
    g.total_spent,
    COALESCE(gp.notes, '')::text AS notes,
    COALESCE(gp.is_blacklisted, FALSE) AS is_blacklisted
FROM g
LEFT JOIN guest_profiles gp ON gp.phone = g.phone
WHERE
    (
        sqlc.arg(search)::text = ''
        OR g.name ILIKE '%' || escape_like(sqlc.arg(search)::text) || '%' ESCAPE '\'
        OR g.phone ILIKE '%' || escape_like(sqlc.arg(search)::text) || '%' ESCAPE '\'
    )
    AND (
        sqlc.arg(filter)::text = ''
        OR (sqlc.arg(filter)::text = 'blacklisted' AND COALESCE(gp.is_blacklisted, FALSE))
        OR (sqlc.arg(filter)::text = 'returning' AND g.booking_count > 1)
        OR (sqlc.arg(filter)::text = 'registered' AND g.has_account)
    )
ORDER BY g.last_booking_at DESC
LIMIT sqlc.arg(page_limit)::int
OFFSET sqlc.arg(page_offset)::int;

-- name: CountGuestCRM :one
WITH g AS (
    SELECT b.phone,
           (ARRAY_AGG(b.user_name ORDER BY b.created_at DESC))[1] AS name,
           COUNT(*)::bigint AS booking_count,
           BOOL_OR(b.user_id IS NOT NULL) AS has_account
    FROM bookings b
    GROUP BY b.phone
)
SELECT COUNT(*)::bigint
FROM g
LEFT JOIN guest_profiles gp ON gp.phone = g.phone
WHERE
    (
        sqlc.arg(search)::text = ''
        OR g.name ILIKE '%' || escape_like(sqlc.arg(search)::text) || '%' ESCAPE '\'
        OR g.phone ILIKE '%' || escape_like(sqlc.arg(search)::text) || '%' ESCAPE '\'
    )
    AND (
        sqlc.arg(filter)::text = ''
        OR (sqlc.arg(filter)::text = 'blacklisted' AND COALESCE(gp.is_blacklisted, FALSE))
        OR (sqlc.arg(filter)::text = 'returning' AND g.booking_count > 1)
        OR (sqlc.arg(filter)::text = 'registered' AND g.has_account)
    );

-- name: UpsertGuestProfile :one
INSERT INTO guest_profiles (phone, notes, is_blacklisted)
VALUES ($1, $2, $3)
ON CONFLICT (phone) DO UPDATE
SET notes = EXCLUDED.notes,
    is_blacklisted = EXCLUDED.is_blacklisted,
    updated_at = NOW()
RETURNING *;

-- name: ListBookingsByPhoneForCRM :many
SELECT b.*, r.number AS room_number
FROM bookings b
JOIN rooms r ON r.id = b.room_id
WHERE b.phone = $1
ORDER BY b.check_in DESC, b.created_at DESC;

-- name: GlobalSearchBookings :many
SELECT
    b.id, b.booking_reference, b.user_name, b.phone, b.status,
    b.check_in::text AS check_in, b.check_out::text AS check_out, r.number AS room_number
FROM bookings b
JOIN rooms r ON r.id = b.room_id
WHERE
    b.booking_reference ILIKE '%' || escape_like(sqlc.arg(search)::text) || '%' ESCAPE '\'
    OR b.user_name ILIKE '%' || escape_like(sqlc.arg(search)::text) || '%' ESCAPE '\'
    OR b.phone LIKE '%' || sqlc.arg(search)::text || '%'
    OR r.number ILIKE '%' || escape_like(sqlc.arg(search)::text) || '%' ESCAPE '\'
ORDER BY b.created_at DESC
LIMIT 6;

-- name: GlobalSearchUsers :many
SELECT id, user_name, email, phone, role
FROM users
WHERE
    user_name ILIKE '%' || escape_like(sqlc.arg(search)::text) || '%' ESCAPE '\'
    OR COALESCE(email, '') ILIKE '%' || escape_like(sqlc.arg(search)::text) || '%' ESCAPE '\'
    OR phone LIKE '%' || sqlc.arg(search)::text || '%'
ORDER BY created_at DESC
LIMIT 5;

-- name: RoomHasOverlap :one
SELECT EXISTS (
    SELECT 1 FROM bookings
    WHERE room_id = $1
      AND status IN ('Pending', 'Confirmed', 'Checked-in')
      AND check_in < $3
      AND check_out > $2
);

-- name: GetGuestProfileByPhone :one
SELECT * FROM guest_profiles WHERE phone = $1;

-- name: HasCheckedInBookingForRoom :one
SELECT EXISTS (
    SELECT 1 FROM bookings WHERE room_id = $1 AND status = 'Checked-in'
);
