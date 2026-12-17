import json
from datetime import datetime, timezone

import httpx
import pytest
from fastapi.testclient import TestClient

from yuuki.catalog_db import build_cards
from yuuki.guard import guard
from yuuki.main import create_app
from yuuki.providers import Chain
from yuuki.retrieve import Catalog
from yuuki.router import Ctx, route
from yuuki.settings import Settings

SITE = "https://example.test"


def cards():
    anime = [
        {"id": 1, "slug": "neon-ronin", "title_uz": "Neon Ronin", "title_ru": "Неоновый ронин", "title_original": "Neon Ronin",
         "kind": "tv", "status": "airing", "year": 2026, "episodes_total": 12, "score": 8.4, "synopsis_uz": "Samuray shaharda.",
         "access_tier": "", "next_episode_number": 4, "next_episode_at": datetime(2026, 12, 20, 15, tzinfo=timezone.utc)},
        {"id": 2, "slug": "sakura-letters", "title_uz": "Sakura maktublari", "title_ru": "", "title_original": "Sakura Letters",
         "kind": "movie", "status": "finished", "year": 2024, "episodes_total": 1, "score": None, "synopsis_uz": "",
         "access_tier": "vip", "next_episode_number": None, "next_episode_at": None},
        {"id": 3, "slug": "iron-garden", "title_uz": "Temir bog'", "title_ru": "", "title_original": "Iron Garden",
         "kind": "tv", "status": "announced", "year": None, "episodes_total": None, "score": None, "synopsis_uz": "",
         "access_tier": "", "next_episode_number": None, "next_episode_at": None},
    ]
    genres = [{"anime_id": 1, "slug": "action", "name_uz": "Jangari"},
              {"anime_id": 2, "slug": "romance", "name_uz": "Romantika"},
              {"anime_id": 3, "slug": "action", "name_uz": "Jangari"}]
    episodes = [{"anime_id": 1, "number": n, "fandub": "AniUz"} for n in (1, 2, 3)] + [
        {"anime_id": 2, "number": 1, "fandub": None}]
    return build_cards(anime, genres, episodes, SITE)


def ctx(**kw):
    return Ctx(site=SITE, support="t.me/help_team", bot="t.me/test_bot", **kw)


def test_cards():
    c = {x["slug"]: x for x in cards()}
    assert c["neon-ronin"]["episodes_on_site"] == 3 and c["neon-ronin"]["fandubs"] == ["AniUz"]
    assert c["neon-ronin"]["format"] == "TV" and c["neon-ronin"]["status"] == "Davom etmoqda"
    assert c["neon-ronin"]["next_episode_at"].startswith("2026-12-20")
    assert c["sakura-letters"]["vip"] and c["sakura-letters"]["fandubs"] == []
    assert c["iron-garden"]["similar"] == ["Neon Ronin"]  # watchable, shares a genre
    assert c["neon-ronin"]["url"] == SITE + "/anime/neon-ronin"
    text = Catalog.card_text(c["sakura-letters"])
    assert "VIP" in text and "Havola: " + SITE in text


def test_search_and_context():
    cat = Catalog(cards())
    assert cat.search("neon ronin bormi")[0]["slug"] == "neon-ronin"
    assert cat.search("romantika film")[0]["slug"] == "sakura-letters"
    assert "Keyingi qism: 4-qism, 2026-12-20" in cat.context("neon ronin")


def test_rules():
    cat = Catalog(cards())
    assert route("salom", cat, ctx(name="Aziz")).startswith("Salom, Aziz!")
    assert "Привет" in route("привет", cat, ctx())
    assert "18+" in route("hentai bormi", cat, ctx())
    assert "t.me/help_team" in route("premium qanday olaman", cat, ctx())
    assert "/premium" in route("premium qanday olaman", cat, ctx())
    assert "t.me/test_bot" in route("telegram bot bormi", cat, ctx())
    assert route("qaysi anime yaxshi, tavsiya qil", cat, ctx()).startswith("Mayli!")
    assert route("Naruto bormi", cat, ctx()).startswith("Topa olmadim")
    assert route("neon ronin haqida gapirib ber", cat, ctx()) is None  # goes to the model
    # No support link configured: no invented one either.
    bare = Ctx(site=SITE)
    assert "t.me" not in route("parolni unutdim", cat, bare)
    assert route("telegram bormi", cat, bare) is None or "t.me" not in route("telegram bormi", cat, bare)


