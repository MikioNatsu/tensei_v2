-- Identity: Telegram users and anonymous guests.
-- Only Telegram accounts can register. Guests are identified by a signed cookie;
-- guests that share an IP hash or device fingerprint are grouped into one
-- cluster, and energy belongs to the cluster, so clearing cookies does not refill it.

CREATE TABLE users (
    id           bigserial PRIMARY KEY,
    tg_id        bigint NOT NULL UNIQUE,
    username     text,
    first_name   text NOT NULL DEFAULT '',
    last_name    text NOT NULL DEFAULT '',
    photo_url    text NOT NULL DEFAULT '',
    lang         text NOT NULL DEFAULT 'uz' CHECK (lang IN ('uz', 'ru')),
    role         text NOT NULL DEFAULT 'user'
                 CHECK (role IN ('user', 'uploader', 'moderator', 'admin', 'owner')),
    level        integer NOT NULL DEFAULT 1 CHECK (level >= 1),
    total_xp     bigint NOT NULL DEFAULT 0 CHECK (total_xp >= 0),
    founder      boolean NOT NULL DEFAULT false, -- migrated from tenseigo
    referred_by  bigint REFERENCES users (id) ON DELETE SET NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_seen_at timestamptz,
    banned_at    timestamptz,
    ban_reason   text NOT NULL DEFAULT ''
);
CREATE INDEX users_username_idx ON users (lower(username)) WHERE username IS NOT NULL;
CREATE INDEX users_last_seen_idx ON users (last_seen_at DESC) WHERE last_seen_at IS NOT NULL;

CREATE TABLE guest_clusters (
    id         bigserial PRIMARY KEY,
    energy     integer NOT NULL CHECK (energy >= 0),
    energy_at  timestamptz NOT NULL DEFAULT now(),
    user_id    bigint REFERENCES users (id) ON DELETE SET NULL, -- set when a guest signs in
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE guests (
    key          text PRIMARY KEY, -- random id inside the signed guest cookie
    cluster_id   bigint NOT NULL REFERENCES guest_clusters (id) ON DELETE CASCADE,
    ip_hash      text NOT NULL DEFAULT '',
    fp_hash      text NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_seen_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX guests_cluster_idx ON guests (cluster_id);
CREATE INDEX guests_ip_idx ON guests (ip_hash) WHERE ip_hash <> '';
CREATE INDEX guests_fp_idx ON guests (fp_hash) WHERE fp_hash <> '';
