-- Game layer: XP, quests, the daily login streak, referrals and cosmetic shards.
-- Reward numbers live in economy_config (rules) and in quests.reward (per quest);
-- both are editable in admin.

ALTER TABLE users ADD COLUMN ref_code text UNIQUE; -- created on first GET /me/referral

ALTER TABLE wallets ADD COLUMN shards integer NOT NULL DEFAULT 0 CHECK (shards >= 0);
ALTER TABLE ledger DROP CONSTRAINT ledger_currency_check;
ALTER TABLE ledger ADD CONSTRAINT ledger_currency_check
    CHECK (currency IN ('neon', 'crystal', 'energy', 'shard'));

-- Every XP grant. idem_key makes a repeated event (retry, second dub of the
-- same episode) a no-op; users.total_xp is the running sum.
CREATE TABLE xp_events (
    id         bigserial PRIMARY KEY,
    user_id    bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    source     text NOT NULL, -- episode_complete, anime_finish, daily_login, quest, referral...
    base       integer NOT NULL CHECK (base > 0), -- before the tier boost
    amount     integer NOT NULL CHECK (amount > 0),
    ref        text NOT NULL DEFAULT '',
    idem_key   text NOT NULL UNIQUE,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX xp_events_user_idx ON xp_events (user_id, source, created_at);

-- The quest pool. type is the event that moves progress:
--   watch_episode, finish_anime, new_genre, daily_claim (phase 3)
--   rate, comment, comment_likes, follow_studio, city_visit, outfit, talk_yuuki (later phases)
CREATE TABLE quests (
    id         serial PRIMARY KEY,
    key        text NOT NULL UNIQUE,
    kind       text NOT NULL CHECK (kind IN ('daily', 'weekly', 'chain', 'event')),
    category   text NOT NULL CHECK (category IN ('watch', 'social', 'explore')),
    type       text NOT NULL,
    goal       integer NOT NULL CHECK (goal > 0),
    step       integer NOT NULL DEFAULT 0 CHECK (step >= 0), -- order inside the weekly chain (1..n)
    reward     jsonb NOT NULL DEFAULT '{}', -- {"neon","energy","xp","crystals","shards"}
    title_uz   text NOT NULL,
    title_ru   text NOT NULL,
    story_uz   text NOT NULL DEFAULT '', -- Yuuki's line for chain steps
    story_ru   text NOT NULL DEFAULT '',
    active     boolean NOT NULL DEFAULT true,
    starts_at  timestamptz, -- event quests
    ends_at    timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK ((kind = 'chain') = (step > 0))
);
CREATE UNIQUE INDEX quests_chain_step_idx ON quests (step) WHERE kind = 'chain' AND active;

-- Quests handed to a user for a period: "d:<Tashkent date>" (daily) or
-- "w:<Monday date>" (weekly, chain).
CREATE TABLE user_quests (
    user_id    bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    quest_id   integer NOT NULL REFERENCES quests (id) ON DELETE CASCADE,
    period     text NOT NULL,
    progress   integer NOT NULL DEFAULT 0 CHECK (progress >= 0),
    goal       integer NOT NULL CHECK (goal > 0), -- copied so an admin edit doesn't move a running quest
    done_at    timestamptz,
    claimed_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, period, quest_id)
);

CREATE TABLE streaks (
    user_id         bigint PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    day_index       integer NOT NULL DEFAULT 0 CHECK (day_index BETWEEN 0 AND 7), -- last claimed day of the cycle
    last_claim_date date,
    run             integer NOT NULL DEFAULT 0 CHECK (run >= 0), -- consecutive days claimed
    best            integer NOT NULL DEFAULT 0 CHECK (best >= 0),
    updated_at      timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE referrals (
    friend_id    bigint PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    inviter_id   bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    status       text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'qualified', 'rejected')),
    reason       text NOT NULL DEFAULT '', -- why it was rejected
    qualified_at timestamptz,
    created_at   timestamptz NOT NULL DEFAULT now(),
    CHECK (friend_id <> inviter_id)
);
CREATE INDEX referrals_inviter_idx ON referrals (inviter_id, status);

-- Completed episodes per user, for stats and the 3-episode referral rule.
CREATE INDEX watch_progress_completed_idx ON watch_progress (user_id, completed_at) WHERE completed_at IS NOT NULL;

INSERT INTO economy_config (key, value, description) VALUES
('xp.ranks', '[{"rank":"E","from":1},{"rank":"D","from":10},{"rank":"C","from":20},{"rank":"B","from":35},{"rank":"A","from":50},{"rank":"S","from":70},{"rank":"SS","from":90}]', 'Hunter rank by level'),
('quests.counts', '{"daily": 3, "weekly": 5}', 'Quests handed out per day and per week (plus the weekly chain)'),
('referral.max_friend_tg_id', '0', 'A referred friend counts only if their Telegram ID is at most this (older account). 0 = no check');

