-- +goose Up
-- +goose StatementBegin
ALTER TABLE settings
    ADD COLUMN whatsapp         TEXT NOT NULL DEFAULT '8801711000111',
    ADD COLUMN map_url          TEXT NOT NULL DEFAULT 'https://www.google.com/maps/search/?api=1&query=Station+Road+Brahmanbaria+Sirajganj',
    ADD COLUMN check_in_time    TEXT NOT NULL DEFAULT '12:00',
    ADD COLUMN check_out_time   TEXT NOT NULL DEFAULT '11:00',
    ADD COLUMN policies         TEXT NOT NULL DEFAULT E'NID or passport accepted at check-in\nFree cancellation before arrival',
    ADD COLUMN footer_text      TEXT NOT NULL DEFAULT 'A small, family-run hotel near the river. Clean rooms, home-style breakfast, and a front desk that is always awake. Book direct for the best rate.',
    ADD COLUMN hero_title       TEXT NOT NULL DEFAULT 'A quiet stay by the river.',
    ADD COLUMN hero_subtitle    TEXT NOT NULL DEFAULT 'Clean, comfortable rooms and home-style breakfast in the heart of Brahmanbaria. Book direct with no hidden fees — pay a small advance or simply pay at the hotel.',
    ADD COLUMN tagline          TEXT NOT NULL DEFAULT 'Brahmanbaria · Riverside',
    ADD COLUMN location_label   TEXT NOT NULL DEFAULT 'Station Road, Brahmanbaria',
    ADD COLUMN facebook_url     TEXT NOT NULL DEFAULT '',
    ADD COLUMN instagram_url    TEXT NOT NULL DEFAULT '';

ALTER TABLE settings ALTER COLUMN email SET DEFAULT 'stay@hotel.local';
ALTER TABLE settings ALTER COLUMN address SET DEFAULT 'Station Road, Brahmanbaria, Sirajganj, Bangladesh';

-- Keep the existing site text when old default values are still present.
UPDATE settings SET email = 'stay@hotel.local' WHERE email = 'frontdesk@Demoriverside.com';
UPDATE settings SET address = 'Station Road, Brahmanbaria, Sirajganj, Bangladesh'
WHERE address = 'Station Road, Brahmanbaria, Sirajganj';
UPDATE settings SET phone = '01711-000111' WHERE phone = '';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE settings
    DROP COLUMN IF EXISTS instagram_url,
    DROP COLUMN IF EXISTS facebook_url,
    DROP COLUMN IF EXISTS location_label,
    DROP COLUMN IF EXISTS tagline,
    DROP COLUMN IF EXISTS hero_subtitle,
    DROP COLUMN IF EXISTS hero_title,
    DROP COLUMN IF EXISTS footer_text,
    DROP COLUMN IF EXISTS policies,
    DROP COLUMN IF EXISTS check_out_time,
    DROP COLUMN IF EXISTS check_in_time,
    DROP COLUMN IF EXISTS map_url,
    DROP COLUMN IF EXISTS whatsapp;

ALTER TABLE settings ALTER COLUMN email SET DEFAULT 'frontdesk@Demoriverside.com';
ALTER TABLE settings ALTER COLUMN address SET DEFAULT 'Station Road, Brahmanbaria, Sirajganj';
-- +goose StatementEnd
