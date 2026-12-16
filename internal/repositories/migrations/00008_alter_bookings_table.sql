-- +goose Up
-- +goose StatementBegin

ALTER TABLE bookings
ADD COLUMN booking_reference VARCHAR(12)
NOT NULL
UNIQUE
DEFAULT (
    '#' || UPPER(
        SUBSTRING(
            REPLACE(gen_random_uuid()::text, '-', ''),
            1,
            8
        )
    )
);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

ALTER TABLE bookings
DROP COLUMN IF EXISTS booking_reference;

-- +goose StatementEnd