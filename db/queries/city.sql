-- name: InsertCityVisit :one
-- No row when this building was already visited today.
INSERT INTO city_visits (user_id, day, building) VALUES (@user_id, @day, @building)
ON CONFLICT DO NOTHING
RETURNING building;

-- name: ListCityVisits :many
SELECT building FROM city_visits WHERE user_id = @user_id AND day = @day ORDER BY visited_at;

-- name: InsertCitySession :exec
INSERT INTO city_sessions (user_id, guest_id, audio_group, seconds) VALUES (@user_id, @guest_id, @audio_group, @seconds);

-- name: ListGhosts :many
-- Recently active users for the City, newest first.
SELECT u.id, u.first_name, u.level, coalesce(a.loadout, '{}'::jsonb)::jsonb AS loadout,
       EXISTS (SELECT 1 FROM subscriptions s WHERE s.user_id = u.id AND s.tier = 'vip'
               AND s.starts_at <= @now::timestamptz AND s.ends_at > @now::timestamptz) AS vip
FROM users u LEFT JOIN avatars a ON a.user_id = u.id
WHERE u.last_seen_at > @since::timestamptz AND u.id <> @viewer AND u.banned_at IS NULL
ORDER BY u.last_seen_at DESC
LIMIT @lim;

-- name: TouchUserSeen :exec
-- At most one write per user every few minutes.
UPDATE users SET last_seen_at = now()
WHERE id = $1 AND (last_seen_at IS NULL OR last_seen_at < now() - interval '5 minutes');
