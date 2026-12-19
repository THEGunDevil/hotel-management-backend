-- +goose Up
-- +goose StatementBegin
-- Room images: store the storage public id next to the URL.
ALTER TABLE rooms ADD COLUMN IF NOT EXISTS image_public_id TEXT NOT NULL DEFAULT '';

ALTER TABLE rooms DROP CONSTRAINT IF EXISTS rooms_status_check;
ALTER TABLE rooms ADD CONSTRAINT rooms_status_check
    CHECK (status IN ('Available', 'Occupied', 'Cleaning', 'Maintenance', 'Out of service'));

-- Admin notes on user accounts.
ALTER TABLE users ADD COLUMN IF NOT EXISTS admin_notes TEXT NOT NULL DEFAULT '';

-- Guest CRM data keyed by phone number (works for guests without an account).
CREATE TABLE IF NOT EXISTS guest_profiles (
    phone          TEXT PRIMARY KEY,
    notes          TEXT NOT NULL DEFAULT '',
    is_blacklisted BOOLEAN NOT NULL DEFAULT FALSE,
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Booking source, staff creator, optional email/notes.
ALTER TABLE bookings ADD COLUMN IF NOT EXISTS email TEXT;
ALTER TABLE bookings ADD COLUMN IF NOT EXISTS notes TEXT NOT NULL DEFAULT '';
ALTER TABLE bookings ADD COLUMN IF NOT EXISTS source TEXT NOT NULL DEFAULT 'website';
ALTER TABLE bookings ADD COLUMN IF NOT EXISTS created_by UUID REFERENCES users(id) ON DELETE SET NULL;

UPDATE bookings SET source = 'website' WHERE source IS NULL OR source = '';

ALTER TABLE bookings DROP CONSTRAINT IF EXISTS bookings_source_check;
ALTER TABLE bookings ADD CONSTRAINT bookings_source_check
    CHECK (source IN ('website', 'walk-in', 'phone', 'whatsapp'));

-- Deposit methods now match the payment methods.
ALTER TABLE bookings DROP CONSTRAINT IF EXISTS bookings_deposit_method_check;
ALTER TABLE bookings ADD CONSTRAINT bookings_deposit_method_check
    CHECK (deposit_method IS NULL OR deposit_method IN ('Cash', 'Card', 'Mobile Banking', 'bKash', 'Nagad', 'Bank'));

-- Payments: methods, TrxID, verification status, recorder.
ALTER TABLE payments ADD COLUMN IF NOT EXISTS trx_id TEXT NOT NULL DEFAULT '';
ALTER TABLE payments ADD COLUMN IF NOT EXISTS status TEXT NOT NULL DEFAULT 'Verified';
ALTER TABLE payments ADD COLUMN IF NOT EXISTS recorded_by UUID REFERENCES users(id) ON DELETE SET NULL;

UPDATE payments SET status = 'Verified' WHERE status IS NULL OR status = '';

ALTER TABLE payments DROP CONSTRAINT IF EXISTS payments_method_check;
ALTER TABLE payments ADD CONSTRAINT payments_method_check
    CHECK (method IN ('Cash', 'Card', 'Mobile Banking', 'bKash', 'Nagad', 'Bank'));

ALTER TABLE payments DROP CONSTRAINT IF EXISTS payments_status_check;
ALTER TABLE payments ADD CONSTRAINT payments_status_check
    CHECK (status IN ('Pending', 'Verified', 'Rejected'));

CREATE UNIQUE INDEX IF NOT EXISTS idx_payments_trx_id_unique
    ON payments (LOWER(trx_id)) WHERE trx_id <> '';

-- Audit log for admin and staff changes.
CREATE TABLE IF NOT EXISTS audit_logs (
    id          BIGSERIAL PRIMARY KEY,
    actor_id    UUID REFERENCES users(id) ON DELETE SET NULL,
    actor_name  TEXT NOT NULL DEFAULT '',
    actor_role  TEXT NOT NULL DEFAULT '',
    action      TEXT NOT NULL,
    entity_type TEXT NOT NULL,
    entity_id   TEXT NOT NULL DEFAULT '',
    summary     TEXT NOT NULL DEFAULT '',
    details     JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_audit_logs_created_at ON audit_logs (created_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_audit_logs_entity ON audit_logs (entity_type, entity_id);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS audit_logs;
DROP INDEX IF EXISTS idx_payments_trx_id_unique;

ALTER TABLE payments DROP CONSTRAINT IF EXISTS payments_status_check;
ALTER TABLE payments DROP CONSTRAINT IF EXISTS payments_method_check;
DELETE FROM payments WHERE method NOT IN ('Cash', 'Card', 'Mobile Banking');
ALTER TABLE payments ADD CONSTRAINT payments_method_check
    CHECK (method IN ('Cash', 'Card', 'Mobile Banking'));
ALTER TABLE payments DROP COLUMN IF EXISTS recorded_by;
ALTER TABLE payments DROP COLUMN IF EXISTS status;
ALTER TABLE payments DROP COLUMN IF EXISTS trx_id;

ALTER TABLE bookings DROP CONSTRAINT IF EXISTS bookings_deposit_method_check;
ALTER TABLE bookings ADD CONSTRAINT bookings_deposit_method_check
    CHECK (deposit_method IS NULL OR deposit_method IN ('Cash', 'Card', 'Mobile Banking'));
ALTER TABLE bookings DROP CONSTRAINT IF EXISTS bookings_source_check;
ALTER TABLE bookings DROP COLUMN IF EXISTS created_by;
ALTER TABLE bookings DROP COLUMN IF EXISTS source;
ALTER TABLE bookings DROP COLUMN IF EXISTS notes;
ALTER TABLE bookings DROP COLUMN IF EXISTS email;

DROP TABLE IF EXISTS guest_profiles;
ALTER TABLE users DROP COLUMN IF EXISTS admin_notes;

ALTER TABLE rooms DROP CONSTRAINT IF EXISTS rooms_status_check;
UPDATE rooms SET status = 'Available' WHERE status IN ('Cleaning', 'Out of service');
ALTER TABLE rooms ADD CONSTRAINT rooms_status_check
    CHECK (status IN ('Available', 'Occupied', 'Maintenance'));
ALTER TABLE rooms DROP COLUMN IF EXISTS image_public_id;
-- +goose StatementEnd
