-- +goose Up
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION escape_like(input TEXT)
RETURNS TEXT
LANGUAGE sql
IMMUTABLE
STRICT
AS $$
    SELECT replace(replace(replace(input, '\', '\\'), '%', '\%'), '_', '\_');
$$;

CREATE INDEX IF NOT EXISTS idx_bookings_guest_phone_created
ON bookings (phone, created_at)
WHERE user_id IS NULL;

ALTER TABLE settings ALTER COLUMN hotel_name SET DEFAULT 'Hotel';
UPDATE settings SET hotel_name = 'Hotel'
WHERE hotel_name IN ('Demo Riverside Hotel', 'Padma Riverside Hotel');
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS idx_bookings_guest_phone_created;
ALTER TABLE settings ALTER COLUMN hotel_name SET DEFAULT 'Demo Riverside Hotel';
DROP FUNCTION IF EXISTS escape_like(TEXT);
-- +goose StatementEnd
