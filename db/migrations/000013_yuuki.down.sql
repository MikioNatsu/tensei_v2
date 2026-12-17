UPDATE quests SET active = false WHERE key = 'd_yuuki';
DELETE FROM economy_config WHERE key = 'yuuki.rules';
DROP TABLE IF EXISTS yuuki_messages;
