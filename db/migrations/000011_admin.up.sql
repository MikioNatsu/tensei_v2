-- Phase 7: the admin panel and studio analytics (/fadmin).

-- Studio members see their studio's analytics. Owners manage members; editors
-- and viewers only read (uploading stays with the site's uploader role).
CREATE TABLE fandub_members (
    fandub_id  bigint NOT NULL REFERENCES fandubs (id) ON DELETE CASCADE,
    user_id    bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    role       text NOT NULL DEFAULT 'viewer' CHECK (role IN ('owner', 'editor', 'viewer')),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (fandub_id, user_id)
);
CREATE INDEX fandub_members_user_idx ON fandub_members (user_id);

ALTER TABLE fandubs
    ADD COLUMN description text NOT NULL DEFAULT '',
    ADD COLUMN archived_at timestamptz;

-- Episode starts and completions per Tashkent day, kept by a trigger on
-- watch_progress (the website player and the bot both write there).
CREATE TABLE episode_daily_stats (
    episode_id bigint NOT NULL REFERENCES episodes (id) ON DELETE CASCADE,
    day        date NOT NULL,
    starts     integer NOT NULL DEFAULT 0,
    completes  integer NOT NULL DEFAULT 0,
    PRIMARY KEY (episode_id, day)
);
CREATE INDEX episode_daily_stats_day_idx ON episode_daily_stats (day);

CREATE FUNCTION episode_stats_track() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    d date := (now() AT TIME ZONE 'Asia/Tashkent')::date;
BEGIN
    IF TG_OP = 'INSERT' THEN
        INSERT INTO episode_daily_stats (episode_id, day, starts, completes)
        VALUES (NEW.episode_id, d, 1, CASE WHEN NEW.completed_at IS NOT NULL THEN 1 ELSE 0 END)
        ON CONFLICT (episode_id, day) DO UPDATE SET
            starts = episode_daily_stats.starts + 1,
            completes = episode_daily_stats.completes + EXCLUDED.completes;
    ELSIF OLD.completed_at IS NULL AND NEW.completed_at IS NOT NULL THEN
        INSERT INTO episode_daily_stats (episode_id, day, completes) VALUES (NEW.episode_id, d, 1)
        ON CONFLICT (episode_id, day) DO UPDATE SET completes = episode_daily_stats.completes + 1;
    END IF;
    RETURN NULL;
END $$;

CREATE TRIGGER watch_progress_stats
AFTER INSERT OR UPDATE OF completed_at ON watch_progress
FOR EACH ROW EXECUTE FUNCTION episode_stats_track();

-- Site-wide counters per Tashkent day (energy wall hits, ...).
CREATE TABLE daily_counters (
    day date NOT NULL,
    key text NOT NULL,
    n   bigint NOT NULL DEFAULT 0,
    PRIMARY KEY (day, key)
);

-- Uploading a source video: it is stored, transcoded to HLS by the worker,
-- and the episode's hls_url is switched when ready. Publishing stays a
-- separate step (status).
ALTER TABLE episodes
    ADD COLUMN media_state text NOT NULL DEFAULT 'none'
        CHECK (media_state IN ('none', 'uploaded', 'processing', 'ready', 'failed')),
    ADD COLUMN media_error text NOT NULL DEFAULT '',
    ADD COLUMN source_key  text NOT NULL DEFAULT '';
UPDATE episodes SET media_state = 'ready' WHERE hls_url <> '';

-- Registered users active per Tashkent day (DAU), written when last_seen_at
-- moves (at most every few minutes per user).
CREATE TABLE user_days (
    day     date NOT NULL,
    user_id bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    PRIMARY KEY (day, user_id)
);
INSERT INTO user_days (day, user_id)
SELECT (last_seen_at AT TIME ZONE 'Asia/Tashkent')::date, id FROM users WHERE last_seen_at IS NOT NULL;

-- Signups per day (admin analytics).
CREATE INDEX users_created_idx ON users (created_at);
