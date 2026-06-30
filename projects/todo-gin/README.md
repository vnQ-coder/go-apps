# todo-gin — the Todo API, rebuilt on Gin + WebSockets

This is `todo-api` re-implemented with the **[Gin](https://gin-gonic.com/) web
framework** instead of the standard library's `net/http`, plus a **real-time
WebSocket feed** that pushes every todo change to connected clients.

The point is to learn two things by contrast:

1. **What a framework actually buys you** — and what it doesn't — by swapping
   *only* the transport layer of an already-clean codebase.
2. **How to add a streaming (WebSocket) channel** to an HTTP service without
   polluting the domain with socket code.

---

## The headline lesson: the framework is a detail

The domain (`internal/todo`), the application service (`internal/todo/service.go`),
and the Mongo repository (`internal/todo/mongorepo`) were copied from `todo-api`
**unchanged** (only the import path differs). Everything specific to Gin lives in
**one package**: `internal/transport/ginhttp`.

That's the whole payoff of hexagonal architecture. Because the service depends on
*interfaces it owns* (`Repository`, `EventPublisher`) and never imports a
framework, you can replace `net/http` with Gin — or Gin with Echo/Fiber/Chi
tomorrow — by rewriting one package. The business rules don't move.

```
        ┌──────────────────────── cmd/todogin (composition root) ───────────────────────┐
        │  config → mongo → repo → hub → service(repo, hub) → ginhttp.NewRouter → server │
        └───────────────────────────────────────────────────────────────────────────────┘
                      depends inward ↓                         ↑ implements port
  internal/transport/ginhttp  ──uses──►  internal/todo  ◄──implements──  internal/realtime
        (Gin: routes,                  (domain + service:               (WebSocket hub:
         middleware, DTOs)              pure, no gin/ws import)           todo.EventPublisher)
```

---

## What Gin gives you (and how each idea shows up here)

| Gin concept | Where to look | Plain-English meaning |
|---|---|---|
| `gin.Engine` | `router.go` `NewRouter` | The router + middleware container. We use `gin.New()` (bare) not `gin.Default()` so we control the exact middleware chain. |
| Route **groups** | `router.go` | `r.Group("/v1")` then `v1.Group("/todos")` — how you mount a module under a prefix and add `/v2` later without touching `/v1`. |
| `gin.HandlerFunc` middleware | `middleware.go` | A middleware **is** a handler that calls `c.Next()` (continue) or `c.Abort()` (stop). requestID, logging, recover, CORS, secure-headers, rate-limit are all just this. |
| `gin.Context` | every handler | One object carrying the request, response writer, params, and a per-request key/value bag (`c.Set`/`c.GetString`). |
| `c.ShouldBindJSON` + `binding:` tags | `handlers.go` DTOs | Framework-level request validation (via go-playground/validator). `binding:"required,oneof=low medium high"` rejects bad shapes **before** your code runs. |
| `c.Param` / `c.Query` | `handlers.go` | Path (`/:id`) and query-string access. |
| `c.JSON` / `c.Data` / `c.Status` | `handlers.go` | Response helpers — serialize + set content-type + status in one call. |
| `c.ClientIP()` + `SetTrustedProxies` | `middleware.go`, `router.go` | Safe client-IP resolution for the rate-limiter key (default: trust no proxy). |

**Gin vs net/http, honestly:** Gin removes boilerplate (routing tree with path
params, JSON bind/render, middleware chaining, validation) and is fast. It does
**not** change architecture — good `net/http` code and good Gin code have the same
layers. The stdlib version we built has *identical* middleware behavior; Gin just
expresses it with less code. Learn `net/http` first (you understand what's
happening), reach for Gin when the routing/validation boilerplate gets old.

---

## The WebSocket design (the "socket option")

Requirement: when a todo is created/updated/completed/deleted, every connected
client should be notified live. The trick is doing this **without** the domain
knowing what a WebSocket is.

**1. The domain emits events through a port it owns** (`internal/todo/events.go`):

```go
type EventPublisher interface { Publish(Event) }   // consumer-owned interface
```

The service calls `s.events.Publish(Event{Type: EventCreated, Todo: t})` after a
successful write. It has no idea a socket exists. A `nil` publisher becomes a
no-op, so unit tests pay nothing.

**2. The WebSocket hub is an adapter that implements that port**
(`internal/realtime/hub.go`). It's the canonical gorilla/websocket **Hub
pattern**:

```
   register/unregister                       Publish(event)
clients ───────────────►  Hub (1 goroutine)  ◄────────────────  service
   ▲                        │ owns clients map (NO mutex)
   └──────── broadcast ─────┘ fans out to every client's send channel
```

Key design choices, and *why*:

- **One goroutine owns the `clients` map.** All mutation flows through channels
  (`register`/`unregister`/`broadcast`), so there's **no lock**. This is Go's
  "share memory by communicating." (`hub.go` `Run`)
- **Each client has its own buffered `send` channel + write goroutine.** One slow
  client can't stall the others; if its buffer fills, the hub **drops it** rather
  than blocking everyone. (`hub.go` broadcast `default:` case)
- **`Publish` is fire-and-forget.** It never blocks or fails the business
  operation — real-time feeds favor freshness over guaranteed delivery (a
  reconnecting client just refetches). (`hub.go` `Publish`)
- **Ping/pong keepalive** detects dead connections (a browser tab closed without
  a close frame) so goroutines don't leak. (`client.go` read/write pumps)

**3. The Gin handler is a 3-line bridge** (`handlers.go` `wsTodos`): it calls
`realtime.Serve(hub, c.Writer, c.Request)`. Because `c.Writer`/`c.Request` are the
standard `net/http` types, the realtime package is framework-agnostic too.

---

## Run it

Prereqs: Go 1.26+, a local MongoDB on `:27017` (re-uses your existing one).

```bash
cp .env.example .env          # optional; defaults already point at local Mongo
make run                      # or: go run ./cmd/todogin   (listens on :8088)
```

You should see `todo-gin listening addr=:8088`.

## Test it

```bash
make test      # unit tests (no DB needed — uses in-memory fakes)
make race      # the same under the race detector (proves the hub is race-free)
make vet
```

### Try the HTTP API

```bash
# create
curl -s localhost:8088/v1/todos -d '{"title":"buy milk","priority":"high"}' | jq

# list / get / complete / delete
curl -s localhost:8088/v1/todos | jq
curl -s localhost:8088/v1/todos/<id> | jq
curl -s -X POST localhost:8088/v1/todos/<id>/complete | jq
curl -s -X DELETE localhost:8088/v1/todos/<id> -i

# interactive docs + spec
open http://localhost:8088/docs        # Swagger UI
curl -s localhost:8088/openapi.yaml    # the contract
```

### Watch the live WebSocket feed

Open a socket in one terminal (using [websocat](https://github.com/vi/websocat),
`brew install websocat`):

```bash
websocat ws://localhost:8088/ws/todos
```

Then in another terminal create/complete/delete todos with the `curl` commands
above. Each change appears instantly in the websocat terminal as JSON:

```json
{"type":"todo.created","todo":{"id":"...","title":"buy milk","status":"pending",...}}
{"type":"todo.completed","todo":{"id":"...","status":"done",...}}
{"type":"todo.deleted","id":"..."}
```

No websocat? A tiny browser snippet works too:

```js
const ws = new WebSocket("ws://localhost:8088/ws/todos");
ws.onmessage = (e) => console.log("todo event:", JSON.parse(e.data));
```

---

## Endpoints

| Method | Path | Notes |
|---|---|---|
| POST | `/v1/todos` | create |
| GET | `/v1/todos` | list (`?status=`, `?priority=`, `?limit=`, `?offset=`) |
| GET | `/v1/todos/:id` | fetch one |
| PATCH | `/v1/todos/:id` | partial update |
| POST | `/v1/todos/:id/complete` | mark done |
| DELETE | `/v1/todos/:id` | delete |
| GET | `/ws/todos` | **WebSocket** live event feed |
| GET | `/healthz` `/readyz` | liveness / readiness (readiness pings Mongo) |
| GET | `/docs` `/openapi.yaml` | Swagger UI + embedded spec |

Cross-cutting middleware on every request: panic-recovery, request-ID
correlation, structured slog logging, security headers, CORS, and per-client
rate limiting — see `internal/transport/ginhttp/middleware.go`.

---

## Layout

```
cmd/todogin/              composition root (wires everything, graceful shutdown)
api/                      openapi.yaml + go:embed
internal/
  config/                 env → typed Config
  todo/                   DOMAIN — entity, rules, service, ports (no gin/ws/mongo)
    events.go             EventType/Event/EventPublisher port + no-op
    mongorepo/            MongoDB implementation of todo.Repository
  realtime/               WebSocket adapter — Hub implements todo.EventPublisher
  transport/ginhttp/      the ONLY package that imports gin
```
