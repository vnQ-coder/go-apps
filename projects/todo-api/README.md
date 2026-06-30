# Todo API (Go + MongoDB)

A small but **production-shaped** REST backend for todos — built to the same
standard as a real service: clean hexagonal layering, dependency injection,
context-aware everything, structured logging, graceful shutdown, and tests at
every layer. Heavily commented (with `// JS:` comparisons) so it doubles as a
learning artifact.

## What it teaches

- **Hexagonal layering**: handler → service → repository, with the repository
  **interface defined at the consumer** (the service owns the abstraction; the
  Mongo implementation conforms to it).
- **Domain modeling**: a `Todo` valid by construction, a status **state machine**,
  string-typed enums, sentinel errors + `errors.Is`.
- **MongoDB** via the official `go.mongodb.org/mongo-driver/v2` driver: BSON
  mapping, filters, sort/skip/limit pagination, indexes, `ErrNoDocuments`→domain
  error mapping.
- **HTTP done right**: stdlib `net/http` (Go 1.22 method routing, no framework),
  middleware chain (request IDs, access logs, panic recovery with stack traces),
  uniform JSON error envelope, strict decoding, 1 MiB body cap.
- **Operability**: env config, `/healthz` (liveness) vs `/readyz` (pings Mongo),
  graceful shutdown that drains in-flight requests.
- **Testing**: table-driven domain tests, service unit tests with an in-memory
  fake repo, handler tests via `httptest`, and build-tagged integration tests
  against a real MongoDB.

## Architecture

```
cmd/todoapi/main.go         composition root: wire deps, start, graceful shutdown
internal/
  config/                   typed config from env
  todo/                     DOMAIN: entity + state machine + Service + Repository interface
    mongorepo/              MongoDB implementation of Repository (the only Mongo import)
  httpapi/                  router, middleware, handlers, JSON envelope
```

Dependencies point inward: `todo` imports nothing infrastructural; `mongorepo`
imports `todo` (never the reverse); `httpapi` depends on the service via an
interface.

## Run

Needs MongoDB on `localhost:27017` (override with `MONGO_URI`).

```bash
make run        # starts on :8081
# or: PORT=8081 MONGO_URI=mongodb://localhost:27017 MONGO_DB=todo-db go run ./cmd/todoapi
```

## Endpoints

| Method | Path | Description |
|---|---|---|
| GET | `/healthz` | liveness |
| GET | `/readyz` | readiness (pings Mongo) |
| POST | `/todos` | create a todo |
| GET | `/todos?status=&priority=&limit=&offset=` | list (filter + paginate) |
| GET | `/todos/{id}` | fetch one |
| PATCH | `/todos/{id}` | partial update |
| POST | `/todos/{id}/complete` | mark done |
| DELETE | `/todos/{id}` | delete |

### Example

```bash
# create
curl -s -X POST localhost:8081/todos \
  -H 'Content-Type: application/json' \
  -d '{"title":"Buy milk","priority":"high","tags":["home"]}'

# list only high-priority
curl -s 'localhost:8081/todos?priority=high&limit=10'

# complete  (replace ID)
curl -s -X POST localhost:8081/todos/<id>/complete
```

## Config

| Var | Default | Meaning |
|---|---|---|
| `PORT` | `8081` | HTTP port |
| `MONGO_URI` | `mongodb://localhost:27017` | Mongo connection string |
| `MONGO_DB` | `todo-db` | database name |
| `SHUTDOWN_TIMEOUT_SECONDS` | `10` | graceful-drain window |

## Commands

```bash
make test              # unit tests (race, no DB)
make test-integration  # against real MongoDB
make vet fmt
```
