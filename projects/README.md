# Go backend projects

Three real, production-shaped Go services — each teaches a distinct, must-have backend skill, and each is a standalone module you can run on its own. Built to the same standard as a serious internal service: hexagonal layering (handler → service → repository), consumer-owned interfaces, `ctx`-first methods, `%w`-wrapped errors, structured `slog` logging, graceful shutdown, and tests with fakes + live integration.

| # | Project | Teaches | Storage | Port |
|---|---------|---------|---------|------|
| 1 | [`todo-api`](todo-api) | REST + clean architecture + **MongoDB** | MongoDB (`todo-db`) | 8081 |
| 2 | [`auth-service`](auth-service) | **JWT auth**, password hashing, refresh-token rotation | Postgres | 8082 |
| 3 | [`job-queue`](job-queue) | **Concurrency**: worker pool, retries/backoff, dead-letter | Postgres | 8083 |

> 🆕 **New to Go project structure?** Open **[`beginner-guide.html`](beginner-guide.html)** — a plain-English guide to the folder layout (`cmd/`, `internal/`, `pkg/`, `api/`), why we use `internal/` over `pkg/`, and how a request travels through the layers.

### Config (`.env`) and the API contract (`api/`)
- Each project ships a **`.env.example`** — copy it to `.env` and edit. **Go does not auto-load `.env`**, so use `make run` (the Makefile sources it) or `export $(grep -v '^#' .env | xargs)`.
- `todo-api/` includes **`api/openapi.yaml`** — the standard API contract. Paste it into [editor.swagger.io](https://editor.swagger.io) for a clickable doc.
- About `pkg/`: we intentionally don't have it. `pkg/` is for code other repos import as a library; our code is private application code, so it lives in `internal/` (compiler-enforced privacy). See the guide.

## What each one is

### 1 · todo-api — REST done right (MongoDB)
A CRUD task API: create / list (filter + paginate) / get / partial-update / complete / delete. Demonstrates the layered architecture, request validation, a status **state machine**, the official MongoDB v2 driver (BSON, indexes, filters), and graceful shutdown.
- **Skills:** project structure, interfaces-at-consumer, NoSQL document modeling, httptest, integration tests against real Mongo.

### 2 · auth-service — security (Postgres)
Register / login / `/me` / refresh / logout, with **bcrypt** password hashing, **HS256 JWT** access tokens, and **single-use, rotating refresh tokens** stored as hashes (rotation + revocation prevent replay). Auth middleware protects routes.
- **Skills:** authentication, JWT, token rotation/revocation, injecting a clock to test expiry, the security mindset (never store/leak plaintext; generic credential errors).

### 3 · job-queue — concurrency (Postgres)
Submit jobs → a bounded **worker pool** claims them with `SELECT … FOR UPDATE SKIP LOCKED` → runs a registered handler → **retries with exponential backoff**, dead-letters after max attempts, and **drains gracefully** on shutdown. Panics in a handler are recovered, never crashing a worker.
- **Skills:** goroutines, worker pools, channels, context cancellation, a Postgres-backed durable queue (the BullMQ pattern, without Redis).

## Running them

Each project has a `Makefile` and `README.md`. Prerequisites:
- **MongoDB** on `localhost:27017` (for `todo-api`).
- **Postgres** reachable (these default to the shared `oms` database: `postgres://copilot:copilot@localhost:5433/oms`).

```bash
# Todo API (Mongo)
cd todo-api && go run ./cmd/todoapi              # :8081

# Auth service (Postgres) — JWT_SECRET is required
cd auth-service && JWT_SECRET=please-change-me go run ./cmd/authd   # :8082

# Job queue (Postgres)
cd job-queue && go run ./cmd/jobqueued           # :8083
```

Each service runs its own migrations on startup and exposes `GET /healthz` + `GET /readyz`.

## Verify

```bash
# in each project dir:
go vet ./...
go test -race ./...                 # unit tests (fakes, no infra)
go test -tags=integration ./...     # integration tests (need the live DB)
```

## What they share (the patterns worth internalizing)
- **Hexagonal layering** — the domain imports nothing infrastructural; adapters (Mongo/Postgres) depend inward.
- **Consumer-owned interfaces** — each service declares the `Repository`/`Store` it needs; the adapter conforms structurally. This is what makes the in-memory fakes in the tests possible.
- **Injected clock + id generator** — deterministic tests for time- and id-dependent logic, no `sleep`.
- **ctx-first, `%w` errors, sentinel errors mapped to HTTP status** — the same spine across all three.
