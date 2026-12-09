-- +goose Up
-- +goose StatementBegin
CREATE EXTENSION IF NOT EXISTS "uuid-ossp";

CREATE TABLE users (
    id            UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    user_name     VARCHAR(100) NOT NULL UNIQUE,
    email         VARCHAR(254) NOT NULL UNIQUE,
    phone         TEXT NOT NULL UNIQUE,
    avatar_url    TEXT DEFAULT NULL,
    password_hash TEXT NOT NULL,
    role          TEXT NOT NULL DEFAULT 'guest' CHECK (role IN ('guest', 'staff', 'admin')),
    is_banned     BOOLEAN NOT NULL DEFAULT FALSE,
    ban_reason TEXT,
    token_version INT NOT NULL DEFAULT 1,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS users;
-- +goose StatementEnd
