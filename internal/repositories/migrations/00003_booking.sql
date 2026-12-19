-- +goose Up
-- +goose StatementBegin
CREATE EXTENSION IF NOT EXISTS "btree_gist";
CREATE TABLE bookings (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id       UUID REFERENCES users(id) ON DELETE SET NULL,
    user_name          TEXT NOT NULL,
    phone          TEXT NOT NULL,
    room_id        UUID NOT NULL REFERENCES rooms(id) ON DELETE RESTRICT,
    check_in       DATE NOT NULL,
    check_out      DATE NOT NULL,
    total          INT  NOT NULL CHECK (total >= 0),
    extra          INT  NOT NULL DEFAULT 0 CHECK (extra >= 0),
    extra_note     TEXT NOT NULL DEFAULT '',
    status         TEXT NOT NULL DEFAULT 'Pending'
                   CHECK (status IN ('Pending', 'Confirmed', 'Checked-in', 'Checked-out', 'Cancelled')),
    payment_plan   TEXT NOT NULL DEFAULT 'Pay at hotel'
                   CHECK (payment_plan IN ('Advance deposit', 'Pay at hotel')),
    deposit_method TEXT CHECK (deposit_method IS NULL OR deposit_method IN ('Cash', 'Card', 'Mobile Banking')),
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT valid_stay_dates CHECK (check_out > check_in),
    CONSTRAINT no_overlapping_room_bookings EXCLUDE USING gist (
        room_id WITH =,
        daterange(check_in, check_out, '[)') WITH &&
    ) WHERE (status IN ('Pending', 'Confirmed', 'Checked-in'))
);

CREATE INDEX idx_bookings_room_dates ON bookings (room_id, check_in, check_out);
CREATE INDEX idx_bookings_phone ON bookings (phone);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS bookings;
-- +goose StatementEnd
