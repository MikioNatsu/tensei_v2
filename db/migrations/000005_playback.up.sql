-- Playback: energy unlocks, watch progress, and guest user-agent hashes for clustering.

-- An unlock opens an episode NUMBER of an anime (any dub) for a while, so switching
-- dubs never costs energy twice. Owner: a user or a guest cluster.
CREATE TABLE episode_unlocks (
    id               bigserial PRIMARY KEY,
    user_id          bigint REFERENCES users (id) ON DELETE CASCADE,
    guest_cluster_id bigint REFERENCES guest_clusters (id) ON DELETE CASCADE,
    anime_id         bigint NOT NULL REFERENCES anime (id) ON DELETE CASCADE,
    number           integer NOT NULL,
    via              text NOT NULL CHECK (via IN ('energy', 'crystal', 'subscription', 'party', 'free')),
    cost             integer NOT NULL DEFAULT 0 CHECK (cost >= 0),
    unlocked_at      timestamptz NOT NULL DEFAULT now(),
    expires_at       timestamptz NOT NULL,
    CHECK ((user_id IS NULL) <> (guest_cluster_id IS NULL))
);
CREATE INDEX episode_unlocks_user_idx ON episode_unlocks (user_id, anime_id, number, expires_at DESC) WHERE user_id IS NOT NULL;
CREATE INDEX episode_unlocks_guest_idx ON episode_unlocks (guest_cluster_id, anime_id, number, expires_at DESC) WHERE guest_cluster_id IS NOT NULL;

CREATE TABLE watch_progress (
    user_id          bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    episode_id       bigint NOT NULL REFERENCES episodes (id) ON DELETE CASCADE,
    anime_id         bigint NOT NULL REFERENCES anime (id) ON DELETE CASCADE,
    position_seconds integer NOT NULL DEFAULT 0 CHECK (position_seconds >= 0),
    duration_seconds integer NOT NULL DEFAULT 0 CHECK (duration_seconds >= 0),
    completed_at     timestamptz,
    updated_at       timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, episode_id)
);
CREATE INDEX watch_progress_recent_idx ON watch_progress (user_id, updated_at DESC);

-- Mobile carriers put many people behind one IP (CGNAT), so an IP alone must not
-- merge guests: the IP match also needs the same user-agent.
ALTER TABLE guests ADD COLUMN ua_hash text NOT NULL DEFAULT '';
CREATE INDEX guests_ip_ua_idx ON guests (ip_hash, ua_hash, last_seen_at DESC) WHERE ip_hash <> '';
