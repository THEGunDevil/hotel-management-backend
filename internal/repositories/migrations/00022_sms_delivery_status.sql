-- +goose Up
-- +goose StatementBegin
ALTER TABLE settings
    ADD COLUMN IF NOT EXISTS sms_last_error    TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS sms_last_error_at TIMESTAMPTZ;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE settings
    DROP COLUMN IF EXISTS sms_last_error_at,
    DROP COLUMN IF EXISTS sms_last_error;
-- +goose StatementEnd
