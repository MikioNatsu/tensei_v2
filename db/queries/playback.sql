-- name: ActiveUserUnlock :one
SELECT * FROM episode_unlocks
WHERE user_id = @user_id AND anime_id = @anime_id AND number = @number AND expires_at > @now
ORDER BY expires_at DESC LIMIT 1;

-- name: ActiveGuestUnlock :one
SELECT * FROM episode_unlocks
WHERE guest_cluster_id = @guest_cluster_id AND anime_id = @anime_id AND number = @number AND expires_at > @now
ORDER BY expires_at DESC LIMIT 1;

-- name: InsertUnlock :one
INSERT INTO episode_unlocks (user_id, guest_cluster_id, anime_id, number, via, cost, unlocked_at, expires_at)
VALUES (sqlc.narg(user_id), sqlc.narg(guest_cluster_id), @anime_id, @number, @via, @cost, @unlocked_at, @expires_at)
RETURNING *;

-- name: UpsertProgress :one
INSERT INTO watch_progress (user_id, episode_id, anime_id, position_seconds, duration_seconds, completed_at, updated_at)
VALUES (@user_id, @episode_id, @anime_id, @position_seconds, @duration_seconds, sqlc.narg(completed_at), now())
ON CONFLICT (user_id, episode_id) DO UPDATE SET
    position_seconds = EXCLUDED.position_seconds,
    duration_seconds = GREATEST(watch_progress.duration_seconds, EXCLUDED.duration_seconds),
    completed_at     = COALESCE(watch_progress.completed_at, EXCLUDED.completed_at),
    updated_at       = now()
RETURNING *, (xmax = 0) AS created;

-- name: ContinueWatching :many
-- Latest progress per anime, most recently watched first.
SELECT * FROM (
    SELECT DISTINCT ON (p.anime_id)
           p.episode_id, p.anime_id, p.position_seconds, p.duration_seconds, p.completed_at, p.updated_at,
           e.number, a.slug, a.title_uz, a.title_ru, a.poster_url
    FROM watch_progress p
    JOIN episodes e ON e.id = p.episode_id
    JOIN anime a ON a.id = p.anime_id
    WHERE p.user_id = @user_id AND a.archived_at IS NULL
    ORDER BY p.anime_id, p.updated_at DESC
) latest
ORDER BY updated_at DESC
LIMIT @lim;

-- name: ListActiveUnlocks :many
-- Episode numbers of one anime that the owner has open right now.
SELECT number, max(expires_at)::timestamptz AS expires_at
FROM episode_unlocks
WHERE anime_id = @anime_id AND expires_at > @now
  AND (user_id = sqlc.narg(user_id) OR guest_cluster_id = sqlc.narg(guest_cluster_id))
GROUP BY number;

-- name: GetProgress :one
SELECT * FROM watch_progress WHERE user_id = @user_id AND episode_id = @episode_id;
