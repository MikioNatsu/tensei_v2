DELETE FROM economy_config WHERE key IN ('bot.login_minutes', 'notify.kinds', 'notify.rules');
DROP TABLE IF EXISTS bot_outbox;
DROP TABLE IF EXISTS bot_logins;
ALTER TABLE episodes DROP COLUMN IF EXISTS tg_file_id;
ALTER TABLE users
    DROP COLUMN IF EXISTS notify,
    DROP COLUMN IF EXISTS bot_blocked_at,
    DROP COLUMN IF EXISTS bot_started_at;
