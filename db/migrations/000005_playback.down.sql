DROP INDEX IF EXISTS guests_ip_ua_idx;
ALTER TABLE guests DROP COLUMN IF EXISTS ua_hash;
DROP TABLE IF EXISTS watch_progress;
DROP TABLE IF EXISTS episode_unlocks;
