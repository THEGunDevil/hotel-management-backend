-- +goose Up
-- +goose StatementBegin
-- Payments Ledger
CREATE TABLE payments (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    booking_id UUID NOT NULL REFERENCES bookings(id) ON DELETE CASCADE,
    amount     INT  NOT NULL CHECK (amount > 0),
    method     TEXT NOT NULL CHECK (method IN ('Cash', 'Card', 'Mobile Banking')),
    kind       TEXT NOT NULL DEFAULT 'Balance' CHECK (kind IN ('Deposit', 'Balance', 'Extra')),
    paid_date  DATE NOT NULL DEFAULT CURRENT_DATE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_payments_booking_id ON payments (booking_id);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS payments;
-- +goose StatementEnd
