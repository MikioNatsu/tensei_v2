-- name: PickSponsorClip :one
-- A clip that is live and under its caps, the least shown today first.
SELECT c.*
FROM sponsor_clips c
WHERE c.active AND c.starts_at <= @now AND (c.ends_at IS NULL OR c.ends_at > @now)
  AND (c.daily_cap = 0 OR (SELECT count(*) FROM sponsor_views v WHERE v.clip_id = c.id AND v.started_at >= @day_start) < c.daily_cap)
  AND (c.impressions_target = 0 OR (SELECT count(*) FROM sponsor_views v WHERE v.clip_id = c.id AND v.credited_at IS NOT NULL) < c.impressions_target)
ORDER BY (SELECT count(*) FROM sponsor_views v WHERE v.clip_id = c.id AND v.started_at >= @day_start), random()
LIMIT 1;

-- name: InsertSponsorView :one
INSERT INTO sponsor_views (clip_id, user_id, guest_cluster_id, token, started_at)
VALUES (@clip_id, sqlc.narg(user_id), sqlc.narg(guest_cluster_id), @token, @started_at)
RETURNING *;

-- name: GetSponsorViewForUpdate :one
SELECT v.*, c.duration_seconds, c.link_url
FROM sponsor_views v JOIN sponsor_clips c ON c.id = v.clip_id
WHERE v.token = $1
FOR UPDATE OF v;

-- name: CreditSponsorView :exec
UPDATE sponsor_views SET credited_at = @credited_at WHERE id = @id;

-- name: ClickSponsorView :one
UPDATE sponsor_views SET clicked_at = COALESCE(clicked_at, now())
WHERE token = $1
RETURNING clip_id;

-- name: CountSponsorCredits :one
-- Credited clips of one owner since a time (the daily limit).
SELECT count(*) FROM sponsor_views
WHERE credited_at >= @since
  AND (user_id = sqlc.narg(user_id) OR guest_cluster_id = sqlc.narg(guest_cluster_id));

-- name: GetSponsorClip :one
SELECT * FROM sponsor_clips WHERE id = $1;
