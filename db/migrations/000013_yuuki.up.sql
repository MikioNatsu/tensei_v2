-- Phase 8b: Yuuki Café. Yuuki is the site's AI helper; the Go API checks the
-- daily limit, keeps the chat and calls ai_service for the answer.
CREATE TABLE yuuki_messages (
    id         bigserial PRIMARY KEY,
    user_id    bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    role       text NOT NULL CHECK (role IN ('user', 'assistant')),
    body       text NOT NULL,
    via        text NOT NULL DEFAULT '', -- assistant only: rule | model
    hidden_at  timestamptz, -- the user cleared the chat: kept, emptied, only to count today's questions
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX yuuki_messages_user_idx ON yuuki_messages (user_id, id DESC);
CREATE INDEX yuuki_messages_created_idx ON yuuki_messages (created_at);

INSERT INTO economy_config (key, value, description) VALUES
('yuuki.rules', '{"daily":{"free":20,"premium":50,"vip":100},"max_length":500,"history":6,"keep_days":30}',
 'Yuuki chat: messages per Tashkent day by tier, longest message, earlier messages sent as context, days a chat is kept');

-- "Talk to Yuuki" joins the explore pool.
UPDATE quests SET active = true WHERE key = 'd_yuuki';
