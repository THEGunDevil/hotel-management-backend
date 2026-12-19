-- name: LogActivity :exec
INSERT INTO activities (message) VALUES ($1);

-- name: ListRecentActivities :many
SELECT message FROM activities ORDER BY id DESC LIMIT 30;
