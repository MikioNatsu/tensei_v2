# Tensei v2 — working rules

Anime streaming platform with a game layer. The spec is `docs/DESIGN.md`; read the relevant section before building a feature. If code and spec disagree, ask, then update whichever is wrong.

## Layout
- `cmd/{api,worker,bot,migrate}` — binaries (`bot` long-polls Telegram; run one per token)
- `internal/platform/*` — shared infrastructure: config, db (pool, migrator, InTx), auth, httpx, ratelimit, clientip, queue, redisx, storage, tz, logx
- `internal/store` — sqlc-generated queries (`db/queries/*.sql` → `make sqlc`); hand-written helpers go in separate files
- `internal/<module>` — domain modules (economy, progress, catalog, social, avatar, fandub, sponsor, payments, city, admin)
- `internal/api` — router; modules mount under `/api/v1`
- `db/migrations` — `NNNNNN_name.up.sql` + `.down.sql`, embedded into the binaries
- `web/` — Next.js; read `web/AGENTS.md` first
- `ai_service/` — Python FastAPI behind the API (Yuuki); see its README

## Rules
- **Economy numbers are never hardcoded.** Energy, prices, rewards, caps live in `economy_config` (seeded by migrations, editable in admin). Add a new number as a migration seed row.
- **Every balance change writes a ledger row in the same transaction** (`db.InTx`). Rewards and payment webhooks use an `idem_key`.
- **Time:** days/weeks reset in Asia/Tashkent; use `internal/platform/tz`, never `time.Local`.
- **Roles that matter are re-read from the DB** (`auth.RequireRole`), not trusted from the token.
- **Never store raw IPs**: `clientip.Hash`.
- Errors to clients: `httpx.Error(w, status, code, message)`; `code` is stable, `message` is human.
- Migrations: never edit one that is on `main`; add a new one. Every up has a working down (the integration test runs up → down all → up).
- UI text in Uzbek and Russian.
- This repo is **public**: no secrets, server addresses or personal data in code, docs, commits or tests.

## Checks before pushing
```bash
gofmt -l .            # must print nothing
go vet ./...
cd db && sqlc diff    # generated code matches queries
TENSEI_TEST_DB=postgres://postgres:postgres@127.0.0.1:5432/tensei_test?sslmode=disable go test -race ./...
cd web && npm run lint && npm run typecheck && npm run build
cd ai_service && python -m pytest -q
```
