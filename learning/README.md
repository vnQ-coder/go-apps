# Learn Go — beginner to expert

A hands-on Go curriculum: **66 runnable, heavily-commented topics** from language basics to concurrency, backend engineering, data patterns, distributed-systems patterns, and testing. Every file teaches with a **what / why / analogy / `// JS:` comparison** and shows correct-vs-common-mistake where it's subtle.

> Built as a companion to the [OMS](../oms-platform) service — many topics mirror patterns used there.

## How to use it

Each topic is its own folder. Run any one with `go run`:

```bash
cd go-apps/learning
go run ./a-fundamentals/15-errors
go run ./c-concurrency/07-worker-pool
go test ./g-testing/...            # the testing section uses tests, not main()
```

Read the source top-to-bottom — the comments are the lesson; the printed output is the proof. Suggested order: **A → B → C → D → E → F → G**.

Requirements: Go 1.26+. Stdlib only — no external dependencies, no database needed (data/distributed topics are in-memory simulations mapped to the real Postgres/Redis/Kafka in comments).

---

## A · Fundamentals — the language

| # | Topic | What you'll learn |
|---|---|---|
| 01 | [`hello-packages`](a-fundamentals/01-hello-packages) | packages, `main`, imports, `go run` |
| 02 | [`variables-constants-zero-values`](a-fundamentals/02-variables-constants-zero-values) | `var`/`:=`, constants, zero values |
| 03 | [`functions`](a-fundamentals/03-functions) | params, returns, first-class funcs, closures |
| 04 | [`multiple-and-named-returns`](a-fundamentals/04-multiple-and-named-returns) | multi-return, named returns, the `val, err` idiom |
| 05 | [`control-flow`](a-fundamentals/05-control-flow) | `if`, `for` (Go's only loop), `switch` |
| 06 | [`defer`](a-fundamentals/06-defer) | LIFO order, arg-evaluation timing, cleanup |
| 07 | [`pointers`](a-fundamentals/07-pointers) | `*`/`&`, sharing vs copying, no pointer arithmetic |
| 08 | [`structs`](a-fundamentals/08-structs) | fields, literals, embedding |
| 09 | [`methods`](a-fundamentals/09-methods) | value vs pointer receivers |
| 10 | [`interfaces`](a-fundamentals/10-interfaces) | implicit (structural) satisfaction |
| 11 | [`type-assertions-and-switches`](a-fundamentals/11-type-assertions-and-switches) | `x.(T)`, comma-ok, type switch |
| 12 | [`arrays-and-slices`](a-fundamentals/12-arrays-and-slices) | arrays vs slices, slicing |
| 13 | [`maps`](a-fundamentals/13-maps) | create/read/write, comma-ok, delete |
| 14 | [`strings-runes-bytes`](a-fundamentals/14-strings-runes-bytes) | UTF-8, runes vs bytes, indexing pitfalls |
| 15 | [`errors`](a-fundamentals/15-errors) | error values, `%w` wrapping, sentinels, `errors.Is/As` |
| 16 | [`panic-and-recover`](a-fundamentals/16-panic-and-recover) | when to panic, recovering in defer |
| 17 | [`iota-enums`](a-fundamentals/17-iota-enums) | enums and bit-flags with `iota` |
| 18 | [`generics`](a-fundamentals/18-generics) | type parameters, constraints |
| 19 | [`composition-over-inheritance`](a-fundamentals/19-composition-over-inheritance) | embedding instead of inheritance |

## B · Under the hood — how Go actually works

| # | Topic | What you'll learn |
|---|---|---|
| 01 | [`value-vs-pointer-semantics`](b-under-the-hood/01-value-vs-pointer-semantics) | copy vs share; when to use pointers |
| 02 | [`slice-internals`](b-under-the-hood/02-slice-internals) | len/cap, append growth, the aliasing bug |
| 03 | [`stack-vs-heap-escape`](b-under-the-hood/03-stack-vs-heap-escape) | escape analysis (`-gcflags=-m`) |
| 04 | [`nil-interface-trap`](b-under-the-hood/04-nil-interface-trap) | typed-nil in an interface != nil |
| 05 | [`maps-internals-and-caveats`](b-under-the-hood/05-maps-internals-and-caveats) | random order, unaddressable elements |
| 06 | [`zero-values-and-struct-layout`](b-under-the-hood/06-zero-values-and-struct-layout) | usable zero values, field alignment |
| 07 | [`context-propagation`](b-under-the-hood/07-context-propagation) | how `context` carries cancel/deadline/values |
| 08 | [`garbage-collection-basics`](b-under-the-hood/08-garbage-collection-basics) | allocations, why fewer is faster |
| 09 | [`reducing-allocations`](b-under-the-hood/09-reducing-allocations) | `strings.Builder`, prealloc with `make` |

## C · Concurrency — goroutines & channels

| # | Topic | What you'll learn |
|---|---|---|
| 01 | [`goroutines`](c-concurrency/01-goroutines) | `go`, why `main` exiting kills them, waiting |
| 02 | [`channels`](c-concurrency/02-channels) | send/recv, direction, close, range |
| 03 | [`buffered-vs-unbuffered`](c-concurrency/03-buffered-vs-unbuffered) | blocking vs rendezvous semantics |
| 04 | [`select`](c-concurrency/04-select) | multiplex, `default`, timeout |
| 05 | [`waitgroup`](c-concurrency/05-waitgroup) | `Add`/`Done`/`Wait` |
| 06 | [`mutex-and-rwmutex`](c-concurrency/06-mutex-and-rwmutex) | protecting shared state; the race then the fix |
| 07 | [`worker-pool`](c-concurrency/07-worker-pool) | the canonical bounded fan-out |
| 08 | [`fan-in-fan-out`](c-concurrency/08-fan-in-fan-out) | split work, merge results |
| 09 | [`pipeline`](c-concurrency/09-pipeline) | stages connected by channels |
| 10 | [`context-cancellation-and-timeout`](c-concurrency/10-context-cancellation-and-timeout) | stopping goroutines cleanly |
| 11 | [`errgroup-pattern`](c-concurrency/11-errgroup-pattern) | the errgroup pattern, stdlib-only |
| 12 | [`sync-once-and-atomic`](c-concurrency/12-sync-once-and-atomic) | `sync.Once`, atomics, CAS |
| 13 | [`race-and-deadlock`](c-concurrency/13-race-and-deadlock) | detecting races (`-race`) and deadlocks |

## D · Backend — building services

| # | Topic | What you'll learn |
|---|---|---|
| 01 | [`net-http-server`](d-backend/01-net-http-server) | `ServeMux`, Go 1.22 method patterns |
| 02 | [`handlers-and-routing`](d-backend/02-handlers-and-routing) | `Handler` vs `HandlerFunc`, `PathValue` |
| 03 | [`middleware`](d-backend/03-middleware) | the `func(Handler) Handler` chain |
| 04 | [`json-encode-decode`](d-backend/04-json-encode-decode) | tags, strict decode, streaming encode |
| 05 | [`request-validation`](d-backend/05-request-validation) | validate before business logic |
| 06 | [`config-from-env`](d-backend/06-config-from-env) | typed config, defaults, fail-fast |
| 07 | [`graceful-shutdown`](d-backend/07-graceful-shutdown) | signals + `srv.Shutdown` draining |
| 08 | [`context-in-http-requests`](d-backend/08-context-in-http-requests) | `r.Context()`, deadlines, cancellation |
| 09 | [`handler-service-repository`](d-backend/09-handler-service-repository) | the layered architecture (mirrors the OMS) |

## E · Data & persistence patterns

| # | Topic | What you'll learn |
|---|---|---|
| 01 | [`repository-pattern`](e-data/01-repository-pattern) | consumer-owned interface, swappable storage |
| 02 | [`transactions-pattern`](e-data/02-transactions-pattern) | atomicity, begin/commit/rollback |
| 03 | [`connection-pooling-concept`](e-data/03-connection-pooling-concept) | bounded reuse via a buffered channel |
| 04 | [`optimistic-vs-pessimistic-locking`](e-data/04-optimistic-vs-pessimistic-locking) | the lost-update race and both fixes |

## F · Distributed-systems patterns

| # | Topic | What you'll learn |
|---|---|---|
| 01 | [`idempotency-keys`](f-distributed/01-idempotency-keys) | "do it once" under retries |
| 02 | [`retries-with-backoff`](f-distributed/02-retries-with-backoff) | exponential backoff + jitter |
| 03 | [`circuit-breaker`](f-distributed/03-circuit-breaker) | closed / open / half-open |
| 04 | [`outbox-pattern`](f-distributed/04-outbox-pattern) | reliable events, at-least-once |
| 05 | [`rate-limiting-token-bucket`](f-distributed/05-rate-limiting-token-bucket) | a token bucket from scratch |

## G · Testing & quality

| # | Topic | What you'll learn |
|---|---|---|
| 01 | [`table-driven-tests`](g-testing/01-table-driven-tests) | the idiomatic Go test shape |
| 02 | [`test-helpers-and-setup`](g-testing/02-test-helpers-and-setup) | `t.Helper`, `t.Cleanup`, `t.Setenv` |
| 03 | [`httptest`](g-testing/03-httptest) | testing handlers and clients |
| 04 | [`mocks-and-fakes`](g-testing/04-mocks-and-fakes) | fakes vs mocks (prefer fakes) |
| 05 | [`benchmarks`](g-testing/05-benchmarks) | `BenchmarkXxx`, `b.N`, allocs |
| 06 | [`fuzzing`](g-testing/06-fuzzing) | `FuzzXxx`, property testing |
| 07 | [`coverage-and-subtests`](g-testing/07-coverage-and-subtests) | `-cover`, parallel subtests |

---

## Verify the whole thing

```bash
cd go-apps/learning
gofmt -l .            # formatting (empty = clean)
go vet ./...          # static analysis
go build ./...        # everything compiles
go test ./g-testing/...   # the testing section
```

All green: 59 runnable programs + 7 test packages, stdlib only.
