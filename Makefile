.PHONY: api worker bot migrate status seed sqlc test test-int lint web build up down ai ai-test

api:      ; go run ./cmd/api
worker:   ; go run ./cmd/worker
# needs BOT_TOKEN; only one bot process may run per token
bot:      ; go run ./cmd/bot
migrate:  ; go run ./cmd/migrate up
status:   ; go run ./cmd/migrate status
# sample catalog for local development (refuses APP_ENV=production)
seed:     ; go run ./cmd/seed
sqlc:     ; cd db && sqlc generate
test:     ; go test -race -count=1 ./...
# needs TENSEI_TEST_DB (see .env.example)
test-int: ; go test -race -count=1 ./internal/platform/db/... ./internal/identity/... ./internal/playback/...
lint:     ; test -z "$$(gofmt -l .)" && go vet ./... && cd web && npm run lint && npm run typecheck
web:      ; cd web && npm run dev
build:    ; for c in api worker bot migrate; do CGO_ENABLED=0 go build -o bin/tensei-$$c ./cmd/$$c; done
up:       ; docker compose up -d --build
down:     ; docker compose down
# ai_service (Yuuki); needs ai_service/.venv (see ai_service/README.md)
ai:       ; cd ai_service && INTERNAL_API_KEY=$${YUUKI_KEY:-dev} .venv/bin/uvicorn yuuki.main:app --port 8001 --reload
ai-test:  ; cd ai_service && .venv/bin/pytest -q
