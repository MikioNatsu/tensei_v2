"""Small catalog retriever for Yuuki: fuzzy title match plus genre, format and ongoing hints.

    cat = Catalog(cards)                       # cards from catalog_db.load_cards()
    context = cat.context("12 qismli romantika bormi?")
"""
import collections
import difflib
import re

GENRE_WORDS = {
    "action": ["jangari", "jang", "экшн", "боевик", "action", "boevik"],
    "adventure": ["sarguzasht", "приключ", "adventure"],
    "comedy": ["komediya", "kulgili", "кулгили", "комедия", "comedy", "prikol", "smeshn"],
    "drama": ["drama", "драма"],
    "fantasy": ["fantastika", "fantasy", "фэнтези", "fentezi", "sehr", "magiya"],
    "romance": ["romantika", "romantik", "romance", "романтик", "sevgi", "muhabbat", "любов", "ramant", "ramot", "rimant", "romant", "ramont"],
    "mystery": ["sirli", "detektiv", "детектив", "mystery", "misteriya"],
    "psychological": ["psixolog", "психолог", "psycholog"],
    "sci-fi": ["ilmiy", "sci-fi", "kosmos", "robot", "научн", "фантастик"],
    "slice-of-life": ["kundalik", "повседнев", "slice of life", "hayotiy"],
    "supernatural": ["g'ayritabiiy", "gayritabiiy", "сверхъест", "supernatural", "arvoh", "jin"],
    "sports": ["sport", "спорт", "futbol", "voleybol", "basketbol"],
    "horror": ["qo'rqinchli", "qorqinchli", "ужас", "horror", "даҳшат", "dahshat"],
    "mecha": ["mexa", "mecha", "меха"],
    "isekai": ["isekai", "исекай", "boshqa dunyo"],
    "school": ["maktab", "школ", "school"],
}
MOVIE_WORDS = ["film", "kino", "фильм", "movie", "полнометраж"]
ONGOING_WORDS = ["ongoing", "онгоинг", "davom et", "yangi qism", "chiqayotgan", "hozir chiq"]
SHORT_RE = re.compile(r"(\d{1,2})\s*(?:ta\s*)?(?:qism|seriya|серий|эп|ep)")


STOP = {"yangi", "hatto", "tensei", "tenseii", "anime", "animesi", "qism", "qismi", "fasl", "fasli", "haqida", "bilan",
        "senga", "sening", "mening", "menga", "senda", "menda", "bizning", "season", "part", "movie", "film", "the", "no", "wa", "ga", "to", "of", "uchun", "menga", "kerak", "bormi"}


GENRE_STEMS = {"roman", "ramant", "rimant", "romant", "komedi", "jangari", "sarguzasht", "fantast", "drama", "detektiv",
               "psixolog", "triller", "comedy", "action", "adventure", "fantasy", "romance"}


def is_genre_word(w):
    return any(w.startswith(g) for g in GENRE_STEMS)


def norm(s):
    s = (s or "").lower()
    s = re.sub(r"[ʻʼ‘’`´']", "'", s)
    return re.sub(r"[^\w' ]+", " ", s).strip()


