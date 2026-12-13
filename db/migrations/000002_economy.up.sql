-- Economy: wallets, the ledger and live-tunable economy numbers.
--
-- Rule: a balance never changes without a ledger row in the same transaction.
-- Rewards and payment webhooks pass an idem_key so retries never credit twice.
-- Real money (so'm) is recorded in payments (phase 2), not here.

CREATE TABLE wallets (
    user_id          bigint PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    neon             bigint NOT NULL DEFAULT 0 CHECK (neon >= 0),
    crystals         bigint NOT NULL DEFAULT 0 CHECK (crystals >= 0),
    energy           integer NOT NULL DEFAULT 0 CHECK (energy >= 0),
    energy_at        timestamptz NOT NULL DEFAULT now(), -- regen is computed from here on read
    energy_bonus_max integer NOT NULL DEFAULT 0 CHECK (energy_bonus_max >= 0), -- level milestones
    updated_at       timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE ledger (
    id               bigserial PRIMARY KEY,
    user_id          bigint REFERENCES users (id) ON DELETE CASCADE,
    guest_cluster_id bigint REFERENCES guest_clusters (id) ON DELETE CASCADE,
    currency         text NOT NULL CHECK (currency IN ('neon', 'crystal', 'energy')),
    delta            bigint NOT NULL CHECK (delta <> 0),
    balance_after    bigint NOT NULL CHECK (balance_after >= 0),
    reason           text NOT NULL, -- episode_unlock, quest_reward, streak, crystal_pack, admin_adjust...
    ref_type         text NOT NULL DEFAULT '',
    ref_id           text NOT NULL DEFAULT '',
    idem_key         text UNIQUE,
    actor_id         bigint REFERENCES users (id) ON DELETE SET NULL, -- staff member for manual adjustments
    created_at       timestamptz NOT NULL DEFAULT now(),
    CHECK ((user_id IS NULL) <> (guest_cluster_id IS NULL))
);
CREATE INDEX ledger_user_idx ON ledger (user_id, created_at DESC) WHERE user_id IS NOT NULL;
CREATE INDEX ledger_guest_idx ON ledger (guest_cluster_id, created_at DESC) WHERE guest_cluster_id IS NOT NULL;
-- daily caps: "how much neon from reason X did this user get today"
CREATE INDEX ledger_user_reason_idx ON ledger (user_id, currency, reason, created_at) WHERE user_id IS NOT NULL;

CREATE TABLE economy_config (
    key         text PRIMARY KEY,
    value       jsonb NOT NULL,
    description text NOT NULL DEFAULT '',
    updated_by  bigint REFERENCES users (id) ON DELETE SET NULL,
    updated_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE economy_config_log (
    id         bigserial PRIMARY KEY,
    key        text NOT NULL,
    old_value  jsonb,
    new_value  jsonb NOT NULL,
    actor_id   bigint REFERENCES users (id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX economy_config_log_key_idx ON economy_config_log (key, created_at DESC);

-- Defaults from docs/DESIGN.md. Admins change them in the admin panel (logged).
INSERT INTO economy_config (key, value, description) VALUES
('energy.episode_cost',        '3',   'Energy to unlock one episode'),
('energy.max_guest',           '3',   'Max energy of a guest (signed out)'),
('energy.max_user',            '8',   'Max energy of a signed-in free user'),
('energy.regen_minutes',       '120', 'Minutes per +1 energy while below max'),
('energy.unlock_hours',        '48',  'Hours a paid episode stays open (resume/rewatch free)'),
('energy.overflow_multiplier', '2',   'Rewards may push energy up to max x this'),
('energy.level_bonus',         '{"every_levels": 10, "cap": 5}', '+1 max energy every N levels, up to cap'),
('energy.signup_bonus',        '3',   'Energy when a guest signs in with Telegram for the first time'),
('energy.sponsor',             '{"reward": 3, "daily": 2, "min_seconds": 15}', 'Sponsor clip reward'),
('energy.neon_refill',         '{"amount": 3, "price": 150, "daily": 2}', 'Buy energy with Neon'),
('energy.crystal_refill',      '{"amount": 3, "price": 15, "full_price": 25}', 'Buy energy with Crystals'),

('crystal.som_per_crystal',    '100', 'List price of one crystal in so''m'),
('crystal.packs', '[{"key":"c30","crystals":30,"som":3000},{"key":"c100","crystals":100,"som":10000},{"key":"c520","crystals":520,"som":50000},{"key":"c1100","crystals":1100,"som":100000}]', 'Crystal packs'),

('subs.prices_som', '{"premium":{"1":19000,"3":51000,"6":91000,"12":159000},"vip":{"1":39000,"3":105000,"6":187000,"12":327000}}', 'Subscription prices by months'),
('subs.prices_crystal', '{"premium":{"1":190,"3":510,"6":910,"12":1590},"vip":{"1":390,"3":1050,"6":1870,"12":3270}}', 'Subscription prices in crystals by months'),
('subs.early_hours',           '12',  'Hours a new episode is VIP-only'),
('subs.early_unlock_crystals', '15',  'Crystals for a non-VIP to open an early episode'),
('subs.vip_monthly_crystals',  '100', 'Crystals granted every 30 days of VIP'),
('subs.xp_boost',              '{"free": 1, "premium": 1.25, "vip": 1.5}', 'XP multiplier by tier'),

('neon.daily_cap',             '400', 'Max Neon per Tashkent day from capped sources'),
('neon.episode_complete',      '5',   'Neon for a completed episode'),
('neon.level_up',              '{"per_level": 20, "cap": 500}', 'Neon on level up: per_level x level, up to cap'),

('xp.rewards', '{"episode_complete":10,"anime_finish":50,"daily_login":10,"streak_day_bonus":2,"comment":2,"rating":3,"review":15,"referral":100}', 'XP per action'),
('xp.daily_caps',              '{"comment": 10, "rating": 5, "review": 1}', 'Max rewarded actions per day'),
('xp.level_curve',             '{"base": 50, "per_level": 25}', 'XP to next level = base + per_level x level'),
('watch.complete_percent',     '70',  'Watched share that counts as completed'),

('streak.rewards', '[{"neon":20},{"energy":3},{"neon":30},{"energy":3},{"neon":50},{"energy":3},{"crystals":10,"shards":1}]', '7-day login streak, day 1..7'),
('streak.shards_per_epic',     '4',   'Shards that buy one Epic item'),

('referral', '{"min_episodes":3,"min_account_age_days":30,"inviter":{"neon":50,"xp":100,"energy":3},"friend":{"energy":3},"premium_bonus":{"friends":5,"days":3}}', 'Referral rules'),

('shop.rarity_prices', '{"common":{"neon":300},"rare":{"neon":1200},"epic":{"crystals":80},"legendary":{"crystals":200}}', 'Default item price by rarity'),
('shop.rotation_slots',        '6',   'Items in the weekly rotating shop');
