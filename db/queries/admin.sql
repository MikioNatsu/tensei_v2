-- Admin panel (/api/v1/admin) and studio analytics (/api/v1/studio).

-- ---------------------------------------------------------------- analytics

-- name: BumpDailyCounter :exec
INSERT INTO daily_counters (day, key, n) VALUES (@day, @key, 1)
ON CONFLICT (day, key) DO UPDATE SET n = daily_counters.n + 1;

-- name: StatsDailyActive :many
SELECT day, count(*)::bigint AS n FROM user_days WHERE day >= @since::date GROUP BY day ORDER BY day;

-- name: StatsDailySignups :many
SELECT (created_at AT TIME ZONE 'Asia/Tashkent')::date AS day, count(*)::bigint AS n
FROM users WHERE created_at >= @since::timestamptz GROUP BY 1 ORDER BY 1;

-- name: StatsDailyWatch :many
SELECT day, sum(starts)::bigint AS starts, sum(completes)::bigint AS completes
FROM episode_daily_stats WHERE day >= @since::date GROUP BY day ORDER BY day;

-- name: StatsDailyCounter :many
SELECT day, n FROM daily_counters WHERE key = @key AND day >= @since::date ORDER BY day;

-- name: StatsDailyRevenue :many
SELECT (paid_at AT TIME ZONE 'Asia/Tashkent')::date AS day, sum(amount_som)::bigint AS som,
       count(*)::bigint AS payments
FROM payments WHERE status = 'paid' AND paid_at >= @since::timestamptz GROUP BY 1 ORDER BY 1;

-- name: StatsTotals :one
SELECT
    (SELECT count(*) FROM users)::bigint AS users,
    (SELECT count(*) FROM users WHERE banned_at IS NOT NULL)::bigint AS banned,
    (SELECT count(*) FROM user_tiers t WHERE t.premium_until > @now::timestamptz AND (t.vip_until IS NULL OR t.vip_until <= @now::timestamptz))::bigint AS premium,
    (SELECT count(*) FROM user_tiers t WHERE t.vip_until > @now::timestamptz)::bigint AS vip,
    (SELECT count(*) FROM users WHERE bot_started_at IS NOT NULL AND bot_blocked_at IS NULL)::bigint AS bot_users,
    (SELECT count(*) FROM anime WHERE archived_at IS NULL)::bigint AS anime,
    (SELECT count(*) FROM episodes WHERE status = 'published')::bigint AS episodes,
    (SELECT count(*) FROM episodes WHERE media_state IN ('uploaded', 'processing'))::bigint AS transcoding;

-- name: StatsConversion :one
-- Of the users who signed up since, how many have paid money at least once.
SELECT count(*)::bigint AS signups,
       count(*) FILTER (WHERE EXISTS (
           SELECT 1 FROM payments p WHERE p.user_id = u.id AND p.status = 'paid'))::bigint AS paid
FROM users u WHERE u.created_at >= @since::timestamptz;

-- name: StatsCityAudio :many
-- City sessions by audio A/B group.
SELECT audio_group, count(*)::bigint AS sessions,
       coalesce(avg(seconds), 0)::float8 AS avg_seconds,
       coalesce(percentile_cont(0.5) WITHIN GROUP (ORDER BY seconds), 0)::float8 AS median_seconds
FROM city_sessions WHERE created_at >= @since::timestamptz
GROUP BY audio_group ORDER BY audio_group;

-- name: StatsTopAnime :many
SELECT a.id, a.slug, a.title_uz, a.title_ru,
       sum(s.starts)::bigint AS starts, sum(s.completes)::bigint AS completes
FROM episode_daily_stats s
JOIN episodes e ON e.id = s.episode_id
JOIN anime a ON a.id = e.anime_id
WHERE s.day >= @since::date
GROUP BY a.id
ORDER BY starts DESC, a.id
LIMIT @lim;

-- name: StatsBusyNetworks :many
-- Networks (hashed IPs) that created many guests lately: possible energy farming.
SELECT g.ip_hash, count(*)::bigint AS guests, count(DISTINCT g.cluster_id)::bigint AS clusters,
       array_remove(array_agg(DISTINCT c.user_id), NULL)::bigint[] AS user_ids,
       max(g.created_at)::timestamptz AS last_at
