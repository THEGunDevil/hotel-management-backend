-- +goose Up
-- +goose StatementBegin
ALTER TABLE bookings ADD COLUMN IF NOT EXISTS guests INT NOT NULL DEFAULT 1;
ALTER TABLE bookings DROP CONSTRAINT IF EXISTS bookings_guests_check;
ALTER TABLE bookings ADD CONSTRAINT bookings_guests_check CHECK (guests >= 1);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE bookings DROP CONSTRAINT IF EXISTS bookings_guests_check;
ALTER TABLE bookings DROP COLUMN IF EXISTS guests;
-- +goose StatementEnd
