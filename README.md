# Tensei v2

Anime streaming platform that feels like a 2D anime game: fast pages for watching, plus a side-scrolling neon City mode, with energy, currencies, XP ranks, quests and avatars.

- Design spec: [docs/DESIGN.md](docs/DESIGN.md)
- Working rules: [CLAUDE.md](CLAUDE.md)

## Stack
Go 1.26 (chi, pgx + sqlc, asynq) · PostgreSQL 16 · Redis 7 · Next.js 16 · PixiJS (City mode) · Docker Compose.

## Run locally
Needs Go 1.26, Node 22, Postgres 16 and Redis 7 (or `docker compose up -d postgres redis`).

```bash
cp .env.example .env
make api       # http://localhost:8080/healthz, /readyz, /api/v1/meta (applies migrations on start)
make worker
make bot       # the Telegram bot; needs BOT_TOKEN (one process per token)
make web       # http://localhost:3000
```

Database: `make migrate`, `make status`, `go run ./cmd/migrate down 1`. Sample data: `make seed`.
After editing `db/queries/*.sql` or migrations: `make sqlc` (needs [sqlc](https://sqlc.dev) 1.31).

## Tests
```bash
make test                                   # unit tests
TENSEI_TEST_DB=postgres://...tensei_test make test-int   # integration (wipes that database)
```

## Deploy
`docker compose up -d --build` with a filled `.env`. All ports bind to 127.0.0.1; put nginx in front for `tensei.uz` → web and `/api` → api.