FROM guests g JOIN guest_clusters c ON c.id = g.cluster_id
WHERE g.created_at >= @since::timestamptz AND g.ip_hash <> ''
GROUP BY g.ip_hash
HAVING count(*) >= @min_guests::int
ORDER BY guests DESC
LIMIT @lim;

-- ---------------------------------------------------------------- catalog

-- name: AdminListAnime :many
SELECT a.id, a.slug, a.title_uz, a.title_ru, a.poster_url, a.kind, a.status, a.year, a.access_tier,
       a.archived_at, a.updated_at,
       (SELECT count(*) FROM episodes e WHERE e.anime_id = a.id)::bigint AS episodes,
       (SELECT count(*) FROM episodes e WHERE e.anime_id = a.id AND e.status = 'published')::bigint AS published,
       count(*) OVER () AS total
FROM anime a
WHERE (sqlc.narg(q)::text IS NULL OR a.search_text LIKE '%' || lower(sqlc.narg(q)::text) || '%'
       OR a.slug LIKE '%' || lower(sqlc.narg(q)::text) || '%' OR a.id::text = sqlc.narg(q)::text)
  AND (@archived::boolean OR a.archived_at IS NULL)
ORDER BY a.updated_at DESC, a.id DESC
LIMIT @lim OFFSET @off;

-- name: AdminGetAnime :one
SELECT * FROM anime WHERE id = $1;

-- name: AdminCreateAnime :one
INSERT INTO anime (slug, title_uz, title_ru, title_original, synopsis_uz, synopsis_ru, poster_url, banner_url,
                   kind, status, year, season, episodes_total, age_rating, score, access_tier, mal_id, anilist_id)
VALUES (@slug, @title_uz, @title_ru, @title_original, @synopsis_uz, @synopsis_ru, @poster_url, @banner_url,
        @kind, @status, sqlc.narg(year), sqlc.narg(season), sqlc.narg(episodes_total), @age_rating,
        sqlc.narg(score), @access_tier, sqlc.narg(mal_id), sqlc.narg(anilist_id))
RETURNING *;

-- name: AdminUpdateAnime :one
UPDATE anime SET
    slug = @slug, title_uz = @title_uz, title_ru = @title_ru, title_original = @title_original,
    synopsis_uz = @synopsis_uz, synopsis_ru = @synopsis_ru, poster_url = @poster_url, banner_url = @banner_url,
    kind = @kind, status = @status, year = sqlc.narg(year), season = sqlc.narg(season),
    episodes_total = sqlc.narg(episodes_total), age_rating = @age_rating, score = sqlc.narg(score),
    access_tier = @access_tier, mal_id = sqlc.narg(mal_id), anilist_id = sqlc.narg(anilist_id),
    updated_at = now()
WHERE id = @id
RETURNING *;

-- name: AdminSetAnimeArchived :execrows
UPDATE anime SET archived_at = CASE WHEN @archived::boolean THEN coalesce(archived_at, now()) END, updated_at = now()
WHERE id = @id;

-- name: ClearAnimeGenres :exec
DELETE FROM anime_genres WHERE anime_id = $1;

-- name: AddAnimeGenres :exec
INSERT INTO anime_genres (anime_id, genre_id)
SELECT @anime_id::bigint, g.id FROM genres g WHERE g.id = ANY (@genre_ids::int[])
ON CONFLICT DO NOTHING;

-- name: AdminCreateGenre :one
INSERT INTO genres (slug, name_uz, name_ru) VALUES (@slug, @name_uz, @name_ru) RETURNING *;

-- name: AdminUpdateGenre :one
UPDATE genres SET slug = @slug, name_uz = @name_uz, name_ru = @name_ru WHERE id = @id RETURNING *;

-- name: AdminListEpisodes :many
SELECT e.*, f.name AS fandub_name
FROM episodes e LEFT JOIN fandubs f ON f.id = e.fandub_id
WHERE e.anime_id = $1
ORDER BY e.number, f.name NULLS FIRST, e.id;

