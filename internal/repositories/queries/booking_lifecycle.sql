-- name: LockBookingForUpdate :one
SELECT * FROM bookings WHERE id = $1 FOR UPDATE;

-- name: LockRoomForUpdate :one
SELECT * FROM rooms WHERE id = $1 FOR UPDATE;

-- name: CancelUnverifiedGuestBooking :exec
UPDATE bookings SET status = 'Cancelled', updated_at = NOW()
WHERE id = $1 AND status = 'Pending' AND phone_verified = FALSE AND user_id IS NULL;

-- name: ConfirmBookingRow :one
UPDATE bookings
SET status = 'Confirmed', updated_at = NOW()
WHERE id = $1
RETURNING *;

-- name: CancelBookingRow :one
UPDATE bookings
SET status = 'Cancelled', updated_at = NOW()
WHERE id = $1
RETURNING *;

-- name: MarkBookingNoShowRow :one
UPDATE bookings
SET status = 'No-show', updated_at = NOW()
WHERE id = $1
RETURNING *;

-- name: CheckInBookingRow :one
UPDATE bookings
SET status        = 'Checked-in',
    checked_in_at = NOW(),
    checked_in_by = $2,
    updated_at    = NOW()
WHERE id = $1
RETURNING *;

-- name: CompleteBookingRow :one
UPDATE bookings
SET status         = 'Completed',
    extra          = $2,
    extra_note     = $3,
    checked_out_at = NOW(),
    checked_out_by = $4,
    updated_at     = NOW()
WHERE id = $1
RETURNING *;

-- name: CreateWalkInBooking :one
INSERT INTO bookings (
    user_name, phone, room_id, check_in, check_out, total,
    status, payment_plan, deposit_method, checked_in_at, checked_in_by,
    source, created_by, phone_verified, guests
)
VALUES ($1, $2, $3, $4, $5, $6, 'Checked-in', $7, $8, NOW(), $9, 'walk-in', $9, TRUE, $10)
RETURNING *;
