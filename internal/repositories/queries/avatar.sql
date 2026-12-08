-- name: UpdateAvatar :exec
UPDATE users
SET avatar_url = $2
WHERE id = $1
RETURNING avatar_url;
