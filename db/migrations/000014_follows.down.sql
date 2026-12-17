DELETE FROM user_quests WHERE quest_id IN (SELECT id FROM quests WHERE key = 'd_watch_followed');
DELETE FROM quests WHERE key = 'd_watch_followed';
UPDATE quests SET active = false WHERE key IN ('d_rate', 'd_follow');
DROP TABLE IF EXISTS ratings;
DROP TABLE IF EXISTS follows_anime;
DROP TABLE IF EXISTS follows_studio;