-- name: AdminGetEpisode :one
SELECT * FROM episodes WHERE id = $1;

-- name: AdminGetEpisodeForUpdate :one
SELECT * FROM episodes WHERE id = $1 FOR UPDATE;

-- name: AdminCreateEpisode :one
INSERT INTO episodes (anime_id, fandub_id, number, title, hls_url, duration_seconds, op_start, op_end, ed_start,
                      status, released_at, early_until, media_state)
VALUES (@anime_id, sqlc.narg(fandub_id), @number, @title, @hls_url, @duration_seconds, sqlc.narg(op_start),
        sqlc.narg(op_end), sqlc.narg(ed_start), @status, sqlc.narg(released_at), sqlc.narg(early_until), @media_state)
RETURNING *;

-- name: AdminUpdateEpisode :one
UPDATE episodes SET
    fandub_id = sqlc.narg(fandub_id), number = @number, title = @title, hls_url = @hls_url,
    duration_seconds = @duration_seconds, op_start = sqlc.narg(op_start), op_end = sqlc.narg(op_end),
    ed_start = sqlc.narg(ed_start), status = @status, released_at = sqlc.narg(released_at),
    early_until = sqlc.narg(early_until), media_state = @media_state, updated_at = now()
WHERE id = @id
RETURNING *;

-- name: AdminDeleteEpisode :execrows
-- Only episodes nobody could watch yet.
DELETE FROM episodes WHERE id = $1 AND status <> 'published';

-- name: SetEpisodeSource :exec
UPDATE episodes SET source_key = @source_key, media_state = 'uploaded', media_error = '', updated_at = now()
WHERE id = @id;

-- name: SetEpisodeMediaState :exec
UPDATE episodes SET media_state = @media_state, media_error = @media_error, updated_at = now() WHERE id = @id;

-- name: SetEpisodeMedia :exec
UPDATE episodes SET hls_url = @hls_url, duration_seconds = @duration_seconds, media_state = 'ready',
                    media_error = '', updated_at = now()
WHERE id = @id;

-- ---------------------------------------------------------------- studios

-- name: AdminListFandubs :many
SELECT f.*,
       (SELECT count(*) FROM episodes e WHERE e.fandub_id = f.id)::bigint AS episodes,
       (SELECT count(*) FROM fandub_members m WHERE m.fandub_id = f.id)::bigint AS members
FROM fandubs f
ORDER BY f.archived_at NULLS FIRST, f.name;

-- name: GetFandub :one
SELECT * FROM fandubs WHERE id = $1;

-- name: AdminCreateFandub :one
INSERT INTO fandubs (slug, name, avatar_url, verified, description)
VALUES (@slug, @name, @avatar_url, @verified, @description)
RETURNING *;

-- name: AdminUpdateFandub :one
UPDATE fandubs SET slug = @slug, name = @name, avatar_url = @avatar_url, verified = @verified,
                   description = @description,
                   archived_at = CASE WHEN @archived::boolean THEN coalesce(archived_at, now()) END
WHERE id = @id
RETURNING *;

-- name: ListFandubMembers :many
SELECT m.role, m.created_at, u.id AS user_id, u.tg_id, u.username, u.first_name, u.last_name, u.photo_url
FROM fandub_members m JOIN users u ON u.id = m.user_id
WHERE m.fandub_id = $1
ORDER BY CASE m.role WHEN 'owner' THEN 0 WHEN 'editor' THEN 1 ELSE 2 END, m.created_at;

-- name: UpsertFandubMember :exec
INSERT INTO fandub_members (fandub_id, user_id, role) VALUES (@fandub_id, @user_id, @role)
ON CONFLICT (fandub_id, user_id) DO UPDATE SET role = EXCLUDED.role;

-- name: DeleteFandubMember :execrows
DELETE FROM fandub_members WHERE fandub_id = @fandub_id AND user_id = @user_id;

-- name: GetFandubMemberRole :one
SELECT role FROM fandub_members WHERE fandub_id = @fandub_id AND user_id = @user_id;

