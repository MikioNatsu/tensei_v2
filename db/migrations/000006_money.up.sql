-- Money: InPay payments, Premium/VIP subscriptions, sponsor clips.
--
-- Real money (so'm) lives only in payments. What a payment buys (crystals or
-- subscription time) is applied once, in the transaction that marks it paid.

CREATE TABLE payments (
    id               bigserial PRIMARY KEY,
    user_id          bigint NOT NULL REFERENCES users (id) ON DELETE RESTRICT,
    provider         text NOT NULL CHECK (provider IN ('inpay')),
    kind             text NOT NULL CHECK (kind IN ('crystals', 'subscription')),
    plan_key         text NOT NULL, -- crystal pack key, or "<tier>:<months>"
    amount_som       bigint NOT NULL CHECK (amount_som > 0),
    -- snapshot of what is bought, so a later price change cannot alter it
    crystals         integer NOT NULL DEFAULT 0 CHECK (crystals >= 0),
    tier             text NOT NULL DEFAULT '' CHECK (tier IN ('', 'premium', 'vip')),
    months           integer NOT NULL DEFAULT 0 CHECK (months >= 0),
    status           text NOT NULL DEFAULT 'pending'
                     CHECK (status IN ('pending', 'paid', 'canceled', 'expired', 'failed')),
    order_id         text NOT NULL UNIQUE, -- our id, sent to the provider
    ext_id           text NOT NULL DEFAULT '', -- the provider's order id
    pay_url          text NOT NULL DEFAULT '',
    provider_payload jsonb NOT NULL DEFAULT '{}',
    paid_at          timestamptz,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    CHECK ((kind = 'crystals' AND crystals > 0 AND tier = '') OR (kind = 'subscription' AND tier <> '' AND months > 0))
);
CREATE INDEX payments_user_idx ON payments (user_id, created_at DESC);
CREATE INDEX payments_pending_idx ON payments (created_at) WHERE status = 'pending';
CREATE INDEX payments_ext_idx ON payments (provider, ext_id) WHERE ext_id <> '';

-- Current subscription state of a user. Premium time bought while VIP is
-- active waits until VIP ends, so it always lies after vip_until:
-- the user is VIP while vip_until > now, else Premium while premium_until > now.
CREATE TABLE user_tiers (
    user_id           bigint PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    premium_until     timestamptz,
    vip_until         timestamptz,
    vip_bonus_next_at timestamptz, -- next monthly VIP crystal grant
    updated_at        timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX user_tiers_bonus_idx ON user_tiers (vip_bonus_next_at) WHERE vip_bonus_next_at IS NOT NULL;

-- History: one row per grant of subscription time.
CREATE TABLE subscriptions (
    id                bigserial PRIMARY KEY,
    user_id           bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    tier              text NOT NULL CHECK (tier IN ('premium', 'vip')),
    days              integer NOT NULL CHECK (days > 0),
    starts_at         timestamptz NOT NULL,
    ends_at           timestamptz NOT NULL CHECK (ends_at > starts_at),
    -- Premium time turned into VIP time on upgrade
    converted_seconds bigint NOT NULL DEFAULT 0 CHECK (converted_seconds >= 0),
    source            text NOT NULL CHECK (source IN ('inpay', 'crystal', 'referral', 'admin', 'migrated')),
    payment_id        bigint UNIQUE REFERENCES payments (id) ON DELETE RESTRICT,
    price_crystals    integer NOT NULL DEFAULT 0 CHECK (price_crystals >= 0),
    actor_id          bigint REFERENCES users (id) ON DELETE SET NULL,
    created_at        timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX subscriptions_user_idx ON subscriptions (user_id, created_at DESC);

-- Rewarded sponsor clips (uploaded by admins).
CREATE TABLE sponsor_clips (
    id                 bigserial PRIMARY KEY,
    title              text NOT NULL,
    video_url          text NOT NULL, -- mp4 or HLS
    link_url           text NOT NULL DEFAULT '',
    duration_seconds   integer NOT NULL CHECK (duration_seconds > 0),
    daily_cap          integer NOT NULL DEFAULT 0 CHECK (daily_cap >= 0), -- views per Tashkent day, 0 = no cap
    impressions_target integer NOT NULL DEFAULT 0 CHECK (impressions_target >= 0), -- 0 = no target
    starts_at          timestamptz NOT NULL DEFAULT now(),
    ends_at            timestamptz,
    active             boolean NOT NULL DEFAULT true,
    created_at         timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE sponsor_views (
    id               bigserial PRIMARY KEY,
    clip_id          bigint NOT NULL REFERENCES sponsor_clips (id) ON DELETE CASCADE,
    user_id          bigint REFERENCES users (id) ON DELETE CASCADE,
    guest_cluster_id bigint REFERENCES guest_clusters (id) ON DELETE CASCADE,
    token            text NOT NULL UNIQUE,
    started_at       timestamptz NOT NULL,
    credited_at      timestamptz,
    clicked_at       timestamptz,
    CHECK ((user_id IS NULL) <> (guest_cluster_id IS NULL))
);
CREATE INDEX sponsor_views_clip_idx ON sponsor_views (clip_id, started_at);
CREATE INDEX sponsor_views_user_idx ON sponsor_views (user_id, started_at) WHERE user_id IS NOT NULL;
CREATE INDEX sponsor_views_guest_idx ON sponsor_views (guest_cluster_id, started_at) WHERE guest_cluster_id IS NOT NULL;

INSERT INTO economy_config (key, value, description) VALUES
('subs.month_days', '30', 'Days in one subscription month (also the VIP crystal bonus period)'),
('payments.pending_hours', '24', 'Hours an unpaid InPay order stays pending before it expires');
