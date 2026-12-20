-- name: ListAllBookings :many
SELECT * FROM bookings ORDER BY created_at DESC;

-- name: ListBookingsByPhone :many
SELECT * FROM bookings WHERE phone = $1 ORDER BY created_at DESC;

-- name: GetBookingByID :one
SELECT * FROM bookings WHERE id = $1;

-- name: CreateBooking :one
INSERT INTO bookings (
    user_id, user_name, phone, room_id, check_in, check_out,
    total, status, payment_plan, deposit_method, guests
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
RETURNING *;

-- name: UpdateBookingStatus :one
UPDATE bookings
SET status     = $2,
    updated_at = NOW()
WHERE id = $1
RETURNING *;

-- name: CheckOutBooking :one
UPDATE bookings
SET status     = 'Completed',
    extra      = $2,
    extra_note = $3,
    updated_at = NOW()
WHERE id = $1
RETURNING *;

-- name: CheckOutBookingWithTotal :one
UPDATE bookings
SET status     = 'Completed',
    extra      = $2,
    extra_note = $3,
    total      = $4,
    updated_at = NOW()
WHERE id = $1
RETURNING *;