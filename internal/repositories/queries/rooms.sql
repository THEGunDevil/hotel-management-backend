-- name: ListRooms :many
SELECT * FROM rooms ORDER BY number ASC;

-- name: GetRoomByID :one
SELECT * FROM rooms WHERE id = $1;

-- name: ListAvailableRooms :many
SELECT r.*
FROM rooms r
WHERE r.status <> 'Maintenance'
  AND r.capacity >= sqlc.arg(guests)::int
  AND NOT EXISTS (
      SELECT 1
      FROM bookings b
      WHERE b.room_id = r.id
        AND b.status IN ('Pending', 'Confirmed', 'Checked-in')
        AND b.check_in < sqlc.arg(check_out)::date
        AND b.check_out > sqlc.arg(check_in)::date
  )
ORDER BY r.price ASC, r.number ASC;

-- name: CreateRoom :one
INSERT INTO rooms (number, type, capacity, price, status, description, image)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: UpdateRoom :one
UPDATE rooms
SET number      = $2,
    type        = $3,
    capacity    = $4,
    price       = $5,
    status      = $6,
    description = $7,
    image       = $8,
    updated_at  = NOW()
WHERE id = $1
RETURNING *;

-- name: UpdateRoomStatus :exec
UPDATE rooms SET status = $2, updated_at = NOW() WHERE id = $1;

-- name: CountActiveBookingsForRoom :one
SELECT COUNT(*) FROM bookings
WHERE room_id = $1 AND status IN ('Pending', 'Confirmed', 'Checked-in');

-- name: HasActiveBookingsForRoom :one
SELECT EXISTS (
    SELECT 1
    FROM bookings
    WHERE room_id = $1
      AND status IN ('Pending', 'Confirmed', 'Checked-in')
);

-- name: DeleteRoom :exec
DELETE FROM rooms
WHERE id = $1;