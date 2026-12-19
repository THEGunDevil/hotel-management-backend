-- +goose Up
-- +goose StatementBegin
ALTER TABLE payments DROP CONSTRAINT IF EXISTS payments_kind_check;
UPDATE payments SET kind = 'Deposit' WHERE kind = 'Advance deposit';
ALTER TABLE payments ADD CONSTRAINT payments_kind_check
    CHECK (kind IN ('Payment', 'Deposit', 'Balance', 'Extra'));

-- Remove guest accounts that never completed verification and have no active code.
DELETE FROM users u
WHERE u.role = 'guest'
  AND NOT u.email_verified
  AND NOT u.phone_verified
  AND NOT EXISTS (
      SELECT 1 FROM otp_verifications o
      WHERE o.user_id = u.id AND o.expires_at > NOW()
  );
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE payments DROP CONSTRAINT IF EXISTS payments_kind_check;
ALTER TABLE payments ADD CONSTRAINT payments_kind_check
    CHECK (kind IN ('Deposit', 'Balance', 'Extra'));
-- +goose StatementEnd
