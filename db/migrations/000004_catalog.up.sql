-- Catalog: anime, genres, fandub studios (minimal; studio features come later), episodes.
CREATE EXTENSION IF NOT EXISTS pg_trgm;

CREATE TABLE genres (
    id      serial PRIMARY KEY,
    slug    text NOT NULL UNIQUE,
    name_uz text NOT NULL,
    name_ru text NOT NULL
);

CREATE TABLE fandubs (
    id         bigserial PRIMARY KEY,
    slug       text NOT NULL UNIQUE,
    name       text NOT NULL,
    avatar_url text NOT NULL DEFAULT '',
    verified   boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE anime (
    id             bigserial PRIMARY KEY,
    slug           text NOT NULL UNIQUE CHECK (slug ~ '^[a-z0-9]+(-[a-z0-9]+)*$'),
    title_uz       text NOT NULL,
    title_ru       text NOT NULL DEFAULT '',
    title_original text NOT NULL DEFAULT '',
    synopsis_uz    text NOT NULL DEFAULT '',
    synopsis_ru    text NOT NULL DEFAULT '',
    poster_url     text NOT NULL DEFAULT '',
    banner_url     text NOT NULL DEFAULT '',
    kind           text NOT NULL DEFAULT 'tv' CHECK (kind IN ('tv', 'movie', 'ova', 'ona', 'special')),
    status         text NOT NULL DEFAULT 'airing' CHECK (status IN ('announced', 'airing', 'finished')),
    year           integer CHECK (year BETWEEN 1950 AND 2100),
    season         text CHECK (season IN ('winter', 'spring', 'summer', 'fall')),
    episodes_total integer CHECK (episodes_total > 0),
    age_rating     text NOT NULL DEFAULT '',
    score          numeric(4, 2) CHECK (score BETWEEN 0 AND 10),
    access_tier    text NOT NULL DEFAULT '' CHECK (access_tier IN ('', 'vip')), -- 'vip' = VIP-exclusive title
    mal_id         integer UNIQUE,
    anilist_id     integer UNIQUE,
    views          bigint NOT NULL DEFAULT 0,
    search_text    text GENERATED ALWAYS AS (lower(title_uz || ' ' || title_ru || ' ' || title_original)) STORED,
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    archived_at    timestamptz
);
CREATE INDEX anime_search_trgm_idx ON anime USING gin (search_text gin_trgm_ops);
CREATE INDEX anime_listing_idx ON anime (created_at DESC) WHERE archived_at IS NULL;

CREATE TABLE anime_genres (
    anime_id bigint NOT NULL REFERENCES anime (id) ON DELETE CASCADE,
    genre_id integer NOT NULL REFERENCES genres (id) ON DELETE CASCADE,
    PRIMARY KEY (anime_id, genre_id)
);
CREATE INDEX anime_genres_genre_idx ON anime_genres (genre_id);

CREATE TABLE episodes (
    id               bigserial PRIMARY KEY,
    anime_id         bigint NOT NULL REFERENCES anime (id) ON DELETE CASCADE,
    fandub_id        bigint REFERENCES fandubs (id) ON DELETE SET NULL, -- NULL = original audio with subtitles
    number           integer NOT NULL CHECK (number > 0),
    title            text NOT NULL DEFAULT '',
    hls_url          text NOT NULL DEFAULT '', -- master playlist on the CDN, under a random key
    duration_seconds integer NOT NULL DEFAULT 0 CHECK (duration_seconds >= 0),
    op_start         integer,
    op_end           integer,
    ed_start         integer,
    status           text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'processing', 'published')),
    released_at      timestamptz,
    early_until      timestamptz, -- VIP-only until this time
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT episodes_unique_number UNIQUE NULLS NOT DISTINCT (anime_id, fandub_id, number),
    CHECK (op_end IS NULL OR op_start IS NULL OR op_end > op_start)
);
CREATE INDEX episodes_anime_idx ON episodes (anime_id, number);
CREATE INDEX episodes_released_idx ON episodes (released_at DESC) WHERE status = 'published';

INSERT INTO genres (slug, name_uz, name_ru) VALUES
('action', 'Jangari', 'Экшен'), ('adventure', 'Sarguzasht', 'Приключения'), ('comedy', 'Komediya', 'Комедия'),
('drama', 'Drama', 'Драма'), ('fantasy', 'Fantastika', 'Фэнтези'), ('isekai', 'Isekai', 'Исекай'),
('romance', 'Romantika', 'Романтика'), ('sci-fi', 'Ilmiy fantastika', 'Научная фантастика'),
('slice-of-life', 'Kundalik hayot', 'Повседневность'), ('sports', 'Sport', 'Спорт'),
('mystery', 'Sirli', 'Детектив'), ('horror', 'Qo''rqinchli', 'Ужасы'), ('mecha', 'Mexa', 'Меха'),
('school', 'Maktab', 'Школа'), ('supernatural', 'G''ayritabiiy', 'Сверхъестественное'),
('psychological', 'Psixologik', 'Психологическое'), ('shounen', 'Shounen', 'Сёнэн'), ('seinen', 'Seinen', 'Сэйнэн');
