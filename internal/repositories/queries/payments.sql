-- name: ListPayments :many
SELECT * FROM payments ORDER BY created_at DESC;

-- name: ListPaymentsByBookingID :many
SELECT * FROM payments WHERE booking_id = $1 ORDER BY created_at ASC;

-- name: CreatePayment :one
INSERT INTO payments (booking_id, amount, method, kind, paid_date)
VALUES ($1, $2, $3, $4, CURRENT_DATE)
RETURNING *;

-- name: SumPaidForBooking :one
SELECT COALESCE(SUM(amount), 0)::int AS total_paid
FROM payments
WHERE booking_id = $1 AND status = 'Verified';
