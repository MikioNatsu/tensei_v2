-- name: ListComments :many
-- One page of an episode thread, newest first (or most liked), with the
-- author and the viewer's like. Hidden comments show only to their author.
SELECT c.id, c.body, c.ts_seconds, c.spoiler, c.likes, c.created_at, (c.hidden_at IS NOT NULL)::boolean AS hidden,
       u.id AS user_id, u.first_name, u.username, u.level, u.role,
       coalesce(a.loadout, '{}'::jsonb)::jsonb AS loadout,
       EXISTS (SELECT 1 FROM subscriptions s WHERE s.user_id = u.id AND s.tier = 'vip'
               AND s.starts_at <= @now::timestamptz AND s.ends_at > @now::timestamptz) AS vip,
       EXISTS (SELECT 1 FROM comment_likes l WHERE l.comment_id = c.id AND l.user_id = @viewer::bigint AND l.active) AS liked
FROM comments c
JOIN users u ON u.id = c.user_id
LEFT JOIN avatars a ON a.user_id = u.id
WHERE c.anime_id = @anime_id AND c.episode_number = @episode_number AND c.deleted_at IS NULL
  AND u.banned_at IS NULL
  AND (c.hidden_at IS NULL OR c.user_id = @viewer::bigint)
  AND (sqlc.narg('before')::bigint IS NULL OR c.id < sqlc.narg('before')::bigint)
ORDER BY CASE WHEN @top::boolean THEN c.likes END DESC NULLS LAST, c.id DESC
LIMIT @lim;

-- name: CountComments :one
SELECT count(*) FROM comments c JOIN users u ON u.id = c.user_id
WHERE c.anime_id = @anime_id AND c.episode_number = @episode_number AND c.deleted_at IS NULL
  AND c.hidden_at IS NULL AND u.banned_at IS NULL;

-- name: EpisodeNumberExists :one
SELECT EXISTS (SELECT 1 FROM episodes e JOIN anime a ON a.id = e.anime_id
               WHERE e.anime_id = @anime_id AND e.number = @number AND e.status = 'published' AND a.archived_at IS NULL);

-- name: CountUserCommentsSince :one
SELECT count(*) FROM comments WHERE user_id = @user_id AND created_at > @since;

-- name: InsertComment :one
INSERT INTO comments (anime_id, episode_number, user_id, body, ts_seconds, spoiler)
VALUES (@anime_id, @episode_number, @user_id, @body, sqlc.narg('ts_seconds'), @spoiler)
RETURNING id, created_at;

-- name: GetComment :one
SELECT id, anime_id, episode_number, user_id, body, likes, reports, hidden_at, deleted_at, reviewed_at, created_at
FROM comments WHERE id = @id;

-- name: SoftDeleteComment :execrows
UPDATE comments SET deleted_at = now(), deleted_by = @actor
WHERE id = @id AND deleted_at IS NULL;

-- name: UpsertCommentLike :one
-- inserted is true only the first time this user likes the comment.
INSERT INTO comment_likes (comment_id, user_id) VALUES (@comment_id, @user_id)
ON CONFLICT (comment_id, user_id) DO UPDATE SET active = true
WHERE comment_likes.active = false
RETURNING (xmax = 0)::boolean AS inserted;

-- name: DeactivateCommentLike :execrows
UPDATE comment_likes SET active = false WHERE comment_id = @comment_id AND user_id = @user_id AND active;

-- name: AddCommentLikes :one
UPDATE comments SET likes = greatest(likes + @delta::int, 0) WHERE id = @id RETURNING likes;

-- name: InsertCommentReport :execrows
INSERT INTO comment_reports (comment_id, user_id, reason) VALUES (@comment_id, @user_id, @reason)
ON CONFLICT DO NOTHING;

-- name: AddCommentReport :one
-- Counts a report; hides the comment once it has enough, unless a moderator
-- already kept it.
UPDATE comments SET reports = reports + 1,
    hidden_at = CASE WHEN hidden_at IS NULL AND reviewed_at IS NULL AND reports + 1 >= @hide_after::int THEN now() ELSE hidden_at END
WHERE id = @id
RETURNING reports, (hidden_at IS NOT NULL)::boolean AS hidden;

-- name: CountXPEventsSince :one
SELECT count(*) FROM xp_events WHERE user_id = @user_id AND source = @source AND created_at >= @since;

