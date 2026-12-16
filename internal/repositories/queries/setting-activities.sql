-- name: GetSettings :one
SELECT * FROM settings WHERE id = 1;

-- name: UpdateSettings :one
UPDATE settings
SET hotel_name      = $1,
    phone           = $2,
    email           = $3,
    address         = $4,
    admin_name      = $5,
    admin_email     = $6,
    deposit_percent = $7,
    updated_at      = NOW()
WHERE id = 1
RETURNING *;

-- name: LogActivity :exec
INSERT INTO activities (message) VALUES ($1);

-- name: ListRecentActivities :many
SELECT message FROM activities ORDER BY id DESC LIMIT 30;