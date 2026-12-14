-- City mode: building visits (the city quests count distinct buildings per
-- Tashkent day) and city sessions for the audio A/B test (session length and
-- return rate). Ghost avatars come from users.last_seen_at, now refreshed by
-- GET /me as well as at login.

CREATE TABLE city_visits (
    user_id    bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    day        date NOT NULL,
    building   text NOT NULL CHECK (building IN ('cinema', 'guild', 'shop', 'bank', 'quests', 'cafe', 'apartment', 'newsstand')),
    visited_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, day, building)
);

CREATE TABLE city_sessions (
    id          bigserial PRIMARY KEY,
    user_id     bigint REFERENCES users (id) ON DELETE SET NULL,
    guest_id    text, -- the random guest key; never an IP
    audio_group text NOT NULL CHECK (audio_group IN ('a', 'b')),
    seconds     integer NOT NULL CHECK (seconds >= 0),
    created_at  timestamptz NOT NULL DEFAULT now(),
    CHECK (user_id IS NOT NULL OR guest_id IS NOT NULL)
);
CREATE INDEX city_sessions_created_idx ON city_sessions (created_at);

UPDATE quests SET active = true WHERE key IN ('d_city', 'w_city');

INSERT INTO economy_config (key, value, description) VALUES
('city.ghosts', '{"max":24,"hours":24}', 'Ghost avatars in the City: at most max users seen within hours');
