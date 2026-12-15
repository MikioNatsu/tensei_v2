DROP INDEX IF EXISTS users_created_idx;
DROP TABLE IF EXISTS user_days;
ALTER TABLE episodes
    DROP COLUMN IF EXISTS source_key,
    DROP COLUMN IF EXISTS media_error,
    DROP COLUMN IF EXISTS media_state;
DROP TABLE IF EXISTS daily_counters;
DROP TRIGGER IF EXISTS watch_progress_stats ON watch_progress;
DROP FUNCTION IF EXISTS episode_stats_track();
DROP TABLE IF EXISTS episode_daily_stats;
ALTER TABLE fandubs
    DROP COLUMN IF EXISTS archived_at,
    DROP COLUMN IF EXISTS description;
DROP TABLE IF EXISTS fandub_members;
