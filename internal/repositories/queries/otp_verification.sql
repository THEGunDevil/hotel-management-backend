-- name: CreateEmailOTP :one
INSERT INTO otp_verifications (
    user_id,
    verification_type,
    otp_hash,
    expires_at
)
VALUES ($1, 'user_email', $2, $3)
ON CONFLICT (user_id, verification_type)
WHERE user_id IS NOT NULL
DO UPDATE SET
    otp_hash = EXCLUDED.otp_hash,
    expires_at = EXCLUDED.expires_at,
    attempts = 0,
    created_at = NOW()
RETURNING *;


-- name: GetOTPHashByUserID :one
SELECT
    ov.id,
    ov.user_id,
    ov.otp_hash,
    ov.expires_at,
    ov.attempts,
    u.email
FROM otp_verifications ov
INNER JOIN users u ON ov.user_id = u.id
WHERE ov.user_id = $1
  AND ov.verification_type = 'user_email'
LIMIT 1;


-- name: IncrementOTPAttempts :one
UPDATE otp_verifications
SET attempts = attempts + 1
WHERE id = $1
  AND verification_type = 'user_email'
  AND expires_at > NOW()
  AND attempts < $2
RETURNING attempts;


-- name: DeleteOTPsByUserID :exec
DELETE FROM otp_verifications
WHERE user_id = $1
  AND verification_type = 'user_email';


-- name: MarkUserEmailVerified :exec
UPDATE users
SET email_verified = TRUE
WHERE id = $1;





-- name: CreateBookingOTP :one
INSERT INTO otp_verifications (
    booking_id,
    verification_type,
    otp_hash,
    expires_at
)
VALUES ($1, 'booking_phone', $2, $3)
ON CONFLICT (booking_id, verification_type)
WHERE booking_id IS NOT NULL
DO UPDATE SET
    otp_hash = EXCLUDED.otp_hash,
    expires_at = EXCLUDED.expires_at,
    attempts = 0,
    created_at = NOW()
RETURNING *;


-- name: GetBookingOTPByBookingID :one
SELECT
    id,
    booking_id,
    otp_hash,
    expires_at,
    attempts
FROM otp_verifications
WHERE booking_id = $1
  AND verification_type = 'booking_phone'
LIMIT 1;


-- name: IncrementBookingOTPAttempts :one
UPDATE otp_verifications
SET attempts = attempts + 1
WHERE id = $1
  AND verification_type = 'booking_phone'
  AND expires_at > NOW()
  AND attempts < $2
RETURNING attempts;


-- name: DeleteBookingOTPByBookingID :exec
DELETE FROM otp_verifications
WHERE booking_id = $1
  AND verification_type = 'booking_phone';


-- name: MarkBookingPhoneVerified :one
UPDATE bookings
SET phone_verified = TRUE,
    updated_at = NOW()
WHERE id = $1 AND status = 'Pending' AND phone_verified = FALSE
RETURNING id;
