-- +goose Up
-- +goose StatementBegin
ALTER TABLE bookings DROP CONSTRAINT IF EXISTS bookings_status_check;
UPDATE bookings SET status = 'Completed' WHERE status = 'Checked-out';
ALTER TABLE bookings ADD CONSTRAINT bookings_status_check
    CHECK (status IN ('Pending', 'Confirmed', 'Checked-in', 'Completed', 'Cancelled'));

ALTER TABLE bookings
    ADD COLUMN checked_in_at  TIMESTAMPTZ,
    ADD COLUMN checked_in_by  UUID REFERENCES users(id) ON DELETE SET NULL,
    ADD COLUMN checked_out_at TIMESTAMPTZ,
    ADD COLUMN checked_out_by UUID REFERENCES users(id) ON DELETE SET NULL;

-- Backfill times for existing stays where the old handler did not record them.
UPDATE bookings SET checked_in_at = updated_at
WHERE status IN ('Checked-in', 'Completed') AND checked_in_at IS NULL;
UPDATE bookings SET checked_out_at = updated_at
WHERE status = 'Completed' AND checked_out_at IS NULL;

-- Make room status agree with checked-in bookings again.
UPDATE rooms r SET status = 'Occupied', updated_at = NOW()
WHERE r.status <> 'Maintenance'
  AND EXISTS (SELECT 1 FROM bookings b WHERE b.room_id = r.id AND b.status = 'Checked-in');

UPDATE rooms r SET status = 'Available', updated_at = NOW()
WHERE r.status = 'Occupied'
  AND NOT EXISTS (SELECT 1 FROM bookings b WHERE b.room_id = r.id AND b.status = 'Checked-in');
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
UPDATE bookings SET status = 'Checked-out' WHERE status = 'Completed';
ALTER TABLE bookings DROP CONSTRAINT IF EXISTS bookings_status_check;
ALTER TABLE bookings ADD CONSTRAINT bookings_status_check
    CHECK (status IN ('Pending', 'Confirmed', 'Checked-in', 'Checked-out', 'Cancelled'));

ALTER TABLE bookings
    DROP COLUMN IF EXISTS checked_out_by,
    DROP COLUMN IF EXISTS checked_out_at,
    DROP COLUMN IF EXISTS checked_in_by,
    DROP COLUMN IF EXISTS checked_in_at;
-- +goose StatementEnd
