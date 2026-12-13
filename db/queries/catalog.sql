-- name: ListGenres :many
SELECT * FROM genres ORDER BY name_uz;

-- name: ListAnime :many
-- Catalog listing. Every filter is optional (NULL = any).
SELECT a.id, a.slug, a.title_uz, a.title_ru, a.title_original, a.poster_url, a.kind, a.status,
       a.year, a.season, a.episodes_total, a.score, a.access_tier, a.views,
       count(*) OVER () AS total
FROM anime a
WHERE a.archived_at IS NULL
  AND (sqlc.narg(genre)::text IS NULL OR EXISTS (
        SELECT 1 FROM anime_genres ag JOIN genres g ON g.id = ag.genre_id
        WHERE ag.anime_id = a.id AND g.slug = sqlc.narg(genre)::text))
  AND (sqlc.narg(kind)::text IS NULL OR a.kind = sqlc.narg(kind)::text)
  AND (sqlc.narg(status)::text IS NULL OR a.status = sqlc.narg(status)::text)
  AND (sqlc.narg(year)::int IS NULL OR a.year = sqlc.narg(year)::int)
  AND (sqlc.narg(q)::text IS NULL OR a.search_text % lower(sqlc.narg(q)::text)
       OR a.search_text LIKE '%' || lower(sqlc.narg(q)::text) || '%')
ORDER BY
  CASE WHEN @sort::text = 'score' THEN a.score END DESC NULLS LAST,
  CASE WHEN @sort::text = 'popular' THEN a.views END DESC,
  CASE WHEN @sort::text = 'relevance' AND sqlc.narg(q)::text IS NOT NULL
       THEN similarity(a.search_text, lower(sqlc.narg(q)::text)) END DESC,
  a.created_at DESC, a.id DESC
LIMIT @lim OFFSET @off;

-- name: GetAnimeBySlug :one
SELECT * FROM anime WHERE slug = $1 AND archived_at IS NULL;

-- name: GetAnimeGenres :many
SELECT g.* FROM genres g JOIN anime_genres ag ON ag.genre_id = g.id WHERE ag.anime_id = $1 ORDER BY g.name_uz;

-- name: ListAnimeEpisodes :many
-- Published episodes of an anime, every dub, with the studio name.
SELECT e.id, e.number, e.title, e.fandub_id, f.slug AS fandub_slug, f.name AS fandub_name,
       e.duration_seconds, e.released_at, e.early_until
FROM episodes e LEFT JOIN fandubs f ON f.id = e.fandub_id
WHERE e.anime_id = $1 AND e.status = 'published'
ORDER BY e.number, f.name NULLS FIRST;

-- name: LatestEpisodes :many
-- Newest published episodes for the home page, one row per anime+number
-- (the first dub released), newest first.
SELECT * FROM (
    SELECT DISTINCT ON (e.anime_id, e.number)
           e.id, e.anime_id, e.number, e.released_at, e.early_until,
           a.slug, a.title_uz, a.title_ru, a.poster_url, a.access_tier
    FROM episodes e JOIN anime a ON a.id = e.anime_id
    WHERE e.status = 'published' AND a.archived_at IS NULL AND e.released_at IS NOT NULL
    ORDER BY e.anime_id, e.number, e.released_at
) latest
ORDER BY released_at DESC, anime_id, number
LIMIT @lim;

-- name: GetEpisode :one
SELECT e.*, a.slug AS anime_slug, a.access_tier, a.archived_at AS anime_archived_at
FROM episodes e JOIN anime a ON a.id = e.anime_id
WHERE e.id = $1;

-- name: NextEpisodeNumber :one
-- The next published episode number after n (any dub), preferring the same dub.
SELECT e.id FROM episodes e
WHERE e.anime_id = @anime_id AND e.number > @number AND e.status = 'published'
ORDER BY e.number, (e.fandub_id IS NOT DISTINCT FROM sqlc.narg(fandub_id)::bigint) DESC
LIMIT 1;

-- name: IncrementAnimeViews :exec
UPDATE anime SET views = views + 1 WHERE id = $1;
