"""Settings from the environment. Nothing secret or server-specific lives in code."""
import os
from dataclasses import dataclass, field


def _env(name: str, default: str = "") -> str:
    return os.environ.get(name, default).strip()


def _list(name: str, default: str = "") -> list[str]:
    return [x.strip() for x in _env(name, default).split(",") if x.strip()]


def _tg(v: str) -> str:
    """A Telegram handle or link as t.me/<name>; empty stays empty."""
    v = v.strip().removeprefix("https://").removeprefix("http://").removeprefix("@")
    if not v:
        return ""
    return v if v.startswith("t.me/") else "t.me/" + v


@dataclass
class Settings:
    # Shared with the Go API (YUUKI_KEY there). Required outside development.
    internal_key: str = ""
    database_url: str = ""
    site_url: str = "https://tensei.uz"
    support: str = ""      # t.me link or https URL for help and anime requests
    bot: str = ""          # t.me/<bot>
    channel: str = ""      # t.me/<channel>
    catalog_refresh: float = 1800.0
    timeout: float = 45.0

    openrouter_key: str = ""
    openrouter_models: list[str] = field(default_factory=list)
    groq_key: str = ""
    groq_models: list[str] = field(default_factory=list)
    local_url: str = ""    # llama-server (OpenAI-compatible) running our own model
    local_model: str = "yuuki"
    local_first: bool = False

    @classmethod
    def from_env(cls) -> "Settings":
        support = _env("SUPPORT_URL")
        return cls(
            internal_key=_env("INTERNAL_API_KEY"),
            database_url=_env("DATABASE_URL"),
            site_url=_env("SITE_URL", "https://tensei.uz").rstrip("/"),
            support=support if support.startswith("https://") else _tg(support),
            bot=_tg(_env("BOT_USERNAME")),
            channel=_tg(_env("CHANNEL_URL")),
            catalog_refresh=float(_env("CATALOG_REFRESH", "1800")),
            timeout=float(_env("LLM_TIMEOUT", "45")),
            openrouter_key=_env("OPENROUTER_API_KEY"),
            openrouter_models=_list("OPENROUTER_MODELS", "google/gemini-2.5-flash-lite"),
            groq_key=_env("GROQ_API_KEY"),
            groq_models=_list("GROQ_MODELS", "openai/gpt-oss-120b,llama-3.3-70b-versatile,llama-3.1-8b-instant"),
            local_url=_env("LOCAL_LLM_URL").rstrip("/"),
            local_model=_env("LOCAL_LLM_MODEL", "yuuki"),
            local_first=_env("LOCAL_LLM_FIRST") in ("1", "true", "yes"),
        )

    @property
    def site_host(self) -> str:
        return self.site_url.removeprefix("https://").removeprefix("http://")
