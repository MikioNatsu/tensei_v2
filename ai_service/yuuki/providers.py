"""LLM providers, tried in order: OpenRouter, Groq models, then our own model in llama-server
(or our own model first with LOCAL_LLM_FIRST). All speak the OpenAI chat-completions API.

A provider that answers 401/402/403/404/429 is skipped for a while.
"""
import logging
import time
from dataclasses import dataclass

import httpx

from .settings import Settings

log = logging.getLogger("yuuki")

COOLDOWN = {402: 1800, 429: 300, 404: 86400, 401: 3600, 403: 3600}
MAX_TOKENS = 400


@dataclass(frozen=True)
class Provider:
    name: str
    url: str
    key: str
    model: str
    extra: tuple = ()  # extra body fields as pairs

    @property
    def id(self) -> str:
        return f"{self.name}/{self.model}"


class Chain:
    def __init__(self, s: Settings, transport: httpx.AsyncBaseTransport | None = None):
        self.s = s
        self.transport = transport
        self.cool: dict[str, float] = {}
        out: list[Provider] = []
        if s.openrouter_key and s.openrouter_models:
            m = s.openrouter_models
            extra = (("models", tuple(m[:3])),) if len(m) > 1 else ()
            out.append(Provider("openrouter", "https://openrouter.ai/api/v1/chat/completions", s.openrouter_key, m[0], extra))
        for m in s.groq_models if s.groq_key else []:
            out.append(Provider("groq", "https://api.groq.com/openai/v1/chat/completions", s.groq_key, m))
        if s.local_url:
            local = Provider("local", f"{s.local_url}/v1/chat/completions", "", s.local_model)
            out.insert(0, local) if s.local_first else out.append(local)
        self.providers = out

    def ready(self) -> list[Provider]:
        now = time.time()
        ok = [p for p in self.providers if self.cool.get(p.id, 0) <= now]
        return ok or self.providers  # all cooling down: try anyway rather than never answer

    async def complete(self, messages: list[dict]) -> tuple[str, str]:
        """-> (text, provider id). Raises RuntimeError when no provider answers."""
        errors = []
        async with httpx.AsyncClient(timeout=self.s.timeout, transport=self.transport) as client:
            for p in self.ready():
                body = {"model": p.model, "messages": messages, "max_tokens": MAX_TOKENS, "temperature": 0.4}
                body.update({k: list(v) if isinstance(v, tuple) else v for k, v in p.extra})
                headers = {"Authorization": f"Bearer {p.key}"} if p.key else {}
                if p.name == "openrouter":
                    headers |= {"HTTP-Referer": self.s.site_url, "X-Title": "Yuuki"}
                try:
                    r = await client.post(p.url, json=body, headers=headers)
                except httpx.HTTPError as e:
                    errors.append(f"{p.id}: {type(e).__name__}")
                    continue
                if r.status_code != 200:
                    if r.status_code in COOLDOWN:
                        self.cool[p.id] = time.time() + COOLDOWN[r.status_code]
                    errors.append(f"{p.id}: {r.status_code}")
                    continue
                try:
                    text = (r.json()["choices"][0]["message"]["content"] or "").strip()
                except (ValueError, KeyError, IndexError, TypeError):
                    errors.append(f"{p.id}: bad body")
                    continue
                if text:
                    return text, p.id
                errors.append(f"{p.id}: empty")
        log.warning("yuuki: no provider answered: %s", "; ".join(errors) or "none configured")
        raise RuntimeError("no provider answered")
