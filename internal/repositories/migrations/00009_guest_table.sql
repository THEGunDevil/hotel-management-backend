-- +goose Up
-- +goose StatementBegin

CREATE TABLE guests (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name       VARCHAR(150) NOT NULL,
    phone      VARCHAR(20) NOT NULL,
    email      VARCHAR(255),
    address    TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT valid_guest_name CHECK (length(trim(name)) >= 2)
);

CREATE INDEX idx_guests_phone ON guests (phone);
CREATE INDEX idx_guests_email ON guests (email) WHERE email IS NOT NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP TABLE IF EXISTS guests;

-- +goose StatementEnd