-- name: ListGuests :many
SELECT * FROM guests ORDER BY created_at DESC;

-- name: GetGuestByPhone :one
SELECT * FROM guests WHERE phone = $1;

-- name: UpsertGuestByPhone :one
INSERT INTO guests (name, phone, email, address)
VALUES ($1, $2, $3, $4)
ON CONFLICT (phone) DO UPDATE
SET name       = EXCLUDED.name,
    email      = COALESCE(NULLIF(EXCLUDED.email, ''), guests.email),
    address    = COALESCE(NULLIF(EXCLUDED.address, ''), guests.address),
    updated_at = NOW()
RETURNING *;

-- name: UpdateGuest :one
UPDATE guests
SET name       = $2,
    phone      = $3,
    email      = $4,
    address    = $5,
    updated_at = NOW()
WHERE id = $1
RETURNING *;

-- name: GetGuestByID :one
SELECT * FROM guests WHERE id = $1;

-- name: CreateGuest :one
INSERT INTO guests (name, phone, email, address)
VALUES ($1, $2, $3, $4)
RETURNING *;