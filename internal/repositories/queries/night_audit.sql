-- name: MarkNoShowsForDate :many
UPDATE bookings
SET status = 'No-show', updated_at = NOW()
WHERE status = 'Confirmed'
  AND check_in = sqlc.arg(business_date)::date
RETURNING id, booking_reference, user_name, phone;

-- name: NightAuditCounts :one
SELECT
    (SELECT COUNT(*) FROM bookings WHERE check_in = sqlc.arg(business_date)::date AND status <> 'Cancelled')::bigint AS arrivals_scheduled,
    (SELECT COUNT(*) FROM bookings WHERE check_in = sqlc.arg(business_date)::date AND checked_in_at IS NOT NULL)::bigint AS arrivals_actual,
    (SELECT COUNT(*) FROM bookings WHERE status = 'Checked-in' AND check_out = sqlc.arg(business_date)::date)::bigint AS departures_scheduled,
    (SELECT COUNT(*) FROM bookings WHERE status = 'Completed' AND check_out = sqlc.arg(business_date)::date)::bigint AS departures_actual,
    (SELECT COUNT(*) FROM bookings WHERE status = 'No-show' AND check_in = sqlc.arg(business_date)::date)::bigint AS no_shows,
    (SELECT COUNT(*) FROM rooms)::bigint AS total_rooms,
    (SELECT COUNT(*) FROM rooms WHERE status = 'Occupied')::bigint AS occupied_rooms,
    (SELECT COALESCE(SUM(amount), 0) FROM payments WHERE status = 'Verified' AND paid_date = sqlc.arg(business_date)::date)::bigint AS revenue,
    (SELECT COUNT(*) FROM payments WHERE status = 'Pending')::bigint AS pending_payments,
    (SELECT COALESCE(SUM(GREATEST(
        b.total + b.extra - COALESCE((
            SELECT SUM(p.amount) FROM payments p
            WHERE p.booking_id = b.id AND p.status = 'Verified'
        ), 0), 0)), 0)
     FROM bookings b WHERE b.status = 'Checked-in')::bigint AS inhouse_balance;

-- name: InsertNightAudit :one
INSERT INTO night_audits (business_date, run_by, no_show_count, summary)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: GetNightAuditByDate :one
SELECT * FROM night_audits WHERE business_date = $1;

-- name: ListNightAudits :many
SELECT * FROM night_audits
ORDER BY business_date DESC, id DESC
LIMIT sqlc.arg(page_limit)::int
OFFSET sqlc.arg(page_offset)::int;

-- name: CountNightAudits :one
SELECT COUNT(*)::bigint FROM night_audits;