-- Moderation (admin).

-- name: AdminListComments :many
SELECT c.id, c.anime_id, a.slug AS anime_slug, a.title_uz AS anime_title, c.episode_number, c.body, c.ts_seconds,
       c.spoiler, c.likes, c.reports, c.hidden_at, c.deleted_at, c.reviewed_at, c.created_at,
       u.id AS user_id, u.first_name, u.username, u.banned_at
FROM comments c JOIN users u ON u.id = c.user_id JOIN anime a ON a.id = c.anime_id
WHERE (NOT @reported::boolean OR (c.reports > 0 AND c.reviewed_at IS NULL AND c.deleted_at IS NULL))
  AND (sqlc.narg('user_id')::bigint IS NULL OR c.user_id = sqlc.narg('user_id')::bigint)
  AND (sqlc.narg('anime_id')::bigint IS NULL OR c.anime_id = sqlc.narg('anime_id')::bigint)
  AND (@deleted::boolean OR c.deleted_at IS NULL)
  AND (sqlc.narg('before')::bigint IS NULL OR c.id < sqlc.narg('before')::bigint)
ORDER BY c.id DESC
LIMIT @lim;

-- name: ListCommentReports :many
SELECT r.comment_id, r.reason, r.created_at, u.id AS user_id, u.first_name, u.username
FROM comment_reports r JOIN users u ON u.id = r.user_id
WHERE r.comment_id = @comment_id ORDER BY r.created_at;

-- name: KeepComment :execrows
-- A moderator keeps a reported comment: shown again, later reports do not hide it.
UPDATE comments SET hidden_at = NULL, reviewed_at = now() WHERE id = @id AND deleted_at IS NULL;

-- name: RestoreComment :execrows
UPDATE comments SET deleted_at = NULL, deleted_by = NULL WHERE id = @id AND deleted_at IS NOT NULL;

-- News.

-- name: ListNews :many
-- Published posts, pinned first. A future published_at is scheduled, not live.
SELECT n.id, n.slug, n.kind, n.title_uz, n.title_ru, n.summary_uz, n.summary_ru, n.cover_url, n.tags, n.pinned,
       n.published_at::timestamptz AS published_at, a.slug AS anime_slug, a.title_uz AS anime_title_uz, a.title_ru AS anime_title_ru
FROM news_posts n LEFT JOIN anime a ON a.id = n.anime_id
WHERE n.published_at IS NOT NULL AND n.published_at <= @now::timestamptz
  AND (@kind::text = '' OR n.kind = @kind::text)
  AND (@anime_slug::text = '' OR a.slug = @anime_slug::text)
ORDER BY n.pinned DESC, n.published_at DESC, n.id DESC
LIMIT @lim OFFSET @off;

-- name: CountNews :one
SELECT count(*) FROM news_posts n LEFT JOIN anime a ON a.id = n.anime_id
WHERE n.published_at IS NOT NULL AND n.published_at <= @now::timestamptz
  AND (@kind::text = '' OR n.kind = @kind::text)
  AND (@anime_slug::text = '' OR a.slug = @anime_slug::text);

-- name: GetNews :one
SELECT n.id, n.slug, n.kind, n.title_uz, n.title_ru, n.summary_uz, n.summary_ru, n.body_uz, n.body_ru, n.cover_url,
       n.tags, n.source_name, n.source_url, n.pinned, n.published_at::timestamptz AS published_at, n.updated_at,
       a.slug AS anime_slug, a.title_uz AS anime_title_uz, a.title_ru AS anime_title_ru, a.poster_url AS anime_poster
FROM news_posts n LEFT JOIN anime a ON a.id = n.anime_id
WHERE n.slug = @slug AND n.published_at IS NOT NULL AND n.published_at <= @now::timestamptz;

-- name: AdminListNews :many
SELECT n.id, n.slug, n.kind, n.title_uz, n.title_ru, n.pinned, n.published_at, n.updated_at, n.anime_id,
       coalesce(u.first_name, '')::text AS author_name
FROM news_posts n LEFT JOIN users u ON u.id = n.author_id
WHERE (@q::text = '' OR lower(n.title_uz || ' ' || n.title_ru || ' ' || n.slug) LIKE '%' || lower(@q::text) || '%')
ORDER BY coalesce(n.published_at, n.created_at) DESC, n.id DESC
LIMIT @lim OFFSET @off;

