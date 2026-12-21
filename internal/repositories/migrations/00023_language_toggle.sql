-- +goose Up
ALTER TABLE settings ADD COLUMN show_language_toggle BOOLEAN NOT NULL DEFAULT TRUE;

-- +goose Down
ALTER TABLE settings DROP COLUMN show_language_toggle;
