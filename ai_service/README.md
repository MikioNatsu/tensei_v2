# ai_service

Yuuki's brain. The Go API calls `POST /yuuki/chat` with the shared key in `X-Internal-Key`
(`YUUKI_KEY` in the API, `INTERNAL_API_KEY` here). The API keeps sign-in, daily limits,
history and quests; this service answers.

How an answer is made:
1. **Rules** (`yuuki/router.py`): greetings, 18+, video trouble, quests, account questions and
   anime that isn't in the catalog get a fixed reply without a model.
2. **Catalog** (`yuuki/retrieve.py`, `catalog_db.py`): cards built from Postgres every
   `CATALOG_REFRESH` seconds; the best matches go into the prompt.
3. **Model** (`yuuki/providers.py`): OpenRouter, then Groq, then our own model in llama-server
   (or that one first with `LOCAL_LLM_FIRST=1`). A provider that runs out of credit or hits a
   rate limit is skipped for a while.
4. **Guard** (`yuuki/guard.py`): anime links that weren't in the catalog context are removed.

## Settings

| Variable | |
|---|---|
| `INTERNAL_API_KEY` | required; every route but `/health` needs it |
| `DATABASE_URL` | Postgres for catalog cards |
| `SITE_URL` | links in replies (default `https://tensei.uz`) |
| `SUPPORT_URL`, `BOT_USERNAME`, `CHANNEL_URL` | optional help, bot and channel links |
| `OPENROUTER_API_KEY`, `OPENROUTER_MODELS` | comma list; up to 3 are sent as OpenRouter fallbacks |
| `GROQ_API_KEY`, `GROQ_MODELS` | comma list, tried in order |
| `LOCAL_LLM_URL`, `LOCAL_LLM_MODEL`, `LOCAL_LLM_FIRST` | llama-server with our model |
| `LLM_TIMEOUT`, `CATALOG_REFRESH` | seconds |

## Develop

```bash
python -m venv .venv && .venv/bin/pip install -r requirements-dev.txt
.venv/bin/pytest -q
INTERNAL_API_KEY=dev DATABASE_URL=postgres://... .venv/bin/uvicorn yuuki.main:app --port 8001
```