-- name: AdminCountNews :one
SELECT count(*) FROM news_posts n
WHERE (@q::text = '' OR lower(n.title_uz || ' ' || n.title_ru || ' ' || n.slug) LIKE '%' || lower(@q::text) || '%');

-- name: AdminGetNews :one
SELECT * FROM news_posts WHERE id = @id;

-- name: InsertNews :one
INSERT INTO news_posts (slug, kind, title_uz, title_ru, summary_uz, summary_ru, body_uz, body_ru, cover_url,
                        anime_id, tags, source_name, source_url, pinned, published_at, author_id)
VALUES (@slug, @kind, @title_uz, @title_ru, @summary_uz, @summary_ru, @body_uz, @body_ru, @cover_url,
        sqlc.narg('anime_id'), @tags, @source_name, @source_url, @pinned, sqlc.narg('published_at'), @author_id)
RETURNING *;

-- name: UpdateNews :one
UPDATE news_posts SET slug = @slug, kind = @kind, title_uz = @title_uz, title_ru = @title_ru,
    summary_uz = @summary_uz, summary_ru = @summary_ru, body_uz = @body_uz, body_ru = @body_ru, cover_url = @cover_url,
    anime_id = sqlc.narg('anime_id'), tags = @tags, source_name = @source_name, source_url = @source_url,
    pinned = @pinned, published_at = sqlc.narg('published_at'), updated_at = now()
WHERE id = @id
RETURNING *;

-- name: DeleteNews :execrows
DELETE FROM news_posts WHERE id = @id;

-- Schedule.

-- name: ListScheduleAnime :many
-- Airing shows whose next episode falls in [from, to).
SELECT a.id, a.slug, a.title_uz, a.title_ru, a.title_original, a.poster_url, a.kind, a.access_tier,
       a.next_episode_number::int AS next_episode_number, a.next_episode_at::timestamptz AS next_episode_at, a.episodes_total
FROM anime a
WHERE a.archived_at IS NULL AND a.next_episode_at >= @from_at::timestamptz AND a.next_episode_at < @to_at::timestamptz
  AND a.next_episode_number IS NOT NULL
ORDER BY a.next_episode_at, a.id;

-- name: ListReleasedBetween :many
-- Episodes released on the site in [from, to), one row per anime and number.
SELECT DISTINCT ON (e.anime_id, e.number) a.id AS anime_id, a.slug, a.title_uz, a.title_ru, a.title_original, a.poster_url,
       a.kind, a.access_tier, e.number, e.released_at::timestamptz AS released_at
FROM episodes e JOIN anime a ON a.id = e.anime_id
WHERE e.status = 'published' AND a.archived_at IS NULL
  AND e.released_at >= @from_at::timestamptz AND e.released_at < @to_at::timestamptz
ORDER BY e.anime_id, e.number, e.released_at;

-- name: ListAiringToSync :many
-- Shows with an AniList id that need fresh airing data: never synced, or
-- airing/announced and synced before stale_before, or past their announced
-- next episode and synced before due_before.
SELECT id, anilist_id::int AS anilist_id FROM anime
WHERE anilist_id IS NOT NULL AND archived_at IS NULL
  AND (airing_synced_at IS NULL
       OR (status IN ('airing', 'announced') AND airing_synced_at < @stale_before::timestamptz)
       OR (next_episode_at IS NOT NULL AND next_episode_at <= @now::timestamptz AND airing_synced_at < @due_before::timestamptz))
ORDER BY airing_synced_at NULLS FIRST, id
LIMIT @lim;

-- name: SetAiring :exec
UPDATE anime SET next_episode_number = sqlc.narg('next_number'), next_episode_at = sqlc.narg('next_at'),
    status = coalesce(sqlc.narg('status')::text, status),
    episodes_total = coalesce(sqlc.narg('episodes_total')::int, episodes_total),
    airing_synced_at = now()
WHERE id = @id;

-- name: MarkAiringSynced :exec
UPDATE anime SET airing_synced_at = now() WHERE id = @id;

-- name: AdminSetNextEpisode :execrows
-- Typed in the admin panel; AniList overwrites it for shows with an AniList id.
UPDATE anime SET next_episode_number = sqlc.narg('next_number'), next_episode_at = sqlc.narg('next_at')
WHERE id = @id AND archived_at IS NULL;
