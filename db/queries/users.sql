-- name: UpsertTelegramUser :one
-- Creates the user on first Telegram login, refreshes profile fields afterwards.
INSERT INTO users (tg_id, username, first_name, last_name, photo_url, last_seen_at)
VALUES (@tg_id, sqlc.narg(username), @first_name, @last_name, @photo_url, now())
ON CONFLICT (tg_id) DO UPDATE SET
    username     = EXCLUDED.username,
    first_name   = EXCLUDED.first_name,
    last_name    = EXCLUDED.last_name,
    photo_url    = CASE WHEN EXCLUDED.photo_url <> '' THEN EXCLUDED.photo_url ELSE users.photo_url END, -- the bot has no photo
    last_seen_at = now()
RETURNING *, (xmax = 0) AS created;

-- name: GetUser :one
SELECT * FROM users WHERE id = $1;

-- name: GetUserByTgID :one
SELECT * FROM users WHERE tg_id = $1;

-- name: GetUserRole :one
-- Current role and whether the account may act (not banned).
SELECT role, (banned_at IS NULL)::boolean AS active FROM users WHERE id = $1;

-- name: SetUserRole :exec
UPDATE users SET role = @role WHERE id = @id;
