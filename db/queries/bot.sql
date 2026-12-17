-- ---- website login through the bot ----

-- name: InsertBotLogin :one
INSERT INTO bot_logins (code_hash, poll_hash, device, ref, expires_at)
VALUES (@code_hash, @poll_hash, @device, @ref, @expires_at)
RETURNING id;

-- name: GetBotLoginByCode :one
SELECT * FROM bot_logins WHERE code_hash = $1;

-- name: GetBotLoginByPoll :one
SELECT * FROM bot_logins WHERE poll_hash = $1;

-- name: ApproveBotLogin :execrows
UPDATE bot_logins
SET status = 'approved', tg_id = @tg_id, tg_username = @tg_username,
    tg_first_name = @tg_first_name, tg_last_name = @tg_last_name
WHERE id = @id AND status = 'pending' AND expires_at > @now;

-- name: DenyBotLogin :execrows
UPDATE bot_logins SET status = 'denied' WHERE id = $1 AND status = 'pending';

-- name: UseBotLogin :execrows
-- The browser takes the session once.
UPDATE bot_logins SET status = 'used' WHERE id = $1 AND status = 'approved';

-- name: DeleteOldBotLogins :execrows
DELETE FROM bot_logins WHERE expires_at < $1;

-- ---- bot users ----

-- name: MarkBotStarted :exec
UPDATE users SET bot_started_at = coalesce(bot_started_at, now()), bot_blocked_at = NULL, last_seen_at = now()
WHERE id = $1;

-- name: MarkBotBlocked :exec
UPDATE users SET bot_blocked_at = now() WHERE id = $1;

-- name: SetUserLang :exec
UPDATE users SET lang = @lang WHERE id = @id;

-- name: SetUserNotify :one
UPDATE users SET notify = notify || jsonb_build_object(@kind::text, @enabled::boolean)
WHERE id = @id
RETURNING notify;

-- name: TouchWatchProgress :exec
-- An episode sent in the bot counts as started: it shows in Continue watching
-- and its anime's new episodes are announced to this user.
INSERT INTO watch_progress (user_id, episode_id, anime_id, duration_seconds)
VALUES (@user_id, @episode_id, @anime_id, @duration_seconds)
ON CONFLICT (user_id, episode_id) DO UPDATE SET updated_at = now();

-- name: GetAnimeByID :one
SELECT * FROM anime WHERE id = $1 AND archived_at IS NULL;

-- name: SetEpisodeFileID :exec
UPDATE episodes SET tg_file_id = @tg_file_id, updated_at = now() WHERE id = @id;

-- name: BotStats :one
SELECT
  (SELECT count(*) FROM users u1) AS users,
  (SELECT count(*) FROM users u2 WHERE u2.created_at >= @since::timestamptz) AS new_users,
  (SELECT count(*) FROM users u3 WHERE u3.last_seen_at >= @since::timestamptz) AS active_users,
  (SELECT count(*) FROM users u4 WHERE u4.bot_started_at IS NOT NULL AND u4.bot_blocked_at IS NULL) AS bot_users,
  (SELECT count(*) FROM payments p1 WHERE p1.status = 'paid' AND p1.paid_at >= @since::timestamptz) AS payments,
  (SELECT coalesce(sum(p2.amount_som), 0)::bigint FROM payments p2 WHERE p2.status = 'paid' AND p2.paid_at >= @since::timestamptz) AS som;

-- ---- outbox ----

-- name: InsertOutbox :execrows
INSERT INTO bot_outbox (user_id, kind, dedupe, text, button)
VALUES (@user_id, @kind, @dedupe, @text, @button)
ON CONFLICT (dedupe) DO NOTHING;

-- name: DueOutbox :many
SELECT o.id, o.user_id, o.kind, o.text, o.button, o.attempts, u.tg_id
FROM bot_outbox o JOIN users u ON u.id = o.user_id
WHERE o.sent_at IS NULL AND o.attempts < 5
  AND u.bot_blocked_at IS NULL AND u.banned_at IS NULL
ORDER BY o.id
LIMIT @lim;

-- name: MarkOutboxSent :exec
UPDATE bot_outbox SET sent_at = now(), attempts = attempts + 1, error = '' WHERE id = $1;

-- name: MarkOutboxFailed :exec
UPDATE bot_outbox SET attempts = attempts + 1, error = @error WHERE id = @id;

-- name: DeleteOldOutbox :execrows
-- Sent rows are kept a while so their dedupe keys still stop repeats.
DELETE FROM bot_outbox WHERE created_at < $1;

-- name: DropUserOutbox :exec
-- The user blocked the bot: nothing queued for them will be sent.
UPDATE bot_outbox SET sent_at = now(), error = 'blocked' WHERE user_id = $1 AND sent_at IS NULL;

