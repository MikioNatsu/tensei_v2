-- Avatar + shop: cosmetic items, what each user owns and wears, and the
-- weekly shop rotation. Item art lives in items.assets: a built-in placeholder
-- shape and colours today, layer images from the art pipeline later
-- (docs/ART.md).

CREATE TABLE items (
    id             serial PRIMARY KEY,
    key            text NOT NULL UNIQUE CHECK (key ~ '^[a-z0-9_]+$'),
    slot           text NOT NULL CHECK (slot IN ('body', 'skin', 'hair', 'eyes', 'top', 'bottom', 'outfit', 'shoes', 'accessory', 'aura')),
    rarity         text NOT NULL CHECK (rarity IN ('common', 'rare', 'epic', 'legendary')),
    name_uz        text NOT NULL,
    name_ru        text NOT NULL,
    -- default: everyone has it; shop: sold (permanent or rotating); level: a
    -- level milestone; quest: quest/chain reward; vip: wearable while VIP;
    -- founder: migrated tenseigo users.
    source         text NOT NULL CHECK (source IN ('default', 'shop', 'level', 'quest', 'vip', 'founder')),
    permanent      boolean NOT NULL DEFAULT false, -- shop: always on sale (else rotates weekly)
    shard_ok       boolean NOT NULL DEFAULT false, -- can be bought with streak shards
    level_req      integer CHECK (level_req > 0),  -- source = level: granted on reaching it
    price_neon     integer CHECK (price_neon > 0), -- null: shop.rarity_prices
    price_crystals integer CHECK (price_crystals > 0),
    assets         jsonb NOT NULL DEFAULT '{}',
    sort           integer NOT NULL DEFAULT 0,
    active         boolean NOT NULL DEFAULT true,
    created_at     timestamptz NOT NULL DEFAULT now(),
    CHECK ((source = 'level') = (level_req IS NOT NULL)),
    CHECK (price_neon IS NULL OR price_crystals IS NULL)
);

CREATE TABLE user_items (
    user_id      bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    item_id      integer NOT NULL REFERENCES items (id) ON DELETE CASCADE,
    acquired_via text NOT NULL CHECK (acquired_via IN ('shop', 'shards', 'level', 'quest', 'founder', 'admin', 'migrated')),
    acquired_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, item_id)
);

