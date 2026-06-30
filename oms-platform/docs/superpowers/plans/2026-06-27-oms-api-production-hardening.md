# OMS API — Production Hardening to 10/10 (Master Plan)

> **For agentic workers:** This is a MASTER plan decomposed into 7 independently-shippable milestones (M1–M7). Each milestone has its own tasks and is a candidate for `superpowers:subagent-driven-development`. Expand a milestone into a full bite-sized TDD plan before executing it. Steps use checkbox (`- [ ]`) syntax.

**Goal:** Take every production-readiness dimension of `apps/api` from its current score to 10/10, addressing all 34 findings from the 2026-06-27 code review.

**Architecture:** Keep the existing modular-monolith + hexagonal layering. The work is *hardening*, not a rewrite — make the existing seams transactional, authenticated, observable, and CI-gated. Net-new code stays inside the established `internal/<domain>/{service,postgresrepo}` pattern; cross-cutting concerns (auth, tracing) go in `internal/httpapi` middleware and `internal/platform`.

**Tech Stack:** Go 1.26, pgx/v5, `log/slog`, OpenTelemetry, Prometheus, `golang-migrate`, `golang.org/x/time/rate`, `testify` (optional), `httptest`, build-tagged integration tests.

---

## What "10/10" means (acceptance gates per dimension)

A dimension is 10/10 only when its gate is **automated in CI** and green. No score is awarded for "we did it once manually."

| Dimension | 10/10 Definition (the gate) | Milestone |
|---|---|---|
| **Security** | Every route authenticated; authz enforced at the service boundary; no secrets in source; `govulncheck` clean in CI; pprof/metrics not on the public port; secret-required fail-fast. | M1 |
| **Reliability** | No data loss across crash/shutdown: migrations locked+versioned, webhook+dedup atomic, outbox lease-reclaimed, order placement single-tx. Chaos test (kill mid-flow) loses nothing. | M2, M3 |
| **Architecture** | One transaction per business invariant; zero dead code; clear module boundaries verified by an import-linter; saga removed where a tx suffices. | M3 (+cleanup) |
| **Observability** | OTel traces web→API→DB; panic stack traces; RED + business metrics; metrics count 429/503; structured logs with levels; health probes not logged at INFO. | M4 |
| **API Design** | `/v1` prefix; generated OpenAPI checked into CI; uniform error envelope with no internal leakage; correct status codes (409 vs 404); keyset pagination. | M5 |
| **Performance** | Single-query list; configurable pool; load test at target RPS with p99 SLO documented; allocation profile clean on hot path. | M6 |
| **Testability** | ≥90% coverage on business logic enforced in CI; fuzz tests on parsers; integration tests for every repo; a chaos/concurrency suite. | M7 |

**Definition of Done for the whole plan:** a single CI pipeline runs `gofmt -l`, `go vet`, `golangci-lint`, `govulncheck`, unit `-race`, integration `-tags=integration`, coverage gate, and OpenAPI drift check — all green.

---

## Milestone sequencing (and why)

```
M1 Security ─┐
M2 Reliability(infra) ─┼─ ship first: makes the service SAFE to expose at all
M3 Data atomicity ─────┘
M4 Observability ─ ship next: you cannot operate what you cannot see
M5 API design ──────── ship: contract stability before external clients
M6 Performance ─────── ship: tune once correctness is locked
M7 Test/CI gates ───── runs CONTINUOUSLY; the gate that keeps scores at 10
```
M1–M3 are non-negotiable before any deployment. M7 is set up early (so every later milestone lands behind gates) but "completes" last.

---

## Milestone M1 — Security → 10/10
**Findings:** C1 (no authn/authz), C2 (default secret), H1 (pprof open), H2 (metrics open), M2 (error leakage), M3 (per-client rate limit), L9 (govulncheck).
**Ships:** an API that rejects unauthenticated requests, enforces ownership, and exposes nothing sensitive.

