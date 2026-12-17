-- Phase 8c: studio and anime follows, ratings.

-- Following a studio. Unfollowing keeps the row (active = false), so following
-- the same studio again doesn't move the follow quest a second time.
CREATE TABLE follows_studio (
    user_id    bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    fandub_id  bigint NOT NULL REFERENCES fandubs (id) ON DELETE CASCADE,
    active     boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, fandub_id)
);
CREATE INDEX follows_studio_fandub_idx ON follows_studio (fandub_id) WHERE active;

-- Following an anime: its new episodes are announced in the bot even before
-- the user watched it.
CREATE TABLE follows_anime (
    user_id    bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    anime_id   bigint NOT NULL REFERENCES anime (id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, anime_id)
);
CREATE INDEX follows_anime_anime_idx ON follows_anime (anime_id);

-- One score (1-10) per user and anime; rating again changes it.
CREATE TABLE ratings (
    user_id    bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    anime_id   bigint NOT NULL REFERENCES anime (id) ON DELETE CASCADE,
    score      smallint NOT NULL CHECK (score BETWEEN 1 AND 10),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, anime_id)
);
CREATE INDEX ratings_anime_idx ON ratings (anime_id);

UPDATE quests SET active = true WHERE key IN ('d_rate', 'd_follow');

-- Handed out only to users who follow at least one studio.
INSERT INTO quests (key, kind, category, type, goal, step, reward, title_uz, title_ru, story_uz, story_ru, active) VALUES
('d_watch_followed', 'daily', 'watch', 'watch_followed', 1, 0, '{"neon":30}',
 'Obuna boʻlgan studiyangiz ovozidagi qismni koʻring', 'Посмотрите серию от студии, на которую вы подписаны', '', '', true);
