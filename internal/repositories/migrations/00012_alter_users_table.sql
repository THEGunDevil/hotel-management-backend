-- +goose Up
-- +goose StatementBegin

ALTER TABLE users
ADD COLUMN phone_verified BOOLEAN NOT NULL DEFAULT FALSE;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

ALTER TABLE users
DROP COLUMN IF EXISTS phone_verified;

-- +goose StatementEnd