-- ---- notification scans ----
-- Each returns the users to notify; a user gets a kind unless they turned it
-- off (users.notify), and only after pressing Start in the bot.

-- name: NotifyEpisodeCandidates :many
-- Episodes that became public in (since, now], for users who watched or
-- follow that anime, or follow the studio that dubbed the episode.
SELECT DISTINCT ON (u.id, e.anime_id, e.number)
       u.id AS user_id, u.lang, e.id AS episode_id, e.anime_id, e.number,
       a.slug, a.title_uz, a.title_ru, coalesce(f.name, '') AS fandub
FROM episodes e
JOIN anime a ON a.id = e.anime_id AND a.archived_at IS NULL
LEFT JOIN fandubs f ON f.id = e.fandub_id
JOIN (SELECT user_id, anime_id, NULL::bigint AS fandub_id FROM watch_progress
      UNION SELECT user_id, anime_id, NULL::bigint FROM follows_anime
      UNION SELECT user_id, NULL::bigint, fandub_id FROM follows_studio WHERE active) wp
  ON wp.anime_id = e.anime_id OR wp.fandub_id = e.fandub_id
JOIN users u ON u.id = wp.user_id
WHERE e.status = 'published'
  AND coalesce(e.early_until, e.released_at) > @since AND coalesce(e.early_until, e.released_at) <= @now
  AND u.bot_started_at IS NOT NULL AND u.bot_blocked_at IS NULL AND u.banned_at IS NULL
  AND coalesce((u.notify ->> 'episode')::boolean, @default_on::boolean)
ORDER BY u.id, e.anime_id, e.number, f.name NULLS FIRST;

-- name: NotifyEnergyCandidates :many
-- Free users still refilling, spent within the window: the caller works out
-- when each wallet reaches full.
SELECT u.id AS user_id, u.lang, w.energy, w.energy_at, w.energy_bonus_max
FROM wallets w
JOIN users u ON u.id = w.user_id
LEFT JOIN user_tiers t ON t.user_id = w.user_id
WHERE w.energy < @max_energy AND w.energy_at > @since
  AND coalesce(t.premium_until, '-infinity') <= @now AND coalesce(t.vip_until, '-infinity') <= @now
  AND u.bot_started_at IS NOT NULL AND u.bot_blocked_at IS NULL AND u.banned_at IS NULL
  AND coalesce((u.notify ->> 'energy')::boolean, @default_on::boolean);

-- name: NotifyStreakCandidates :many
-- Users whose streak breaks tonight: claimed yesterday, not yet today.
SELECT u.id AS user_id, u.lang, s.run, s.day_index
FROM streaks s JOIN users u ON u.id = s.user_id
WHERE s.last_claim_date = @yesterday AND s.run > 0
  AND u.bot_started_at IS NOT NULL AND u.bot_blocked_at IS NULL AND u.banned_at IS NULL
  AND coalesce((u.notify ->> 'streak')::boolean, @default_on::boolean);

-- name: NotifySubscriptionCandidates :many
-- Users whose Premium/VIP time runs out in (after, upto].
SELECT u.id AS user_id, u.lang,
       greatest(coalesce(t.premium_until, '-infinity'), coalesce(t.vip_until, '-infinity'))::timestamptz AS ends_at
FROM user_tiers t JOIN users u ON u.id = t.user_id
WHERE greatest(coalesce(t.premium_until, '-infinity'), coalesce(t.vip_until, '-infinity')) > @after
  AND greatest(coalesce(t.premium_until, '-infinity'), coalesce(t.vip_until, '-infinity')) <= @upto
  AND u.bot_started_at IS NOT NULL AND u.bot_blocked_at IS NULL AND u.banned_at IS NULL
  AND coalesce((u.notify ->> 'subscription')::boolean, @default_on::boolean);

-- name: NotifyVIPCandidates :many
-- Monthly VIP crystals granted since.
SELECT l.id AS ledger_id, u.id AS user_id, u.lang, l.delta
FROM ledger l JOIN users u ON u.id = l.user_id
WHERE l.reason = 'vip_monthly' AND l.created_at > @since
  AND u.bot_started_at IS NOT NULL AND u.bot_blocked_at IS NULL AND u.banned_at IS NULL
  AND coalesce((u.notify ->> 'vip')::boolean, @default_on::boolean);

-- name: NotifyQuestCandidates :many
-- Users who asked to hear when the day's quests are new, active in the last week.
SELECT u.id AS user_id, u.lang
FROM users u
WHERE u.last_seen_at > @active_since
  AND u.bot_started_at IS NOT NULL AND u.bot_blocked_at IS NULL AND u.banned_at IS NULL
  AND coalesce((u.notify ->> 'quests')::boolean, @default_on::boolean);
