-- ---- studios (the Fandub Guild Hall) ----

-- name: ListStudios :many
-- Studios that are not archived, with their follower and anime counts.
SELECT f.id, f.slug, f.name, f.avatar_url, f.verified, f.description,
       (SELECT count(*) FROM follows_studio s WHERE s.fandub_id = f.id AND s.active)::bigint AS followers,
       (SELECT count(DISTINCT e.anime_id) FROM episodes e JOIN anime a ON a.id = e.anime_id AND a.archived_at IS NULL
        WHERE e.fandub_id = f.id AND e.status = 'published'
          AND coalesce(e.early_until, e.released_at) <= @now::timestamptz)::bigint AS anime_count
FROM fandubs f
WHERE f.archived_at IS NULL
ORDER BY followers DESC, anime_count DESC, f.name;

-- name: GetStudioBySlug :one
SELECT f.id, f.slug, f.name, f.avatar_url, f.verified, f.description, f.created_at,
       (SELECT count(*) FROM follows_studio s WHERE s.fandub_id = f.id AND s.active)::bigint AS followers
FROM fandubs f
WHERE f.slug = @slug AND f.archived_at IS NULL;

-- name: ListStudioAnime :many
-- Anime the studio dubbed, newest released episode first. Counts only
-- episodes that free users can see now.
SELECT a.id, a.slug, a.title_uz, a.title_ru, a.poster_url, a.kind, a.year, a.status,
       count(*)::bigint AS episodes, max(e.number)::integer AS last_number,
       max(coalesce(e.early_until, e.released_at))::timestamptz AS last_at
FROM episodes e
JOIN anime a ON a.id = e.anime_id AND a.archived_at IS NULL
WHERE e.fandub_id = @fandub_id AND e.status = 'published'
  AND coalesce(e.early_until, e.released_at) <= @now::timestamptz
GROUP BY a.id
ORDER BY last_at DESC, a.id DESC;

-- name: StudioExists :one
SELECT EXISTS (SELECT 1 FROM fandubs WHERE id = @id AND archived_at IS NULL);

-- name: AnimeExists :one
SELECT EXISTS (SELECT 1 FROM anime WHERE id = @id AND archived_at IS NULL);

-- ---- follows ----

-- name: FollowStudio :one
-- Returns true only the first time this user ever follows this studio.
INSERT INTO follows_studio (user_id, fandub_id) VALUES (@user_id, @fandub_id)
ON CONFLICT (user_id, fandub_id) DO UPDATE SET active = true, updated_at = now()
RETURNING (xmax = 0)::boolean AS first;

-- name: UnfollowStudio :exec
UPDATE follows_studio SET active = false, updated_at = now()
WHERE user_id = @user_id AND fandub_id = @fandub_id AND active;

-- name: CountStudioFollowers :one
SELECT count(*) FROM follows_studio WHERE fandub_id = @fandub_id AND active;

-- name: CountUserStudioFollows :one
SELECT count(*) FROM follows_studio WHERE user_id = @user_id AND active;

-- name: FollowsStudio :one
SELECT EXISTS (SELECT 1 FROM follows_studio WHERE user_id = @user_id AND fandub_id = @fandub_id AND active);

-- name: FollowAnime :exec
INSERT INTO follows_anime (user_id, anime_id) VALUES (@user_id, @anime_id) ON CONFLICT DO NOTHING;

-- name: FollowsAnime :one
SELECT EXISTS (SELECT 1 FROM follows_anime WHERE user_id = @user_id AND anime_id = @anime_id);

-- name: UnfollowAnime :exec
DELETE FROM follows_anime WHERE user_id = @user_id AND anime_id = @anime_id;

-- name: CountAnimeFollowers :one
SELECT count(*) FROM follows_anime WHERE anime_id = @anime_id;

-- name: ListFollowedStudios :many
SELECT f.id, f.slug, f.name, f.avatar_url, f.verified
FROM follows_studio s JOIN fandubs f ON f.id = s.fandub_id AND f.archived_at IS NULL
WHERE s.user_id = @user_id AND s.active
ORDER BY s.updated_at DESC;

-- name: ListFollowedAnime :many
SELECT a.id, a.slug, a.title_uz, a.title_ru, a.poster_url
FROM follows_anime fa JOIN anime a ON a.id = fa.anime_id AND a.archived_at IS NULL
WHERE fa.user_id = @user_id
ORDER BY fa.created_at DESC;

-- ---- ratings ----

-- name: UpsertRating :one
-- Returns true when this is the user's first score for the anime.
INSERT INTO ratings (user_id, anime_id, score) VALUES (@user_id, @anime_id, @score)
ON CONFLICT (user_id, anime_id) DO UPDATE SET score = EXCLUDED.score, updated_at = now()
RETURNING (xmax = 0)::boolean AS first;

-- name: AnimeRating :one
SELECT coalesce(avg(score), 0)::float8 AS avg, count(*)::bigint AS count FROM ratings WHERE anime_id = @anime_id;

-- name: UserRating :one
SELECT score FROM ratings WHERE user_id = @user_id AND anime_id = @anime_id;
