-- +goose Up
-- +goose StatementBegin
ALTER TABLE users
    ADD COLUMN ban_reason TEXT;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE users
    DROP COLUMN ban_reason;
-- +goose StatementEnd