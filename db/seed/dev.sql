-- Development sample data: fictional titles, a public test HLS stream.
-- Idempotent: safe to run repeatedly. Never run in production (cmd/seed refuses).

INSERT INTO fandubs (slug, name, verified) VALUES
('neon-voice', 'Neon Voice', true),
('kitsune-dub', 'Kitsune Dub', false)
ON CONFLICT (slug) DO NOTHING;

INSERT INTO anime (slug, title_uz, title_ru, title_original, synopsis_uz, synopsis_ru, kind, status, year, season,
                   episodes_total, age_rating, score, access_tier, views) VALUES
('neon-ronin', 'Neon Ronin', 'Неоновый ронин', 'Neon Rōnin',
 'Tungi shaharda yolg''iz samuray yo''qolgan xotiralarini qidiradi.',
 'Одинокий самурай ищет утраченные воспоминания в ночном городе.',
 'tv', 'airing', 2026, 'fall', 12, '16+', 8.70, '', 1200),
('sky-guild-academy', 'Osmon gildiyasi akademiyasi', 'Академия небесной гильдии', 'Sora Girudo Gakuen',
 'Ovchi bo''lishni orzu qilgan qiz E-rankdan boshlaydi.',
 'Девушка, мечтающая стать охотницей, начинает с ранга E.',
 'tv', 'finished', 2025, 'spring', 6, '12+', 7.90, '', 3400),
('last-train-to-aoi', 'Aoi tomon so''nggi poyezd', 'Последний поезд в Аои', 'Aoi e no Shūden',
 'Bir kechalik sayohat, bir umrlik do''stlik.',
 'Одна ночная поездка, дружба на всю жизнь.',
 'movie', 'finished', 2024, 'summer', 1, '12+', 8.20, '', 900),
('crystal-crown', 'Billur toj', 'Хрустальная корона', 'Kurisutaru Kuraun',
 'Faqat VIP uchun: taxt uchun kurash.',
 'Только для VIP: борьба за трон.',
 'tv', 'airing', 2026, 'fall', 12, '16+', 9.10, 'vip', 150)
ON CONFLICT (slug) DO NOTHING;

INSERT INTO anime_genres (anime_id, genre_id)
SELECT a.id, g.id FROM anime a JOIN genres g ON (a.slug, g.slug) IN (
    ('neon-ronin', 'action'), ('neon-ronin', 'sci-fi'), ('neon-ronin', 'drama'),
    ('sky-guild-academy', 'fantasy'), ('sky-guild-academy', 'adventure'), ('sky-guild-academy', 'comedy'),
    ('last-train-to-aoi', 'drama'), ('last-train-to-aoi', 'slice-of-life'),
    ('crystal-crown', 'fantasy'), ('crystal-crown', 'action'))
ON CONFLICT DO NOTHING;

-- Episodes: original audio for all, plus a Neon Voice dub for Neon Ronin.
-- Neon Ronin's newest episode is still in its VIP-early window.
INSERT INTO episodes (anime_id, fandub_id, number, title, hls_url, duration_seconds, op_start, op_end, ed_start,
                      status, released_at, early_until)
SELECT a.id, NULL::bigint, n, '',
       'https://test-streams.mux.dev/x36xhzz/x36xhzz.m3u8', 596, 10, 40, 560, 'published',
       now() - make_interval(days => (s.total - n) * 7),
       CASE WHEN a.slug = 'neon-ronin' AND n = s.total THEN now() + interval '6 hours' END
FROM (VALUES ('neon-ronin', 5), ('sky-guild-academy', 6), ('last-train-to-aoi', 1), ('crystal-crown', 3)) s(slug, total)
JOIN anime a ON a.slug = s.slug
CROSS JOIN LATERAL generate_series(1, s.total) n
ON CONFLICT ON CONSTRAINT episodes_unique_number DO NOTHING;

INSERT INTO episodes (anime_id, fandub_id, number, title, hls_url, duration_seconds, op_start, op_end, ed_start,
                      status, released_at)
SELECT a.id, f.id, n, '', 'https://test-streams.mux.dev/x36xhzz/x36xhzz.m3u8', 596, 10, 40, 560,
       'published', now() - make_interval(days => (5 - n) * 7) + interval '1 day'
FROM anime a JOIN fandubs f ON f.slug = 'neon-voice'
CROSS JOIN LATERAL generate_series(1, 4) n
WHERE a.slug = 'neon-ronin'
ON CONFLICT ON CONSTRAINT episodes_unique_number DO NOTHING;

-- A sponsor clip (the same public test stream, rewarded after 20 seconds).
INSERT INTO sponsor_clips (title, video_url, link_url, duration_seconds, daily_cap)
SELECT 'Neon Cola', 'https://test-streams.mux.dev/x36xhzz/x36xhzz.m3u8', 'https://example.com/neon-cola', 20, 0
WHERE NOT EXISTS (SELECT 1 FROM sponsor_clips WHERE title = 'Neon Cola');