-- name: ListUserFandubs :many
-- Studios a user belongs to; admins see every studio (is_admin).
SELECT f.id, f.slug, f.name, f.avatar_url, f.verified,
       coalesce(m.role, 'viewer')::text AS member_role
FROM fandubs f LEFT JOIN fandub_members m ON m.fandub_id = f.id AND m.user_id = @user_id
WHERE f.archived_at IS NULL AND (m.user_id IS NOT NULL OR @is_admin::boolean)
ORDER BY f.name;

-- name: StudioDaily :many
SELECT s.day, sum(s.starts)::bigint AS starts, sum(s.completes)::bigint AS completes
FROM episode_daily_stats s JOIN episodes e ON e.id = s.episode_id
WHERE e.fandub_id = @fandub_id AND s.day >= @since::date
GROUP BY s.day ORDER BY s.day;

-- name: StudioEpisodes :many
SELECT e.id, e.number, e.title, e.status, e.media_state, e.released_at, e.duration_seconds,
       a.id AS anime_id, a.slug AS anime_slug, a.title_uz, a.title_ru,
       coalesce(sum(s.starts) FILTER (WHERE s.day >= @since::date), 0)::bigint AS starts_period,
       coalesce(sum(s.completes) FILTER (WHERE s.day >= @since::date), 0)::bigint AS completes_period,
       coalesce(sum(s.starts), 0)::bigint AS starts_total,
       coalesce(sum(s.completes), 0)::bigint AS completes_total
FROM episodes e
JOIN anime a ON a.id = e.anime_id
LEFT JOIN episode_daily_stats s ON s.episode_id = e.id
WHERE e.fandub_id = @fandub_id
GROUP BY e.id, a.id
ORDER BY starts_period DESC, e.released_at DESC NULLS FIRST, e.id DESC
LIMIT 500;

-- name: StudioViewers :one
-- Distinct signed-in viewers of a studio's episodes (all time and since).
SELECT count(DISTINCT w.user_id)::bigint AS viewers,
       count(DISTINCT w.user_id) FILTER (WHERE w.updated_at >= @since::timestamptz)::bigint AS viewers_period
FROM watch_progress w JOIN episodes e ON e.id = w.episode_id
WHERE e.fandub_id = @fandub_id;

-- ---------------------------------------------------------------- users

-- name: AdminSearchUsers :many
SELECT u.id, u.tg_id, u.username, u.first_name, u.last_name, u.photo_url, u.role, u.level,
       u.created_at, u.last_seen_at, u.banned_at, count(*) OVER () AS total
FROM users u
WHERE (sqlc.narg(q)::text IS NULL
       OR u.id::text = sqlc.narg(q)::text OR u.tg_id::text = sqlc.narg(q)::text
       OR lower(u.username) LIKE lower(ltrim(sqlc.narg(q)::text, '@')) || '%'
       OR lower(u.first_name || ' ' || u.last_name) LIKE '%' || lower(sqlc.narg(q)::text) || '%')
  AND (sqlc.narg(role)::text IS NULL OR u.role = sqlc.narg(role)::text)
  AND (NOT @banned::boolean OR u.banned_at IS NOT NULL)
ORDER BY u.id DESC
LIMIT @lim OFFSET @off;

-- name: BanUser :exec
UPDATE users SET banned_at = coalesce(banned_at, now()), ban_reason = @reason WHERE id = @id;

-- name: UnbanUser :exec
UPDATE users SET banned_at = NULL, ban_reason = '' WHERE id = $1;

-- name: AdminUserCounts :one
SELECT (SELECT count(*) FROM watch_progress w WHERE w.user_id = @id)::bigint AS started,
       (SELECT count(*) FROM watch_progress w WHERE w.user_id = @id AND w.completed_at IS NOT NULL)::bigint AS completed,
       (SELECT count(*) FROM user_items i WHERE i.user_id = @id)::bigint AS items,
       (SELECT count(*) FROM referrals r WHERE r.inviter_id = @id)::bigint AS invited,
       (SELECT count(*) FROM referrals r WHERE r.inviter_id = @id AND r.status = 'qualified')::bigint AS qualified,
       (SELECT count(*) FROM guests g JOIN guest_clusters c ON c.id = g.cluster_id WHERE c.user_id = @id)::bigint AS guests;

