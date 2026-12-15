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
-- last_seen_at moves at most every few minutes; the Tashkent day is marked
-- active once (admin DAU). The data-modifying CTE always runs.
WITH seen AS (
    UPDATE users SET last_seen_at = now()
    WHERE id = @id::bigint AND (last_seen_at IS NULL OR last_seen_at < now() - interval '5 minutes')
    RETURNING id
)
INSERT INTO user_days (day, user_id)
SELECT d.day, @id::bigint FROM (SELECT (now() AT TIME ZONE 'Asia/Tashkent')::date AS day) d
WHERE NOT EXISTS (SELECT 1 FROM user_days x WHERE x.day = d.day AND x.user_id = @id::bigint)
ON CONFLICT DO NOTHING;
