"""ai_service: Yuuki's brain behind the Go API.

    uvicorn yuuki.main:app --host 0.0.0.0 --port 8001

The Go API owns sign-in, daily limits, chat history and quests. It calls POST /yuuki/chat with
the shared key in X-Internal-Key; this service answers from rules, the catalog and an LLM.
"""
import asyncio
import contextlib
import hmac
import logging
import time

from fastapi import FastAPI, HTTPException, Request
from fastapi.responses import JSONResponse
from pydantic import BaseModel, Field, field_validator

from .guard import guard
from .prompt import system_prompt, user_block
from .providers import Chain
from .retrieve import Catalog
from .router import Ctx, add_link, context_for, is_ru, route
from .settings import Settings

log = logging.getLogger("yuuki")
HISTORY = 6       # turns sent to the model, the question included
MAX_QUESTION = 1000


class Message(BaseModel):
    role: str
    content: str = Field(max_length=8000)


class Quest(BaseModel):
    title: str = Field(max_length=200)
    progress: int = 0
    goal: int = 1


class ChatRequest(BaseModel):
    lang: str = "uz"
    name: str = Field("", max_length=100)
    messages: list[Message] = Field(max_length=50)
    quests: list[Quest] = Field(default_factory=list, max_length=20)

    @field_validator("quests", mode="before")
    @classmethod
    def _null_quests(cls, v):
        return [] if v is None else v


class ChatReply(BaseModel):
    reply: str
    via: str  # "rule" or "model"


def create_app(s: Settings | None = None, chain: Chain | None = None, catalog: Catalog | None = None) -> FastAPI:
    s = s or Settings.from_env()
    chain = chain or Chain(s)
    state = {"cat": catalog or Catalog([]), "loaded_at": 0.0}

    async def refresh_forever():
        import asyncpg

        from .catalog_db import load_cards
        while True:
            try:
                conn = await asyncpg.connect(s.database_url)
                try:
                    cards = await load_cards(conn, s.site_url)
                finally:
                    await conn.close()
                state.update(cat=Catalog(cards), loaded_at=time.time())
                log.info("yuuki: catalog has %d anime", len(cards))
            except Exception as e:  # keep serving the last good catalog
                log.warning("yuuki: catalog load failed: %r", e)
            await asyncio.sleep(s.catalog_refresh)

    @contextlib.asynccontextmanager
    async def lifespan(_app):
        task = asyncio.create_task(refresh_forever()) if s.database_url and catalog is None else None
        yield
        if task:
            task.cancel()

    app = FastAPI(title="tensei-ai", lifespan=lifespan, docs_url=None, redoc_url=None, openapi_url=None)

    @app.middleware("http")
    async def internal_only(request: Request, call_next):
        if request.url.path != "/health":
            got = request.headers.get("X-Internal-Key", "")
            if not s.internal_key or not hmac.compare_digest(got.encode(), s.internal_key.encode()):
                return JSONResponse({"detail": "unauthorized"}, status_code=401)
        return await call_next(request)

    @app.get("/health")
    async def health():
        cat = state["cat"]
        return {"ok": True, "anime": len(cat.items), "providers": len(chain.providers),
                "catalog_age_s": int(time.time() - state["loaded_at"]) if state["loaded_at"] else None}

    @app.post("/yuuki/chat", response_model=ChatReply)
    async def chat(req: ChatRequest):
        hist = [{"role": m.role, "content": m.content.strip()} for m in req.messages
                if m.role in ("user", "assistant") and m.content.strip()][-HISTORY:]
        while hist and hist[0]["role"] != "user":
            hist.pop(0)
        if not hist or hist[-1]["role"] != "user":
            raise HTTPException(400, "the last message must be from the user")
        q = hist[-1]["content"][:MAX_QUESTION]
        hist[-1]["content"] = q
        cat = state["cat"]
        ctx = Ctx(site=s.site_url, support=s.support, bot=s.bot, channel=s.channel,
                  lang="ru" if req.lang == "ru" else "uz", name=req.name.strip(),
                  quests=[q_.model_dump() for q_ in req.quests])

        fixed = route(q, cat, ctx)
        if fixed:
            return ChatReply(reply=fixed, via="rule")

        watchable = sum(1 for c in cat.items if c["episodes_on_site"])
        system = "\n\n".join(x for x in (system_prompt(ctx, len(cat.items), watchable), context_for(q, cat), user_block(ctx)) if x)
        if is_ru(q, ctx.lang):
            system += "\n\nОтвечай по-русски."
        try:
            raw, via = await chain.complete([{"role": "system", "content": system}, *hist])
        except RuntimeError:
            raise HTTPException(503, "yuuki is busy")
        fallback = ("Не нашла точно 🤔 Напиши название иначе." if is_ru(q, ctx.lang) else
                    "Aniq topa olmadim 🤔 Nomini boshqacha yozib ko'r.")
        text, removed = guard(raw, system, s.site_url, fallback)
        if removed:
            log.info("yuuki: guard removed %d invented links (%s)", len(removed), via)
        return ChatReply(reply=add_link(q, text, cat), via="model")

    return app


app = create_app()
