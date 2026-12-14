-- Phase 6: the Telegram bot. Website login through the bot, notifications sent
-- from an outbox, and episodes the bot can send as Telegram videos.

-- The bot may only message users who pressed Start, and stops when blocked.
ALTER TABLE users
    ADD COLUMN bot_started_at timestamptz,
    ADD COLUMN bot_blocked_at timestamptz,
    -- notification kind -> on/off; a missing kind uses the default in notify.kinds
    ADD COLUMN notify jsonb NOT NULL DEFAULT '{}';

-- A video already on Telegram's servers (file_id): the bot sends it by id.
ALTER TABLE episodes ADD COLUMN tg_file_id text NOT NULL DEFAULT '';

-- A browser asks to log in; the user confirms in the bot; the same browser
-- (holding the poll secret in a cookie) then receives the session.
CREATE TABLE bot_logins (
    id            bigserial PRIMARY KEY,
    code_hash     text NOT NULL UNIQUE, -- sha256 of the /start code in the t.me link
    poll_hash     text NOT NULL UNIQUE, -- sha256 of the browser's cookie secret
    device        text NOT NULL DEFAULT '', -- "Chrome, Android": shown when confirming
    ref           text NOT NULL DEFAULT '', -- referral code the browser arrived with
    status        text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'denied', 'used')),
    tg_id         bigint,
    tg_username   text NOT NULL DEFAULT '',
    tg_first_name text NOT NULL DEFAULT '',
    tg_last_name  text NOT NULL DEFAULT '',
    created_at    timestamptz NOT NULL DEFAULT now(),
    expires_at    timestamptz NOT NULL,
    CHECK (status NOT IN ('approved', 'used') OR tg_id IS NOT NULL)
);
CREATE INDEX bot_logins_expires_idx ON bot_logins (expires_at);

-- Messages for the bot to send. Producers insert with a dedupe key, so a
-- notification is queued once however often its scan runs.
CREATE TABLE bot_outbox (
    id         bigserial PRIMARY KEY,
    user_id    bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    kind       text NOT NULL,
    dedupe     text NOT NULL UNIQUE,
    text       text NOT NULL, -- Telegram HTML, already in the user's language
    button     jsonb, -- {"text": "...", "url": "..."}
    created_at timestamptz NOT NULL DEFAULT now(),
    sent_at    timestamptz,
    attempts   integer NOT NULL DEFAULT 0,
    error      text NOT NULL DEFAULT ''
);
CREATE INDEX bot_outbox_due_idx ON bot_outbox (id) WHERE sent_at IS NULL;

INSERT INTO economy_config (key, value, description) VALUES
('bot.login_minutes', '5', 'Minutes a website login through the bot stays open'),
('notify.kinds', '{"episode":true,"energy":true,"streak":true,"subscription":true,"vip":true,"quests":false}',
 'Bot notifications and whether each is on for users who did not choose'),
('notify.rules', '{"streak_hour":20,"quests_hour":10,"sub_days":[3,1],"per_run":500,"per_second":20}',
 'When reminders go out (Tashkent hours), subscription reminder days, and the send rate');