-- name: AdminUserPayments :many
SELECT * FROM payments WHERE user_id = $1 ORDER BY id DESC LIMIT 20;

-- name: AdminUserSubscriptions :many
SELECT * FROM subscriptions WHERE user_id = $1 ORDER BY id DESC LIMIT 20;

-- name: AdminListPayments :many
SELECT p.id, p.user_id, p.kind, p.plan_key, p.amount_som, p.crystals, p.tier, p.months, p.status,
       p.order_id, p.ext_id, p.paid_at, p.created_at, u.username, u.first_name, u.tg_id,
       count(*) OVER () AS total
FROM payments p JOIN users u ON u.id = p.user_id
WHERE (sqlc.narg(status)::text IS NULL OR p.status = sqlc.narg(status)::text)
  AND (sqlc.narg(user_id)::bigint IS NULL OR p.user_id = sqlc.narg(user_id)::bigint)
ORDER BY p.id DESC
LIMIT @lim OFFSET @off;

-- name: AdminSumPayments :one
SELECT coalesce(sum(amount_som) FILTER (WHERE status = 'paid' AND paid_at >= @since::timestamptz), 0)::bigint AS som_period,
       count(*) FILTER (WHERE status = 'paid' AND paid_at >= @since::timestamptz)::bigint AS paid_period,
       count(*) FILTER (WHERE status = 'pending')::bigint AS pending
FROM payments;

-- ---------------------------------------------------------------- economy config

-- name: ListConfigLog :many
SELECT l.id, l.key, l.old_value, l.new_value, l.actor_id, l.created_at, u.username, u.first_name
FROM economy_config_log l LEFT JOIN users u ON u.id = l.actor_id
WHERE (sqlc.narg(key)::text IS NULL OR l.key = sqlc.narg(key)::text)
ORDER BY l.id DESC
LIMIT @lim;

-- ---------------------------------------------------------------- quests

-- name: AdminListQuests :many
SELECT q.*,
       (SELECT count(*) FROM user_quests uq WHERE uq.quest_id = q.id AND uq.claimed_at IS NOT NULL)::bigint AS claimed
FROM quests q
ORDER BY CASE q.kind WHEN 'daily' THEN 0 WHEN 'weekly' THEN 1 WHEN 'chain' THEN 2 ELSE 3 END, q.step, q.id;

-- name: AdminGetQuest :one
SELECT * FROM quests WHERE id = $1;

-- name: AdminCreateQuest :one
INSERT INTO quests (key, kind, category, type, goal, step, reward, title_uz, title_ru, story_uz, story_ru,
                    active, starts_at, ends_at)
VALUES (@key, @kind, @category, @type, @goal, @step, @reward, @title_uz, @title_ru, @story_uz, @story_ru,
        @active, sqlc.narg(starts_at), sqlc.narg(ends_at))
RETURNING *;

-- name: AdminUpdateQuest :one
UPDATE quests SET kind = @kind, category = @category, type = @type, goal = @goal, step = @step, reward = @reward,
                  title_uz = @title_uz, title_ru = @title_ru, story_uz = @story_uz, story_ru = @story_ru,
                  active = @active, starts_at = sqlc.narg(starts_at), ends_at = sqlc.narg(ends_at)
WHERE id = @id
RETURNING *;

-- ---------------------------------------------------------------- shop

-- name: AdminListItems :many
SELECT i.*,
       (SELECT count(*) FROM user_items u WHERE u.item_id = i.id)::bigint AS owners
FROM items i
ORDER BY i.slot, i.sort, i.id;

-- name: AdminGetItem :one
SELECT * FROM items WHERE id = $1;

-- name: AdminCreateItem :one
INSERT INTO items (key, slot, rarity, name_uz, name_ru, source, permanent, shard_ok, level_req,
                   price_neon, price_crystals, assets, sort, active)