class Catalog:
    def __init__(self, items=None):
        self.items = list(items or [])
        self.df = collections.Counter()
        for c in self.items:
            names = [c["title_uz"], c["title_ru"], c["title_en"], c["title_romaji"], c["slug"].replace("-", " ")]
            c["_names"] = [norm(n) for n in names + c["synonyms"] if n]
            self.df.update({w for n in c["_names"] for w in n.split()})

    def _title_score(self, q, c):
        best = 0.0
        for n in c["_names"]:
            if len(n) < 3:
                continue
            if n in q:
                best = max(best, 1.0 + len(n) / 100)          # full title mentioned
                continue
            words = [w for w in n.split() if len(w) > 3 and w not in STOP and not is_genre_word(w)]
            if not words:
                continue
            qwords = [w for w in q.split() if len(w) >= 4 and w not in STOP]

            def seen(w):
                if w in q:
                    return 1.0
                if len(w) >= 5 and any(difflib.SequenceMatcher(None, w, x).ratio() >= 0.8 for x in qwords):
                    return 0.8                                   # typo / transliteration
                return 0.0
            hits = [seen(w) for w in words]
            hit = sum(hits) / len(words)
            rare = any(self.df[w] <= 4 and ((h == 1.0 and len(w) >= 6) or (h and len(w) >= 7)) for w, h in zip(words, hits))  # distinctive word, e.g. "nagatoro"
            if hit >= 0.5 or sum(1 for h in hits if h) >= 2 or rare:   # long titles: 2 words are enough
                best = max(best, 0.4 + 0.5 * hit)
        return best

    def search(self, query, k=5):
        q = norm(query)
        genres = {g for g, ws in GENRE_WORDS.items() if any(w in q for w in ws)}
        want_movie = any(w in q for w in MOVIE_WORDS)
        want_ongoing = any(w in q for w in ONGOING_WORDS)
        m = SHORT_RE.search(q)
        max_eps = int(m.group(1)) if m and "dan" in q[m.end():m.end() + 12] + q else None
        scored = []
        for c in self.items:
            t = self._title_score(q, c)
            s = 3 * t
            if genres:
                s += len(genres & set(c["genres"])) / len(genres)
            if want_movie and c["format"] == "MOVIE":
                s += 0.8
            if want_ongoing and c["status"] == "Davom etmoqda":
                s += 0.8
            if max_eps and c["total_episodes"] and c["total_episodes"] <= max_eps:
                s += 0.5
            if s <= 0:
                continue
            s += 0.6 * (c["episodes_on_site"] > 0) + 0.02 * (c["score"] or 0)   # prefer watchable + good
            scored.append((s, t, c))
        scored.sort(key=lambda x: -x[0])
        if scored and scored[0][1] >= 0.5:                 # a title was named: keep only close matches
            scored = [x for x in scored if x[0] >= 0.4 * scored[0][0]]
        return [c for _, _, c in scored[:k]]

    @staticmethod
    def card_text(c, desc_chars=100):
        if c["episodes_on_site"]:
            avail = f"saytda {c['episodes_on_site']} qism bor (oxirgisi {c['last_episode_on_site']}-qism)"
        else:
            avail = "saytda hali qism yuklanmagan"
        total = f"{c['total_episodes']} qism" if c["total_episodes"] else "qismlar soni noma'lum"
        lines = [
            f"- {c['title_uz']} ({c['title_en'] or c['title_romaji']}) — {c['format']}, {c['year']}, {c['status']}, {total}; {avail}",
            f"  Janr: {', '.join(c['genres_uz'])}" + (f"; reyting: {c['score']}" if c["score"] else ""),
        ]
        if c["fandubs"]:
            lines.append(f"  Ovoz berganlar (fandub): {', '.join(c['fandubs'])}")
        if c["next_episode_number"] and c["next_episode_at"]:
            lines.append(f"  Keyingi qism: {c['next_episode_number']}-qism, {c['next_episode_at'][:10]}")
        if c.get("vip"):
            lines.append("  Faqat VIP obunachilar uchun")
        if desc_chars and c["description_uz"]:
            d = c["description_uz"]
            lines.append("  Qisqacha: " + (d[:desc_chars].rsplit(" ", 1)[0] + "…" if len(d) > desc_chars else d))
        if c["similar"]:
            lines.append(f"  O'xshash: {', '.join(c['similar'][:3])}")
        lines.append(f"  Havola: {c['url']}")
        return "\n".join(lines)

    def context(self, query, k=4):
        hits = self.search(query, k)
        if not hits:
            return "KATALOG: so'rovga mos anime topilmadi."
        return "KATALOG (sayt bazasidan, faqat shu ma'lumotlarga tayan):\n" + "\n".join(self.card_text(c) for c in hits)


