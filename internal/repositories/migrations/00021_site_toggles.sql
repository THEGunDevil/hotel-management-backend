-- +goose Up
-- +goose StatementBegin
ALTER TABLE settings
    ADD COLUMN IF NOT EXISTS deposit_enabled            BOOLEAN NOT NULL DEFAULT TRUE,
    ADD COLUMN IF NOT EXISTS phone_verification_enabled BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS sms_sender_id              TEXT    NOT NULL DEFAULT '';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE settings
    DROP COLUMN IF EXISTS sms_sender_id,
    DROP COLUMN IF EXISTS phone_verification_enabled,
    DROP COLUMN IF EXISTS deposit_enabled;
-- +goose StatementEnd
