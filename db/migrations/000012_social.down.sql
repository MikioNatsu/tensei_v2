DELETE FROM user_quests WHERE quest_id IN (SELECT id FROM quests WHERE key = 'd_schedule');
DELETE FROM quests WHERE key = 'd_schedule';
UPDATE quests SET active = false WHERE key IN ('d_comment', 'd_likes', 'w_comments');
DELETE FROM economy_config WHERE key IN ('comments.rules', 'schedule.days');
DROP INDEX IF EXISTS anime_next_episode_idx;
ALTER TABLE anime
    DROP COLUMN IF EXISTS airing_synced_at,
    DROP COLUMN IF EXISTS next_episode_at,
    DROP COLUMN IF EXISTS next_episode_number;
DROP TABLE IF EXISTS news_posts;
DROP TABLE IF EXISTS comment_reports;
DROP TABLE IF EXISTS comment_likes;
DROP TABLE IF EXISTS comments;
