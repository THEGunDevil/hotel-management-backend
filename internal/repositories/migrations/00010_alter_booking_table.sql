-- +goose Up
-- +goose StatementBegin

ALTER TABLE bookings
ADD COLUMN phone_verified BOOLEAN NOT NULL DEFAULT FALSE;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

ALTER TABLE bookings
DROP COLUMN IF EXISTS phone_verified;

-- +goose StatementEnd