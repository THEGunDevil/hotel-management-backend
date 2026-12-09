-- +goose Up
CREATE TABLE settings (
    id              INT PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    hotel_name      TEXT NOT NULL DEFAULT 'Padma Riverside Hotel',
    phone           TEXT NOT NULL DEFAULT '01711-000111',
    email           TEXT NOT NULL DEFAULT 'frontdesk@padmariverside.com',
    address         TEXT NOT NULL DEFAULT 'Station Road, Shahzadpur, Sirajganj',
    currency        TEXT NOT NULL DEFAULT 'BDT' CHECK (currency = 'BDT'),
    admin_name      TEXT NOT NULL DEFAULT 'Hotel Manager',
    admin_email     TEXT NOT NULL DEFAULT 'admin@padmahotel.com',
    deposit_percent INT  NOT NULL DEFAULT 30 CHECK (deposit_percent BETWEEN 0 AND 100),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

INSERT INTO settings (id) VALUES (1) ON CONFLICT (id) DO NOTHING;
-- +goose Down
DROP TABLE IF EXISTS settings;
