"""Catalog cards straight from the v2 Postgres schema.

New anime and newly published episodes show up at the next refresh.
"""
import collections
from datetime import datetime

KIND = {"tv": "TV", "movie": "MOVIE", "ova": "OVA", "ona": "ONA", "special": "SPECIAL"}
STATUS = {"airing": "Davom etmoqda", "finished": "Tugagan", "announced": "Hali chiqmagan"}

ANIME = """
SELECT id, slug, title_uz, title_ru, title_original, kind, status, year, episodes_total,
       score, synopsis_uz, access_tier, next_episode_number, next_episode_at
FROM anime WHERE archived_at IS NULL"""
GENRES = """
SELECT ag.anime_id, g.slug, g.name_uz FROM anime_genres ag JOIN genres g ON g.id = ag.genre_id"""
# Episodes anyone can watch now (VIP early access still counts: the episode is out).
EPISODES = """
SELECT e.anime_id, e.number, f.name AS fandub
FROM episodes e LEFT JOIN fandubs f ON f.id = e.fandub_id AND f.archived_at IS NULL
WHERE e.status = 'published' AND (e.released_at IS NULL OR e.released_at <= now())"""


def build_cards(anime, genres, episodes, site_url: str) -> list[dict]:
    """Rows (mappings) from the three queries -> cards. Pure, so tests need no database."""
    gen = collections.defaultdict(list)
    for r in genres:
        gen[r["anime_id"]].append((r["slug"], r["name_uz"]))
    eps = collections.defaultdict(list)
    for r in episodes:
        eps[r["anime_id"]].append(r)

    by_genre = collections.defaultdict(set)
    for a in anime:
        for slug, _ in gen[a["id"]]:
            by_genre[slug].add(a["id"])
    titles = {a["id"]: a["title_uz"] for a in anime}
    watchable = {a["id"] for a in anime if eps[a["id"]]}

    cards = []
    for a in anime:
        g = gen[a["id"]]
        slugs = {s for s, _ in g}
        nums = sorted({int(e["number"]) for e in eps[a["id"]]})
        # Similar: watchable titles sharing the most genres (the catalog has no similarity table yet).
        overlap = collections.Counter(i for s in slugs for i in by_genre[s] if i != a["id"] and i in watchable)
        nxt = a["next_episode_at"]
        cards.append({
            "id": a["id"], "slug": a["slug"],
            "title_uz": a["title_uz"], "title_ru": a["title_ru"] or None,
            "title_en": a["title_original"] or None, "title_romaji": a["title_original"] or a["title_uz"],
            "synonyms": [],
            "year": a["year"], "format": KIND.get(a["kind"], a["kind"]),
            "status": STATUS.get(a["status"], a["status"]),
            "genres": sorted(slugs), "genres_uz": [n for _, n in g],
            "total_episodes": a["episodes_total"],
            "episodes_on_site": len(nums), "last_episode_on_site": nums[-1] if nums else None,
            "fandubs": sorted({e["fandub"] for e in eps[a["id"]] if e["fandub"]}),
            "score": float(a["score"]) if a["score"] is not None else None,
            "vip": a["access_tier"] == "vip",
            "next_episode_number": a["next_episode_number"],
            "next_episode_at": nxt.isoformat() if isinstance(nxt, datetime) else nxt,
            "description_uz": (a["synopsis_uz"] or "").strip(),
            "similar": [titles[i] for i, _ in overlap.most_common(4)],
            "url": f"{site_url}/anime/{a['slug']}",
        })
    return cards


async def load_cards(conn, site_url: str) -> list[dict]:
    """conn: an asyncpg connection."""
    return build_cards(await conn.fetch(ANIME), await conn.fetch(GENRES), await conn.fetch(EPISODES), site_url)