### Tasks
- [x] **M1.1 — Auth middleware (JWT, alg allowlist, exp enforced).** Create `internal/httpapi/auth.go`: `authn(verifier) Middleware` that reads `Authorization: Bearer`, validates signature with an **explicit algorithm allowlist** (reject `alg=none`), enforces `exp`/`nbf`, and injects a `Principal` into context. Add `internal/auth` for the verifier (start with HS256/RS256 via `golang-jwt/jwt/v5`). Insert into the chain in `api.go` after `recoverPanic`, before `requestID`.
- [x] **M1.2 — Authz at the service boundary.** Add `Principal` to `order.Service` methods' context use: `GetOrder`/`CancelOrder` assert the principal owns the order (or has an `ops` role). Authz lives in the service, not only middleware (defense in depth). Table-test allow/deny.
- [x] **M1.3 — Require secrets, fail fast.** `config.go`: remove the `"dev-secret-change-me"` default; in `Env=="production"` return an error if `PAYMENT_WEBHOOK_SECRET`, `DATABASE_URL`, or the JWT key is empty. Unit-test the fail-fast.
- [x] **M1.4 — Move pprof + metrics to a loopback admin server.** `main.go`: bind admin to `127.0.0.1:<ADMIN_PORT>`; mount `/metrics` there (remove `MetricsHandler` from the public `NewRouter`). Public router keeps only business + health routes.
- [x] **M1.5 — Per-client rate limiting.** Replace the single global `rate.Limiter` with a keyed limiter (by principal ID, falling back to client IP from `X-Forwarded-For`/`RemoteAddr`), with an LRU/TTL eviction map. Document the per-replica caveat and the path to a Redis limiter.
- [x] **M1.6 — Stop leaking internal errors.** `httpapi/orders.go writeDomainError`: return a fixed, generic message per error code; log `err.Error()` server-side only. No order UUIDs or stock numbers in client responses.
- [x] **M1.7 — `govulncheck` + secret scanning in CI.** Add to the pipeline (M7). Fail on any known vuln.

**Acceptance:** integration test suite proves: no-token → 401 on every business route; wrong-owner → 403; forged-`alg=none` token → 401; `/metrics` + `/debug/pprof` unreachable on the public port; insufficient-stock response body contains no stock numbers.
**Verification:** `go test -tags=integration ./internal/httpapi/...`; manual `curl` matrix in the milestone's expanded plan.
**Effort:** 2–3 days.

---

## Milestone M2 — Reliability infra (migrations, config, shutdown) → contributes to 10/10
**Findings:** C3 (migration race + false "tx" comment), H6 (migrations from disk), M8 (pool hardcoded), M9 (seed default-on), M5 (write-timeout race), L1 (version ldflags).
**Ships:** safe, repeatable startup under rolling deploys and >1 replica.

### Tasks
- [x] **M2.1 — Adopt `golang-migrate` (or advisory-lock the homegrown migrator).** Replace `platform/postgres.Migrate` with `golang-migrate` using `iofs` + `//go:embed migrations/*.sql`. This gives a version table, an advisory lock (no concurrent-migration race), and down-migrations. Delete the false "one transaction per file" comment and the `os.ReadDir` path dependency.
- [x] **M2.2 — Embed migrations.** `//go:embed migrations/*.sql`; pass `fs.FS` to the migrator. Binary becomes self-contained.
- [x] **M2.3 — Configurable pool.** `config.go`: add `DB_MAX_CONNS`, `DB_MIN_CONNS`, `DB_CONN_MAX_LIFETIME`; thread into `postgres.Connect`. Defaults preserved.
- [x] **M2.4 — Seed gating.** `SEED_DEV_INVENTORY` defaults `false`; hard-refuse to seed when `Env=="production"`.
- [x] **M2.5 — Timeout hierarchy.** `main.go`: set `WriteTimeout` (20s) > handler timeout (15s) > `ReadTimeout`. Document the ladder.
- [x] **M2.6 — Build version injection.** `-ldflags "-X main.version=$(git rev-parse --short HEAD)"` in the Makefile build target; `/version` reports the real build.