-- What a user wears: slot -> item key. A missing slot is empty (body and
-- skin always fall back to the defaults).
CREATE TABLE avatars (
    user_id    bigint PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    loadout    jsonb NOT NULL DEFAULT '{}',
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- The weekly rotating shop ("w:<Monday date>"), filled on first view.
CREATE TABLE shop_rotation (
    week    text NOT NULL,
    slot    integer NOT NULL CHECK (slot >= 0),
    item_id integer NOT NULL REFERENCES items (id) ON DELETE CASCADE,
    PRIMARY KEY (week, slot),
    UNIQUE (week, item_id)
);

-- The daily "change outfit" quest has something to count now.
UPDATE quests SET active = true WHERE key = 'd_outfit';

INSERT INTO items (key, slot, rarity, name_uz, name_ru, source, permanent, shard_ok, level_req, assets, sort) VALUES
-- defaults: everyone starts with these
('body_a',          'body', 'common', 'Ingichka gavda',  'Стройное телосложение', 'default', false, false, NULL, '{"shape":"a"}', 1),
('body_b',          'body', 'common', 'Keng gavda',      'Крепкое телосложение',  'default', false, false, NULL, '{"shape":"b"}', 2),
('skin_1',          'skin', 'common', 'Och',             'Светлая',      'default', false, false, NULL, '{"main":"#ffe2cc","shade":"#f0bfa0"}', 1),
('skin_2',          'skin', 'common', 'Bugʻdoyrang',     'Пшеничная',    'default', false, false, NULL, '{"main":"#f2c49f","shade":"#d99d74"}', 2),
('skin_3',          'skin', 'common', 'Qorachaqa',       'Смуглая',      'default', false, false, NULL, '{"main":"#c98e64","shade":"#a46c45"}', 3),
('skin_4',          'skin', 'common', 'Toʻq',            'Тёмная',       'default', false, false, NULL, '{"main":"#8a5a3c","shade":"#6b4129"}', 4),
('hair_short_ink',  'hair', 'common', 'Kalta, qora',     'Короткие, чёрные', 'default', false, false, NULL, '{"shape":"short","main":"#24203f","shade":"#141126"}', 1),
('hair_bob_cocoa',  'hair', 'common', 'Bob, jigarrang',  'Каре, каштановые', 'default', false, false, NULL, '{"shape":"bob","main":"#6b4430","shade":"#4a2c1e"}', 2),
('eyes_round_cyan', 'eyes', 'common', 'Dumaloq, moviy',  'Круглые, голубые', 'default', false, false, NULL, '{"shape":"round","main":"#2ee6ff"}', 1),
('eyes_sharp_rose', 'eyes', 'common', 'Oʻtkir, pushti',  'Острые, розовые', 'default', false, false, NULL, '{"shape":"sharp","main":"#ff3d9a"}', 2),
('top_tee_white',   'top', 'common', 'Oq futbolka',      'Белая футболка', 'default', false, false, NULL, '{"shape":"tee","main":"#f6f2ff","shade":"#c9c2ea"}', 1),
('bottom_pants_navy','bottom', 'common', 'Toʻq koʻk shim', 'Тёмно-синие брюки', 'default', false, false, NULL, '{"shape":"pants","main":"#2b2f6b","shade":"#1c1f4a"}', 1),
('shoes_kicks_white','shoes', 'common', 'Oq krossovka',   'Белые кеды', 'default', false, false, NULL, '{"shape":"sneakers","main":"#f6f2ff","shade":"#b8b0dd"}', 1),
-- permanent shop basics
('hair_spiky_blue', 'hair', 'common', 'Tikanli, koʻk',   'Колючие, синие', 'shop', true, false, NULL, '{"shape":"spiky","main":"#3b5bff","shade":"#2638a8"}', 10),
('hair_long_rose',  'hair', 'common', 'Uzun, pushti',    'Длинные, розовые', 'shop', true, false, NULL, '{"shape":"long","main":"#ff7ab8","shade":"#d14a8c"}', 11),
('eyes_round_amber','eyes', 'common', 'Dumaloq, qahrabo', 'Круглые, янтарные', 'shop', true, false, NULL, '{"shape":"round","main":"#ffc23d"}', 10),
('top_tee_ink',     'top', 'common', 'Qora futbolka',    'Чёрная футболка', 'shop', true, false, NULL, '{"shape":"tee","main":"#24203f","shade":"#141126","trim":"#ff3d9a"}', 10),
('top_hoodie_ash',  'top', 'common', 'Kulrang hudi',     'Серое худи', 'shop', true, false, NULL, '{"shape":"hoodie","main":"#8d87ad","shade":"#625c84"}', 11),
('bottom_shorts_ink','bottom', 'common', 'Qora shorti',  'Чёрные шорты', 'shop', true, false, NULL, '{"shape":"shorts","main":"#24203f","shade":"#141126"}', 10),
('bottom_skirt_plaid','bottom', 'common', 'Katak yubka', 'Юбка в клетку', 'shop', true, false, NULL, '{"shape":"skirt","main":"#7a2f5a","shade":"#4f1c3a","trim":"#ffc23d"}', 11),
('shoes_boots_ink', 'shoes', 'common', 'Qora etik',      'Чёрные ботинки', 'shop', true, false, NULL, '{"shape":"boots","main":"#24203f","shade":"#141126"}', 10),
-- rotating shop pool
('top_hoodie_neon',   'top', 'rare', 'Neon hudi',        'Неоновое худи', 'shop', false, false, NULL, '{"shape":"hoodie","main":"#1d1749","shade":"#120e30","trim":"#45ffb0"}', 20),
('top_jacket_varsity','top', 'rare', 'Varsiti kurtka',   'Бомбер варсити', 'shop', false, false, NULL, '{"shape":"jacket","main":"#b3126a","shade":"#7a0b48","trim":"#f6f2ff"}', 21),
('hair_tail_silver',  'hair', 'rare', 'Dumcha, kumush',  'Хвост, серебро', 'shop', false, false, NULL, '{"shape":"ponytail","main":"#d9dcf2","shade":"#a3a7c9"}', 20),
('acc_headphones',    'accessory', 'rare', 'Quloqchin',  'Наушники', 'shop', false, false, NULL, '{"shape":"headphones","main":"#2ee6ff","shade":"#178fa0"}', 20),
('acc_visor',         'accessory', 'rare', 'Neon vizor', 'Неоновый визор', 'shop', false, false, NULL, '{"shape":"visor","main":"#ff3d9a","shade":"#b3126a"}', 21),
('aura_cyan',         'aura', 'rare', 'Moviy aura',      'Голубая аура', 'shop', false, false, NULL, '{"shape":"glow","main":"#2ee6ff"}', 20),
('bottom_cargo_olive','bottom', 'rare', 'Kargo shim',    'Карго', 'shop', false, false, NULL, '{"shape":"pants","main":"#4d5a2a","shade":"#343e1c","trim":"#d7ff3a"}', 20),
('shoes_kicks_neon',  'shoes', 'rare', 'Neon krossovka', 'Неоновые кеды', 'shop', false, false, NULL, '{"shape":"sneakers","main":"#1d1749","shade":"#120e30","trim":"#d7ff3a"}', 20),
('outfit_kimono_sakura','outfit', 'epic', 'Sakura kimono', 'Кимоно сакуры', 'shop', false, true, NULL, '{"shape":"kimono","main":"#ff8cc6","shade":"#d1558f","trim":"#b3126a"}', 30),
('aura_sakura',       'aura', 'epic', 'Sakura aurasi',   'Аура сакуры', 'shop', false, true, NULL, '{"shape":"petals","main":"#ff3d9a"}', 30),
('acc_cat_ears',      'accessory', 'epic', 'Mushuk quloqlari', 'Кошачьи ушки', 'shop', false, true, NULL, '{"shape":"cat_ears","main":"#24203f","shade":"#ff7ab8"}', 30),
('hair_spiky_gold',   'hair', 'epic', 'Tikanli, oltin', 'Колючие, золотые', 'shop', false, true, NULL, '{"shape":"spiky","main":"#ffc23d","shade":"#c98a00"}', 30),
('outfit_suit_midnight','outfit', 'epic', 'Yarim tun kostyumi', 'Полночный костюм', 'shop', false, true, NULL, '{"shape":"suit","main":"#16113a","shade":"#0c0a24","trim":"#2ee6ff"}', 31),
('outfit_ronin',      'outfit', 'legendary', 'Neon ronin', 'Неоновый ронин', 'shop', false, false, NULL, '{"shape":"kimono","main":"#0c0a24","shade":"#05040f","trim":"#ff3d9a"}', 40),
('aura_prism',        'aura', 'legendary', 'Prizma aurasi', 'Призменная аура', 'shop', false, false, NULL, '{"shape":"prism","main":"#c79bff"}', 40),
-- level milestones (every 10 levels)
('acc_scarf_mint',    'accessory', 'rare', 'Yalpiz sharf', 'Мятный шарф', 'level', false, false, 10, '{"shape":"scarf","main":"#45ffb0","shade":"#0f8f5c"}', 50),
('aura_mint',         'aura', 'epic', 'Yalpiz aurasi', 'Мятная аура', 'level', false, false, 20, '{"shape":"glow","main":"#45ffb0"}', 51),
('top_jacket_hunter', 'top', 'epic', 'Ovchi kurtkasi', 'Куртка охотника', 'level', false, false, 30, '{"shape":"jacket","main":"#16113a","shade":"#0c0a24","trim":"#ffc23d"}', 52),
('hair_long_flame',   'hair', 'epic', 'Olovli sochlar', 'Огненные волосы', 'level', false, false, 40, '{"shape":"long","main":"#ff5a3d","shade":"#b3260f"}', 53),
('outfit_s_rank',     'outfit', 'legendary', 'S-rank libosi', 'Наряд S-ранга', 'level', false, false, 50, '{"shape":"suit","main":"#f6f2ff","shade":"#c9c2ea","trim":"#ffc23d"}', 54),
-- worn while VIP
('outfit_vip_gold',   'outfit', 'legendary', 'VIP oltin libos', 'Золотой наряд VIP', 'vip', false, false, NULL, '{"shape":"suit","main":"#c98a00","shade":"#6b4800","trim":"#fff4cc"}', 60),
('aura_vip',          'aura', 'legendary', 'VIP aurasi', 'Аура VIP', 'vip', false, false, NULL, '{"shape":"glow","main":"#ffc23d"}', 61),
-- the Founder set for migrated tenseigo users
('aura_founder',      'aura', 'legendary', 'Asoschi aurasi', 'Аура основателя', 'founder', false, false, NULL, '{"shape":"prism","main":"#ff3d9a"}', 70),
('top_founder',       'top', 'legendary', 'Asoschi kurtkasi', 'Куртка основателя', 'founder', false, false, NULL, '{"shape":"jacket","main":"#2a0f3a","shade":"#180824","trim":"#ff3d9a"}', 71);
