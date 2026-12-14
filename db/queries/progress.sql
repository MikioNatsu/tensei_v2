-- name: InsertXPEvent :one
-- No row when idem_key was used before (the XP was granted already).
INSERT INTO xp_events (user_id, source, base, amount, ref, idem_key)
VALUES (@user_id, @source, @base, @amount, @ref, @idem_key)
ON CONFLICT (idem_key) DO NOTHING
RETURNING id;

-- name: AddUserXP :one
UPDATE users SET total_xp = total_xp + @amount WHERE id = @id
RETURNING total_xp, level;

-- name: SetUserLevel :exec
UPDATE users SET level = @level WHERE id = @id AND level < @level;

-- name: RaiseEnergyBonusMax :exec
UPDATE wallets SET energy_bonus_max = @bonus, updated_at = now()
WHERE user_id = @user_id AND energy_bonus_max < @bonus;

-- name: AddWalletShards :one
-- Changes shards by delta; no row when the balance would go below zero.
UPDATE wallets SET shards = shards + @delta, updated_at = now()
WHERE user_id = @user_id AND shards + @delta >= 0
RETURNING shards;

-- name: SumLedgerSince :one
-- Total of one reason a user got since a time (daily caps on amounts).
SELECT coalesce(sum(delta), 0)::bigint FROM ledger
WHERE user_id = @user_id AND currency = @currency AND reason = @reason AND created_at >= @since;

-- name: CountCompletedEpisodes :one
-- Distinct episodes (anime + number, any dub) a user completed.
SELECT count(DISTINCT (e.anime_id, e.number))::int
FROM watch_progress p JOIN episodes e ON e.id = p.episode_id
WHERE p.user_id = @user_id AND p.completed_at IS NOT NULL;

-- name: AnimeCompletion :one
-- Released episode numbers of an anime vs the ones this user completed.
SELECT a.status,
       (SELECT count(DISTINCT e.number) FROM episodes e
        WHERE e.anime_id = a.id AND e.status = 'published' AND e.released_at <= @now::timestamptz)::int AS released,
       (SELECT count(DISTINCT e.number) FROM watch_progress p JOIN episodes e ON e.id = p.episode_id
        WHERE p.user_id = @user_id AND p.anime_id = a.id AND p.completed_at IS NOT NULL
          AND e.status = 'published' AND e.released_at <= @now::timestamptz)::int AS completed
FROM anime a WHERE a.id = @anime_id;

-- name: CountNewGenres :one
-- Genres of an anime the user completed no other episode of since a time.
SELECT count(*)::int FROM anime_genres ag
WHERE ag.anime_id = @anime_id AND NOT EXISTS (
    SELECT 1 FROM watch_progress p JOIN anime_genres g2 ON g2.anime_id = p.anime_id
    WHERE p.user_id = @user_id AND p.completed_at >= @since::timestamptz AND p.episode_id <> @episode_id
      AND g2.genre_id = ag.genre_id
);

-- name: ListQuestPool :many
-- Active quests of one kind that run at a time.
SELECT * FROM quests
WHERE kind = @kind AND active
  AND (starts_at IS NULL OR starts_at <= @now::timestamptz) AND (ends_at IS NULL OR ends_at > @now::timestamptz)
ORDER BY id;

-- name: CountAssignedQuests :one
SELECT count(*)::int FROM user_quests uq JOIN quests q ON q.id = uq.quest_id
WHERE uq.user_id = @user_id AND uq.period = @period AND q.kind = @kind;

-- name: InsertUserQuest :exec
INSERT INTO user_quests (user_id, quest_id, period, goal)
VALUES (@user_id, @quest_id, @period, @goal)
ON CONFLICT DO NOTHING;

-- name: ListUserQuests :many
-- The user's quests for today (daily) and this week (weekly, chain).
SELECT uq.quest_id, uq.period, uq.progress, uq.goal, uq.done_at, uq.claimed_at,
       q.key, q.kind, q.category, q.type, q.step, q.reward, q.title_uz, q.title_ru, q.story_uz, q.story_ru
FROM user_quests uq JOIN quests q ON q.id = uq.quest_id
WHERE uq.user_id = @user_id
  AND ((q.kind = 'daily' AND uq.period = @day) OR (q.kind IN ('weekly', 'chain') AND uq.period = @week))
ORDER BY CASE q.kind WHEN 'chain' THEN 0 WHEN 'daily' THEN 1 ELSE 2 END, q.step, uq.created_at, q.id;

-- name: AdvanceQuests :many
-- Moves every open quest of one type in the current periods; returns the ones that moved.
UPDATE user_quests uq
SET progress = LEAST(uq.goal, uq.progress + @n),
    done_at  = CASE WHEN uq.progress + @n >= uq.goal THEN @now::timestamptz END
FROM quests q
WHERE q.id = uq.quest_id AND uq.user_id = @user_id AND q.type = @type AND uq.done_at IS NULL
  AND ((q.kind = 'daily' AND uq.period = @day) OR (q.kind IN ('weekly', 'chain') AND uq.period = @week))