INSERT INTO quests (key, kind, category, type, goal, step, reward, title_uz, title_ru, story_uz, story_ru, active) VALUES
-- daily
('d_watch_1',    'daily', 'watch',   'watch_episode', 1, 0, '{"neon":20,"energy":1}', '1 ta qism koʻring', 'Посмотрите 1 серию', '', '', true),
('d_watch_2',    'daily', 'watch',   'watch_episode', 2, 0, '{"neon":40,"energy":2}', '2 ta qism koʻring', 'Посмотрите 2 серии', '', '', true),
('d_new_genre',  'daily', 'watch',   'new_genre',     1, 0, '{"neon":40,"xp":30}', 'Bu hafta koʻrmagan janringizdan qism koʻring', 'Посмотрите серию в жанре, который не смотрели на этой неделе', '', '', true),
('d_claim',      'daily', 'explore', 'daily_claim',   1, 0, '{"neon":10}', 'Kunlik mukofotni oling', 'Заберите ежедневную награду', '', '', true),
('d_rate',       'daily', 'social',  'rate',          1, 0, '{"neon":20}', 'Animega baho bering', 'Оцените аниме', '', '', false),
('d_comment',    'daily', 'social',  'comment',       1, 0, '{"neon":20}', 'Izoh yozing', 'Напишите комментарий', '', '', false),
('d_follow',     'daily', 'social',  'follow_studio', 1, 0, '{"neon":20}', 'Studiyaga obuna boʻling', 'Подпишитесь на студию', '', '', false),
('d_likes',      'daily', 'social',  'comment_likes', 3, 0, '{"neon":40}', 'Izohlaringizga 3 ta layk oling', 'Соберите 3 лайка на комментариях', '', '', false),
('d_city',       'daily', 'explore', 'city_visit',    3, 0, '{"neon":20,"energy":1}', 'Shaharda 3 ta binoga kiring', 'Зайдите в 3 здания в Городе', '', '', false),
('d_yuuki',      'daily', 'explore', 'talk_yuuki',    1, 0, '{"neon":20}', 'Yuuki bilan gaplashing', 'Поговорите с Юки', '', '', false),
('d_outfit',     'daily', 'explore', 'outfit',        1, 0, '{"neon":20}', 'Kiyimingizni almashtiring', 'Смените наряд', '', '', false),
-- weekly
('w_finish',     'weekly', 'watch',   'finish_anime',  1, 0, '{"neon":150,"xp":100}', 'Bitta animeni oxirigacha koʻring', 'Досмотрите аниме до конца', '', '', true),
('w_watch_10',   'weekly', 'watch',   'watch_episode', 10, 0, '{"neon":100,"energy":3}', '10 ta qism koʻring', 'Посмотрите 10 серий', '', '', true),
('w_watch_20',   'weekly', 'watch',   'watch_episode', 20, 0, '{"neon":200,"xp":50}', '20 ta qism koʻring', 'Посмотрите 20 серий', '', '', true),
('w_genres_3',   'weekly', 'watch',   'new_genre',     3, 0, '{"neon":120,"xp":60}', '3 ta yangi janrni sinab koʻring', 'Попробуйте 3 новых жанра', '', '', true),
('w_claim_5',    'weekly', 'explore', 'daily_claim',   5, 0, '{"neon":100,"energy":3}', 'Kunlik mukofotni 5 kun oling', 'Забирайте ежедневную награду 5 дней', '', '', true),
('w_watch_5',    'weekly', 'watch',   'watch_episode', 5, 0, '{"neon":60,"xp":30}', '5 ta qism koʻring', 'Посмотрите 5 серий', '', '', true),
('w_comments',   'weekly', 'social',  'comment',       5, 0, '{"neon":80}', '5 ta izoh yozing', 'Напишите 5 комментариев', '', '', false),
('w_city',       'weekly', 'explore', 'city_visit',   10, 0, '{"neon":80,"energy":2}', 'Shaharda 10 ta binoga kiring', 'Зайдите в 10 зданий в Городе', '', '', false),
-- the weekly story chain, narrated by Yuuki; the last step carries the big reward
('c_1', 'chain', 'watch',   'watch_episode', 2, 1, '{"xp":20}', '2 ta qism koʻring', 'Посмотрите 2 серии',
 'Yangi hafta, yangi signal! Shahar ekranlari oʻchib qoldi. Ikki qism koʻrib, energiya toʻplang.',
 'Новая неделя, новый сигнал! Экраны Города погасли. Посмотрите две серии и соберите энергию.', true),
('c_2', 'chain', 'explore', 'daily_claim',   2, 2, '{"xp":20}', 'Kunlik mukofotni 2 kun oling', 'Забирайте ежедневную награду 2 дня',
 'Ekranlar biroz yondi. Har kuni qaytib keling, signal kuchaysin.',
 'Экраны немного ожили. Возвращайтесь каждый день, чтобы сигнал окреп.', true),
('c_3', 'chain', 'watch',   'new_genre',     1, 3, '{"xp":30}', 'Yangi janrni sinab koʻring', 'Попробуйте новый жанр',
 'Signal boshqa toʻlqinda keladi. Bu hafta koʻrmagan janringizni oching.',
 'Сигнал идёт на другой волне. Откройте жанр, который не смотрели на этой неделе.', true),
('c_4', 'chain', 'watch',   'watch_episode', 4, 4, '{"xp":40}', '4 ta qism koʻring', 'Посмотрите 4 серии',
 'Deyarli tayyor! Yana toʻrt qism va minora yonadi.',
 'Почти готово! Ещё четыре серии, и башня загорится.', true),
('c_5', 'chain', 'watch',   'finish_anime',  1, 5, '{"neon":300,"crystals":10,"shards":1}', 'Bitta animeni oxirigacha koʻring', 'Досмотрите аниме до конца',
 'Soʻnggi qadam: bitta hikoyani oxirigacha koʻring. Minora sizni kutmoqda!',
 'Последний шаг: досмотрите одну историю до конца. Башня ждёт вас!', true);
