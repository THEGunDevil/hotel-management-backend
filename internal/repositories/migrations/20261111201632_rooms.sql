-- +goose Up
-- +goose StatementBegin
CREATE TABLE rooms (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    number      TEXT NOT NULL UNIQUE,
    type        TEXT NOT NULL, -- e.g., 'Single', 'Double', 'Deluxe', 'Family'
    capacity    INT  NOT NULL CHECK (capacity >= 1),
    price       INT  NOT NULL CHECK (price >= 0), -- BDT per night
    status      TEXT NOT NULL DEFAULT 'Available' CHECK (status IN ('Available', 'Occupied', 'Maintenance')),
    description TEXT NOT NULL DEFAULT '',
    image       TEXT NOT NULL DEFAULT '/images/room-double.jpg',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS rooms;
-- +goose StatementEnd
