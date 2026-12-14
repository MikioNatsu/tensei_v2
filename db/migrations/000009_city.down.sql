DELETE FROM economy_config WHERE key = 'city.ghosts';
UPDATE quests SET active = false WHERE key IN ('d_city', 'w_city');
DROP TABLE IF EXISTS city_sessions;
DROP TABLE IF EXISTS city_visits;
