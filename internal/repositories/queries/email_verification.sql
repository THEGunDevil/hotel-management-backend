-- name: CreateOTP :one
INSERT INTO email_verifications (
    user_id,
    otp_hash,
    expires_at
)
VALUES ($1, $2, $3)
RETURNING *;

-- name: GetOTPHashByUserID :one
SELECT
    ev.id,
    ev.user_id,
    ev.otp_hash,
    ev.expires_at,
    ev.attempts,
    u.email
FROM email_verifications ev
INNER JOIN users u ON ev.user_id = u.id
WHERE ev.user_id = $1
ORDER BY ev.created_at DESC
LIMIT 1;

-- name: IncrementOTPAttempts :one
UPDATE email_verifications
SET attempts = attempts + 1
WHERE id = $1
RETURNING attempts;

-- name: DeleteOTPsByUserID :exec
DELETE FROM email_verifications
WHERE user_id = $1;

-- name: MarkUserEmailVerified :exec
UPDATE users
SET is_verified = TRUE
WHERE id = $1;