RETURNING uq.quest_id, uq.progress, uq.goal, uq.done_at, q.kind, q.title_uz, q.title_ru;

-- name: ClaimUserQuest :one
-- Marks a finished quest claimed; no row when it isn't done or was claimed.
UPDATE user_quests uq SET claimed_at = @now::timestamptz
FROM quests q
WHERE q.id = uq.quest_id AND uq.user_id = @user_id AND uq.quest_id = @quest_id
  AND ((q.kind = 'daily' AND uq.period = @day) OR (q.kind IN ('weekly', 'chain') AND uq.period = @week))
  AND uq.done_at IS NOT NULL AND uq.claimed_at IS NULL
RETURNING q.kind, q.step, q.reward, uq.period;

-- name: CountReadyQuests :one
SELECT count(*)::int FROM user_quests uq JOIN quests q ON q.id = uq.quest_id
WHERE uq.user_id = @user_id AND uq.done_at IS NOT NULL AND uq.claimed_at IS NULL
  AND ((q.kind = 'daily' AND uq.period = @day) OR (q.kind IN ('weekly', 'chain') AND uq.period = @week));

-- name: GetStreak :one
SELECT * FROM streaks WHERE user_id = $1;

-- name: EnsureStreak :exec
INSERT INTO streaks (user_id) VALUES ($1) ON CONFLICT DO NOTHING;

-- name: GetStreakForUpdate :one
SELECT * FROM streaks WHERE user_id = $1 FOR UPDATE;

-- name: SaveStreak :exec
UPDATE streaks SET day_index = @day_index, last_claim_date = @last_claim_date, run = @run, best = @best, updated_at = now()
WHERE user_id = @user_id;

-- name: GetUserByRefCode :one
SELECT id, tg_id FROM users WHERE ref_code = $1 AND banned_at IS NULL;

-- name: SetRefCode :one
-- No row when the user already has a code.
UPDATE users SET ref_code = @code WHERE id = @id AND ref_code IS NULL RETURNING ref_code;

-- name: GetRefCode :one
SELECT ref_code FROM users WHERE id = $1;

-- name: InsertReferral :exec
INSERT INTO referrals (friend_id, inviter_id) VALUES (@friend_id, @inviter_id) ON CONFLICT DO NOTHING;

-- name: SetReferredBy :exec
UPDATE users SET referred_by = @inviter_id WHERE id = @id AND referred_by IS NULL;

-- name: GetPendingReferral :one
SELECT r.inviter_id, u.tg_id AS friend_tg_id
FROM referrals r JOIN users u ON u.id = r.friend_id
WHERE r.friend_id = $1 AND r.status = 'pending'
FOR UPDATE OF r;

-- name: ResolveReferral :exec
UPDATE referrals SET status = @status, reason = @reason,
    qualified_at = CASE WHEN @status = 'qualified' THEN @now::timestamptz END
WHERE friend_id = @friend_id AND status = 'pending';

-- name: CountReferrals :one
SELECT count(*) FILTER (WHERE status = 'pending')::int AS pending,
       count(*) FILTER (WHERE status = 'qualified')::int AS qualified,
       count(*) FILTER (WHERE status = 'rejected')::int AS rejected
FROM referrals WHERE inviter_id = $1;

-- name: WatchStats :one
-- Totals for the profile: distinct episodes completed and seconds watched.
SELECT (count(DISTINCT (p.anime_id, e.number)) FILTER (WHERE p.completed_at IS NOT NULL))::int AS episodes,
       coalesce(sum(p.position_seconds), 0)::bigint AS seconds
FROM watch_progress p JOIN episodes e ON e.id = p.episode_id
WHERE p.user_id = $1;

-- name: GenreStats :many
-- Completed episodes per genre, most watched first.
SELECT g.slug, g.name_uz, g.name_ru, count(*)::int AS episodes
FROM watch_progress p JOIN anime_genres ag ON ag.anime_id = p.anime_id JOIN genres g ON g.id = ag.genre_id
WHERE p.user_id = @user_id AND p.completed_at IS NOT NULL
GROUP BY g.id
ORDER BY episodes DESC, g.slug
LIMIT @lim;

-- name: FinishedAnime :many
-- Anime the user finished (anime_finish XP), newest first.
SELECT a.id, a.slug, a.title_uz, a.title_ru, a.poster_url, x.created_at AS finished_at
FROM xp_events x JOIN anime a ON a.id::text = x.ref
WHERE x.user_id = @user_id AND x.source = 'anime_finish' AND a.archived_at IS NULL
ORDER BY x.created_at DESC
LIMIT @lim;

-- name: CountXPSource :one
SELECT count(*)::int FROM xp_events WHERE user_id = @user_id AND source = @source;

-- name: CountClaimedQuests :one
SELECT count(*)::int FROM user_quests WHERE user_id = $1 AND claimed_at IS NOT NULL;