def test_quest_rule():
    cat = Catalog(cards())
    reply = route("qaysi vazifalarim bor?", cat, ctx(quests=[{"title": "2 qism ko'r", "progress": 1, "goal": 2}]))
    assert "1. 2 qism ko'r — 1/2" in reply and SITE + "/quests" in reply
    assert "ochiq topshirigʻing yoʻq" in route("vazifalar", cat, ctx())


def test_guard():
    context = f"Havola: {SITE}/anime/neon-ronin"
    text, removed = guard(f"Ko'r: {SITE}/anime/neon-ronin\n1. Yolg'on {SITE}/anime/fake\n2. Bor {SITE}/anime/neon-ronin.",
                          context, SITE, "fallback")
    assert removed == [f"{SITE}/anime/fake"]
    assert text == f"Ko'r: {SITE}/anime/neon-ronin\n1. Bor {SITE}/anime/neon-ronin."
    assert guard(f"{SITE}/anime/fake", context, SITE, "fallback") == ("fallback", [f"{SITE}/anime/fake"])


class FakeLLM(httpx.AsyncBaseTransport):
    def __init__(self, answers):
        self.answers = list(answers)
        self.requests = []

    async def handle_async_request(self, request):
        self.requests.append((str(request.url), json.loads(request.content)))
        status, body = self.answers.pop(0)
        return httpx.Response(status, json=body)


def ok(text):
    return 200, {"choices": [{"message": {"role": "assistant", "content": text}}]}


def client(answers, key="secret"):
    s = Settings(internal_key=key, site_url=SITE, support="t.me/help_team",
                 openrouter_key="or", openrouter_models=["m1"], groq_key="gq", groq_models=["g1"])
    fake = FakeLLM(answers)
    app = create_app(s, Chain(s, transport=fake), Catalog(cards()))
    return TestClient(app), fake


def ask(c, text, key="secret", **kw):
    return c.post("/yuuki/chat", headers={"X-Internal-Key": key},
                  json={"lang": "uz", "messages": [{"role": "user", "content": text}], **kw})


def test_key_required():
    c, _ = client([])
    assert c.get("/health").json()["anime"] == 3
    assert ask(c, "salom", key="wrong").status_code == 401
    c2, _ = client([], key="")
    assert ask(c2, "salom", key="").status_code == 401  # no key configured: closed


def test_rule_reply_skips_the_model():
    c, fake = client([])
    r = ask(c, "salom", name="Aziz")
    assert r.status_code == 200 and r.json()["via"] == "rule" and "Aziz" in r.json()["reply"]
    assert fake.requests == []
    # Go sends null for an empty list.
    r = c.post("/yuuki/chat", headers={"X-Internal-Key": "secret"},
               json={"lang": "ru", "name": "", "quests": None, "messages": [{"role": "user", "content": "привет"}]})
    assert r.status_code == 200 and "Юки" in r.json()["reply"]


def test_model_reply_with_fallback_and_guard():
    # OpenRouter is out of credits, Groq answers with one real and one invented link.
    c, fake = client([(402, {}), ok(f"Neon Ronin zo'r 🔥 {SITE}/anime/neon-ronin\nYana: {SITE}/anime/made-up")])
    r = ask(c, "neon ronin haqida gapir", quests=[{"title": "Yuuki bilan gaplash", "progress": 0, "goal": 1}],
            messages=[{"role": "assistant", "content": "eski"}, {"role": "user", "content": "neon ronin haqida gapir"}])
    assert r.status_code == 200, r.text
    assert r.json() == {"reply": f"Neon Ronin zo'r 🔥 {SITE}/anime/neon-ronin\nYana", "via": "model"}
    url, body = fake.requests[1]
    assert "groq" in url and body["model"] == "g1"
    system = body["messages"][0]["content"]
    assert "Neon Ronin" in system and "Yuuki bilan gaplash: 0/1" in system and "t.me/help_team" in system
    assert [m["role"] for m in body["messages"][1:]] == ["user"]  # a leading assistant turn is dropped
    # OpenRouter is now cooling down and skipped.
    fake.answers.append(ok("Neon Ronin — jangari"))
    ask(c, "neon ronin qachon chiqadi")
    assert "groq" in fake.requests[2][0]


def test_busy_when_no_provider_answers():
    c, _ = client([(500, {}), (500, {})])
    assert ask(c, "neon ronin haqida gapir").status_code == 503


@pytest.mark.parametrize("msgs", [[], [{"role": "assistant", "content": "hi"}]])
def test_bad_history(msgs):
    c, _ = client([])
    r = c.post("/yuuki/chat", headers={"X-Internal-Key": "secret"}, json={"messages": msgs})
    assert r.status_code == 400
