-- +goose Up
-- +goose StatementBegin
ALTER TABLE users ADD COLUMN IF NOT EXISTS email_verified BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE users ADD COLUMN IF NOT EXISTS banned_at TIMESTAMPTZ;

ALTER TABLE otp_verifications DROP CONSTRAINT IF EXISTS otp_verifications_verification_type_check;
ALTER TABLE otp_verifications ADD CONSTRAINT otp_verifications_verification_type_check
    CHECK (verification_type IN ('user_email', 'user_phone', 'booking_phone'));

ALTER TABLE otp_verifications DROP CONSTRAINT IF EXISTS otp_verifications_owner_check;
ALTER TABLE otp_verifications ADD CONSTRAINT otp_verifications_owner_check CHECK (
    (verification_type IN ('user_email', 'user_phone') AND user_id IS NOT NULL AND booking_id IS NULL)
    OR (verification_type = 'booking_phone' AND booking_id IS NOT NULL AND user_id IS NULL)
);

-- Phone and email are now stored in one format (01XXXXXXXXX, lowercase email).
UPDATE users SET phone = regexp_replace(regexp_replace(phone, '[^0-9]', '', 'g'), '^88', '');
UPDATE users SET email = LOWER(TRIM(email)) WHERE email IS NOT NULL;
UPDATE bookings SET phone = regexp_replace(regexp_replace(phone, '[^0-9]', '', 'g'), '^88', '');
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DELETE FROM otp_verifications WHERE verification_type = 'user_phone';
ALTER TABLE users DROP COLUMN IF EXISTS email_verified;
ALTER TABLE users DROP COLUMN IF EXISTS banned_at;
-- +goose StatementEnd
