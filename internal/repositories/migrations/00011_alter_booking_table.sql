-- +goose Up
-- +goose StatementBegin
ALTER TABLE otp_verifications
ALTER COLUMN user_id DROP NOT NULL;

ALTER TABLE otp_verifications
ADD COLUMN booking_id UUID
REFERENCES bookings(id) ON DELETE CASCADE;

ALTER TABLE otp_verifications
ADD COLUMN verification_type TEXT NOT NULL DEFAULT 'user_email'
CHECK (verification_type IN ('user_email', 'booking_phone'));

ALTER TABLE otp_verifications
ADD CONSTRAINT otp_verifications_owner_check
CHECK (
    (
        verification_type = 'user_email'
        AND user_id IS NOT NULL
        AND booking_id IS NULL
    )
    OR
    (
        verification_type = 'booking_phone'
        AND booking_id IS NOT NULL
        AND user_id IS NULL
    )
);

CREATE UNIQUE INDEX idx_otp_verifications_user
ON otp_verifications(user_id, verification_type)
WHERE user_id IS NOT NULL;

CREATE UNIQUE INDEX idx_otp_verifications_booking
ON otp_verifications(booking_id, verification_type)
WHERE booking_id IS NOT NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DELETE FROM otp_verifications
WHERE booking_id IS NOT NULL;

DROP INDEX IF EXISTS idx_otp_verifications_user;
DROP INDEX IF EXISTS idx_otp_verifications_booking;

ALTER TABLE otp_verifications
DROP CONSTRAINT IF EXISTS otp_verifications_owner_check;

ALTER TABLE otp_verifications
DROP COLUMN IF EXISTS verification_type,
DROP COLUMN IF EXISTS booking_id;

ALTER TABLE otp_verifications
ALTER COLUMN user_id SET NOT NULL;
-- +goose StatementEnd