**Acceptance:** an integration test starts two migrators concurrently against one DB and both succeed with the schema applied exactly once (version table shows one row per migration). Binary runs from an arbitrary cwd with no `migrations/` dir on disk.
**Effort:** 0.5–1 day.

---

## Milestone M3 — Data atomicity (the core reliability work) → contributes to 10/10
**Findings:** C4 (webhook lost-update), C5 (outbox message loss), H4 (dual-write order placement), H3 (payment double-charge + dead code), M11 (webhook retry semantics), M1 (conflict vs 404), M13 (notification backoff), L7/L8 (dead code, dup repo).
**Ships:** no message/state loss across crash, shutdown, or transient DB error.

### Tasks
- [ ] **M3.1 — Webhook: atomic dedup + apply.** Add `payment.Repository.ApplyWebhook(ctx, eventID, paymentID, status, at)` that, in ONE `pgx.Tx`, inserts the `processed_webhook_events` row and updates the payment; unique-violation → rollback → `ErrEventAlreadyProcessed`. Rewrite `WebhookProcessor.ProcessEvent` to call it. Delete the "would drop the event" comment because it no longer can.
- [ ] **M3.2 — Webhook retry semantics.** `WebhookHandler.ServeHTTP`: map permanent failures (unknown payment, bad payload) to **422/400 (no retry)** and transient (DB) to **503 (retry)**. Add `ErrPaymentNotFound` discrimination.
- [ ] **M3.3 — Outbox lease + reclaim.** Migration: add `claimed_at timestamptz` to `notification_outbox`. Rewrite `FetchPending` to claim `status='pending' OR (status='processing' AND claimed_at < now() - lease)` and set `claimed_at=now()`. Add a `lease` config. Now shutdown/crash-orphaned rows are reclaimed.
- [ ] **M3.4 — Notification backoff.** `dispatcher.process`: add exponential backoff + jitter between transient retries (copy the pattern from `payment.chargeWithRetries`). Persist `attempts` and reschedule rather than tight-loop.
- [ ] **M3.5 — Transactional order placement.** Add `WithinTx` to a shared repo helper; give `orderpg`, `invpg`, `notifpg` `*Tx` variants (`CreateTx`, `ReserveTx`, `EnqueueTx`). Rewrite `app.Ordering.PlaceOrder` to run create + reserve + outbox-enqueue in ONE transaction. **Delete the saga + `FailOrder` compensation** — a single-DB tx makes them unnecessary. This is also the Architecture fix.
- [ ] **M3.6 — Payment charge: wire or remove + idempotent gateway.** Decide: implement `POST /v1/orders/{id}/pay` calling `payment.Charge`, and change `Gateway.Charge` to take an idempotency key (so internal retries can't double-charge); OR delete the unwired `Charge` path. If wired, add a reconciliation job for payments stuck `pending`. Remove the duplicate `paymentpg.New(pool)` construction.
- [ ] **M3.7 — Conflict vs not-found.** `order/postgresrepo.UpdateStatus`: return `order.ErrConflict` (new sentinel) when the row exists but the status guard failed, distinct from `ErrNotFound`. Map `ErrConflict → 409` in `writeDomainError`.
- [ ] **M3.8 — Remove dead Kafka package or wire it.** Either start the consumer in `main` with graceful shutdown, or move `internal/events/kafka` out of the service binary.

**Acceptance (chaos test):** a test harness that (a) kills the process mid-`PlaceOrder` and asserts no orphaned `pending` order + no phantom reservation; (b) injects a transient DB error on the webhook status update and asserts the provider's retry eventually applies the status (no lost update); (c) cancels the dispatcher mid-batch and asserts all claimed rows are eventually delivered after restart.
**Effort:** 2–3 days.

---

## Milestone M4 — Observability → 10/10
**Findings:** H5 (no panic stack), M4 (health logged), M6 (metrics blind to 429/503), L2 (writer interfaces), L3 (panic not logged), L4 (timeout content-type), L5 (no tracing), L6 (no business metrics).

### Tasks
- [ ] **M4.1 — Panic stack traces.** `recoverPanic`: log `debug.Stack()`; emit a `panics_total` counter.
- [ ] **M4.2 — OpenTelemetry tracing.** Add `internal/platform/otel` (tracer provider, OTLP exporter). Instrument the HTTP server (`otelhttp`), pgx (`otelpgx`), and propagate context from `apps/web` (add `traceparent` forwarding in `lib/oms.ts`). Spans: request → service → SQL.
- [ ] **M4.3 — Count rejections.** Increment metrics inside the rate-limit (429) and timeout (503) layers, or restructure so the metrics middleware sees final status. Error-rate dashboards must see overload.
- [ ] **M4.4 — Business metrics.** `orders_placed_total{status}`, `reservations_total{result}`, `payments_total{status}`, `notifications_total{result}`, outbox depth gauge.
- [ ] **M4.5 — Health probe logging.** `logging` middleware: skip `/healthz` `/readyz` (or log at DEBUG). Add log-level config (`LOG_LEVEL`).
- [ ] **M4.6 — Writer interface preservation.** Make `statusRecorder`/`statusCapture` implement `http.Flusher`/`Hijacker` (or use `httpsnoop`). Set `Content-Type: application/json` on the timeout 503.

**Acceptance:** a trace for one `POST /orders` shows spans web→handler→service→SQL with the same `request_id`; `payments_total` and `http_requests_total{status="429"}` are present after a load burst.
**Effort:** 1.5–2 days.

---

## Milestone M5 — API Design → 10/10
**Findings:** M12 (versioning, OpenAPI), M2 (error leakage — shared with M1.6), M7 (pagination), L-misc.

### Tasks
- [ ] **M5.1 — `/v1` prefix.** Mount all business routes under `/v1`; keep `/healthz` `/readyz` `/version` unversioned. Update `apps/web/lib/oms.ts` base path.
- [ ] **M5.2 — OpenAPI spec, CI-checked.** Hand-author or generate `apps/api/openapi.yaml`; add a CI step that fails if the spec drifts from the routes (e.g. `oapi-codegen` server-interface diff, or a route-introspection test).
- [ ] **M5.3 — Keyset pagination.** Replace offset pagination in `order.ListOrders` with keyset (`created_at, id` cursor); return a `next_cursor`. Single query (see M6.1). Update the web table.
- [ ] **M5.4 — Uniform errors.** Confirm every handler path uses the `apiError` envelope (webhook handler currently uses `http.Error` plain text — convert to the JSON envelope).

**Acceptance:** OpenAPI drift check green; `GET /v1/orders?cursor=...` returns stable pages under concurrent inserts; webhook errors return the JSON envelope.
**Effort:** 1.5 days.

---

## Milestone M6 — Performance → 10/10
**Findings:** M7 (2-query list), M8 (pool — shared with M2.3), M10 (item/overflow bounds), and load validation.

### Tasks
- [ ] **M6.1 — Single-query list with total.** `order.List`: use `count(*) OVER()` (or drop total in favor of keyset) so one round trip returns the page + count.
- [ ] **M6.2 — Input bounds.** `order.New`: cap items-per-order (e.g. 100) and max quantity; overflow-check the `int64` total (`math/bits` or pre-check). Reject early with `validation`.
- [ ] **M6.3 — Load test + SLO.** Add a `k6`/`vegeta` script hitting target RPS; document p50/p95/p99 and an error-budget SLO in `docs/`. Profile the hot path (`pprof` heap/alloc) and fix any avoidable allocations.
- [ ] **M6.4 — HTTP client (when a real gateway lands).** Ensure a single shared `*http.Client` with timeouts + connection pooling for `payment.Gateway`'s real implementation; never per-request clients.

**Acceptance:** list endpoint is one query (verified by `pgx` query-count assertion or trace); load test meets the documented p99; alloc profile shows no per-request surprises on `POST /orders`.
**Effort:** 1.5 days.

---

## Milestone M7 — Testability & CI gates → 10/10 (runs throughout)
**Findings:** raises Testability 8→10 and is the mechanism that keeps every other dimension at 10.

### Tasks
- [ ] **M7.1 — CI pipeline.** Add `.github/workflows/ci.yml` (or the user's CI): `gofmt -l` (fail on output), `go vet`, `golangci-lint run`, `govulncheck ./...`, `go test -race ./...`, `go test -tags=integration ./...` (against a Postgres service container), web `pnpm lint && pnpm typecheck && pnpm build`.
- [ ] **M7.2 — Coverage gate.** `go test -coverprofile`; fail CI if business-logic packages (`internal/order`, `inventory`, `payment`, `app`, `notification`) drop below 90%.
- [ ] **M7.3 — Fuzz the parsers.** `FuzzVerifySignature`, `FuzzPlaceOrderDecode` (JSON body), `FuzzListParams`. Run a bounded corpus in CI.
- [ ] **M7.4 — Chaos/concurrency suite.** The kill-mid-flow and transient-error tests from M3's acceptance, as a tagged `-tags=chaos` suite.
- [ ] **M7.5 — Import boundary lint.** Add `go-arch-lint` (or a `depguard` golangci rule) asserting domain packages never import `pgx`/`net/http`, and `internal/<domain>` never imports a sibling domain except via `app`.

**Acceptance:** CI is the single source of truth; every milestone above merges only when green.
**Effort:** 1.5–2 days (front-load M7.1–M7.2 before M1).

---

## Finding → task coverage map (self-review)

| Review finding | Milestone task |
|---|---|
| C1 no authn/authz | M1.1, M1.2 |
| C2 default secret | M1.3 |
| C3 migration race / false tx comment | M2.1 |
| C4 webhook lost-update | M3.1 |
| C5 outbox message loss | M3.3 |
| H1 pprof open | M1.4 |
| H2 metrics open | M1.4 |
| H3 payment dead code + double-charge | M3.6 |
| H4 dual-write order placement | M3.5 |
| H5 no panic stack | M4.1 |
| H6 migrations from disk | M2.2 |
| M1 conflict-as-404 | M3.7 |
| M2 error leakage | M1.6 |
| M3 global rate limit | M1.5 |
| M4 health logged | M4.5 |
| M5 write-timeout race | M2.5 |
| M6 metrics blind to 429/503 | M4.3 |
| M7 2-query list / offset pagination | M6.1, M5.3 |
| M8 pool hardcoded | M2.3 |
| M9 seed default-on | M2.4 |
| M10 item/overflow bounds | M6.2 |
| M11 webhook retry semantics | M3.2 |
| M12 no versioning/OpenAPI | M5.1, M5.2 |
| M13 notification backoff | M3.4 |
| L1 version ldflags | M2.6 |
| L2 writer interfaces | M4.6 |
| L3 panic not access-logged | M4.6 |
| L4 timeout content-type | M4.6 |
| L5 no tracing | M4.2 |
| L6 no business metrics | M4.4 |
| L7 kafka dead code | M3.8 |
| L8 dup repo construction | M3.6 |
| L9 no govulncheck | M1.7, M7.1 |
| L10 generalize shutdown | M3.8 |

All 34 findings are covered. No finding is unassigned.

---

## Total effort & sequence

| Order | Milestone | Effort | Gate it lifts to 10 |
|---|---|---|---|
| 0 | M7.1–M7.2 (CI + coverage scaffold) | 1 day | (enables all) |
| 1 | M1 Security | 2–3 days | Security |
| 2 | M2 Reliability infra | 0.5–1 day | (Reliability part 1) |
| 3 | M3 Data atomicity | 2–3 days | Reliability + Architecture |
| 4 | M4 Observability | 1.5–2 days | Observability |
| 5 | M5 API design | 1.5 days | API/Architecture |
| 6 | M6 Performance | 1.5 days | Performance |
| 7 | M7.3–M7.5 (fuzz, chaos, arch-lint) | 1 day | Testability |

**Total: ~11–14 engineering days** to all-10s with CI-enforced gates. The first ~6 days (CI + M1 + M2 + M3) produce a genuinely deployable service; the rest is excellence and durability of the scores.