VALUES (@key, @slot, @rarity, @name_uz, @name_ru, @source, @permanent, @shard_ok, sqlc.narg(level_req),
        sqlc.narg(price_neon), sqlc.narg(price_crystals), @assets, @sort, @active)
RETURNING *;

-- name: AdminUpdateItem :one
UPDATE items SET slot = @slot, rarity = @rarity, name_uz = @name_uz, name_ru = @name_ru, source = @source,
                 permanent = @permanent, shard_ok = @shard_ok, level_req = sqlc.narg(level_req),
                 price_neon = sqlc.narg(price_neon), price_crystals = sqlc.narg(price_crystals),
                 assets = @assets, sort = @sort, active = @active
WHERE id = @id
RETURNING *;

-- name: AdminListRotation :many
SELECT r.slot, i.* FROM shop_rotation r JOIN items i ON i.id = r.item_id WHERE r.week = $1 ORDER BY r.slot;

-- name: ClearRotation :exec
DELETE FROM shop_rotation WHERE week = $1;

-- ---------------------------------------------------------------- sponsor clips

-- name: AdminListSponsorClips :many
SELECT c.*,
       (SELECT count(*) FROM sponsor_views v WHERE v.clip_id = c.id)::bigint AS views,
       (SELECT count(*) FROM sponsor_views v WHERE v.clip_id = c.id AND v.credited_at IS NOT NULL)::bigint AS credited,
       (SELECT count(*) FROM sponsor_views v WHERE v.clip_id = c.id AND v.clicked_at IS NOT NULL)::bigint AS clicks,
       (SELECT count(*) FROM sponsor_views v WHERE v.clip_id = c.id AND v.started_at >= @today::timestamptz)::bigint AS views_today
FROM sponsor_clips c
ORDER BY c.active DESC, c.id DESC;

-- name: AdminCreateSponsorClip :one
INSERT INTO sponsor_clips (title, video_url, link_url, duration_seconds, daily_cap, impressions_target,
                           starts_at, ends_at, active)
VALUES (@title, @video_url, @link_url, @duration_seconds, @daily_cap, @impressions_target,
        @starts_at, sqlc.narg(ends_at), @active)
RETURNING *;

-- name: AdminUpdateSponsorClip :one
UPDATE sponsor_clips SET title = @title, video_url = @video_url, link_url = @link_url,
                         duration_seconds = @duration_seconds, daily_cap = @daily_cap,
                         impressions_target = @impressions_target, starts_at = @starts_at,
                         ends_at = sqlc.narg(ends_at), active = @active
WHERE id = @id
RETURNING *;

-- ---------------------------------------------------------------- audit

-- name: AdminListAudit :many
SELECT a.id, a.actor_id, a.action, a.target_type, a.target_id, a.payload, a.created_at,
       u.username AS actor_username, u.first_name AS actor_name
FROM audit_log a LEFT JOIN users u ON u.id = a.actor_id
WHERE (sqlc.narg(actor_id)::bigint IS NULL OR a.actor_id = sqlc.narg(actor_id)::bigint)
  AND (sqlc.narg(target_type)::text IS NULL OR a.target_type = sqlc.narg(target_type)::text)
  AND (sqlc.narg(target_id)::text IS NULL OR a.target_id = sqlc.narg(target_id)::text)
  AND (sqlc.narg(action)::text IS NULL OR a.action LIKE sqlc.narg(action)::text || '%')
  AND (@before_id::bigint = 0 OR a.id < @before_id::bigint)
ORDER BY a.id DESC
LIMIT @lim;

-- name: GetUserByUsername :one
SELECT * FROM users WHERE lower(username) = lower(@username::text) ORDER BY id LIMIT 1;

-- name: AdminUserFandubs :many
SELECT f.id, f.slug, f.name, m.role FROM fandub_members m JOIN fandubs f ON f.id = m.fandub_id
WHERE m.user_id = $1 ORDER BY f.name;

-- name: SetRotationSlot :exec
INSERT INTO shop_rotation (week, slot, item_id) VALUES (@week, @slot, @item_id);
