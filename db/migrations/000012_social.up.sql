-- Phase 8: comments, news and the airing schedule.

-- Comments belong to an episode number of an anime, so every dub of that
-- episode shares one thread. ts_seconds links a moment of the episode.
CREATE TABLE comments (
    id             bigserial PRIMARY KEY,
    anime_id       bigint NOT NULL REFERENCES anime (id) ON DELETE CASCADE,
    episode_number integer NOT NULL CHECK (episode_number > 0),
    user_id        bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    body           text NOT NULL CHECK (char_length(body) BETWEEN 1 AND 2000),
    ts_seconds     integer CHECK (ts_seconds >= 0),
    spoiler        boolean NOT NULL DEFAULT false,
    likes          integer NOT NULL DEFAULT 0 CHECK (likes >= 0),
    reports        integer NOT NULL DEFAULT 0 CHECK (reports >= 0),
    hidden_at      timestamptz, -- hidden after enough reports, until a moderator decides
    deleted_at     timestamptz,
    deleted_by     bigint REFERENCES users (id) ON DELETE SET NULL,
    reviewed_at    timestamptz, -- a moderator kept it: reports no longer hide it
    created_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX comments_thread_idx ON comments (anime_id, episode_number, created_at DESC) WHERE deleted_at IS NULL;
CREATE INDEX comments_user_idx ON comments (user_id, created_at DESC);
CREATE INDEX comments_reported_idx ON comments (reports DESC, created_at DESC) WHERE reports > 0 AND deleted_at IS NULL AND reviewed_at IS NULL;

-- A like stays as a row when taken back (active = false), so liking again does
-- not move the author's quest a second time.
CREATE TABLE comment_likes (
    comment_id bigint NOT NULL REFERENCES comments (id) ON DELETE CASCADE,
    user_id    bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    active     boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (comment_id, user_id)
);

CREATE TABLE comment_reports (
    comment_id bigint NOT NULL REFERENCES comments (id) ON DELETE CASCADE,
    user_id    bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    reason     text NOT NULL CHECK (reason IN ('spoiler', 'spam', 'abuse', 'other')),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (comment_id, user_id)
);

-- News posts, written in the admin panel. body_* is Markdown.
CREATE TABLE news_posts (
    id           bigserial PRIMARY KEY,
    slug         text NOT NULL UNIQUE CHECK (slug ~ '^[a-z0-9]+(-[a-z0-9]+)*$'),
    kind         text NOT NULL DEFAULT 'news' CHECK (kind IN ('news', 'announcement', 'release', 'review', 'guide', 'industry')),
    title_uz     text NOT NULL,
    title_ru     text NOT NULL DEFAULT '',
    summary_uz   text NOT NULL DEFAULT '',
    summary_ru   text NOT NULL DEFAULT '',
    body_uz      text NOT NULL DEFAULT '',
    body_ru      text NOT NULL DEFAULT '',
    cover_url    text NOT NULL DEFAULT '',
    anime_id     bigint REFERENCES anime (id) ON DELETE SET NULL,
    tags         text[] NOT NULL DEFAULT '{}',
    source_name  text NOT NULL DEFAULT '',
    source_url   text NOT NULL DEFAULT '',
    pinned       boolean NOT NULL DEFAULT false,
    published_at timestamptz, -- NULL = draft; a future time = scheduled
    author_id    bigint REFERENCES users (id) ON DELETE SET NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX news_posts_published_idx ON news_posts (published_at DESC) WHERE published_at IS NOT NULL;
CREATE INDEX news_posts_anime_idx ON news_posts (anime_id, published_at DESC) WHERE anime_id IS NOT NULL;

-- The airing schedule: the next episode of an airing show, kept fresh from
-- AniList by the worker (anilist_id) or typed in the admin panel.
ALTER TABLE anime
    ADD COLUMN next_episode_number integer CHECK (next_episode_number > 0),
    ADD COLUMN next_episode_at     timestamptz,
    ADD COLUMN airing_synced_at    timestamptz;
CREATE INDEX anime_next_episode_idx ON anime (next_episode_at) WHERE next_episode_at IS NOT NULL AND archived_at IS NULL;


INSERT INTO economy_config (key, value, description) VALUES
('comments.rules', '{"max_length":1000,"per_hour":20,"min_level":1,"hide_after_reports":3}',
 'Comments: longest body, posts per hour per user, level needed to post, reports that hide a comment until reviewed'),
('schedule.days', '7', 'Days shown on the airing schedule, today included');

-- Phase 8 quests go live; "check today's schedule" joins the explore pool.
UPDATE quests SET active = true WHERE key IN ('d_comment', 'd_likes', 'w_comments');
INSERT INTO quests (key, kind, category, type, goal, step, reward, title_uz, title_ru, story_uz, story_ru, active) VALUES
('d_schedule', 'daily', 'explore', 'schedule_view', 1, 0, '{"neon":20}', 'Bugungi jadvalni koʻring', 'Посмотрите расписание на сегодня', '', '', true);
