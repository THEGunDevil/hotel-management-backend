-- +goose Up
-- +goose StatementBegin
ALTER TABLE bookings DROP CONSTRAINT IF EXISTS bookings_status_check;
ALTER TABLE bookings ADD CONSTRAINT bookings_status_check
    CHECK (status IN ('Pending', 'Confirmed', 'Checked-in', 'Completed', 'Cancelled', 'No-show'));

CREATE TABLE IF NOT EXISTS night_audits (
    id            BIGSERIAL PRIMARY KEY,
    business_date DATE NOT NULL UNIQUE,
    run_by        UUID REFERENCES users(id) ON DELETE SET NULL,
    run_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    no_show_count INT NOT NULL DEFAULT 0,
    summary       JSONB NOT NULL DEFAULT '{}'::jsonb
);

CREATE INDEX IF NOT EXISTS idx_night_audits_run_at ON night_audits (run_at DESC, id DESC);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS night_audits;

ALTER TABLE bookings DROP CONSTRAINT IF EXISTS bookings_status_check;
ALTER TABLE bookings ADD CONSTRAINT bookings_status_check
    CHECK (status IN ('Pending', 'Confirmed', 'Checked-in', 'Completed', 'Cancelled'));
-- +goose StatementEnd
