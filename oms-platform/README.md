# OMS Platform

A production-shaped **Order Management System** built as a polyglot monorepo: a
Go backend API and a Next.js operations dashboard, sharing one repository, one
toolchain, and one set of conventions.

> Modular-monolith Go service (orders, inventory, payments, notifications,
> events) behind a Shopify-style Next.js admin console. Built to demonstrate
> real backend engineering — idempotency, locking, sagas, outbox, graceful
> shutdown, observability — not a toy CRUD app.

---

## Table of contents

- [What's inside](#whats-inside)
- [Features](#features)
- [Architecture](#architecture)
- [Tech stack](#tech-stack)
- [Repository layout](#repository-layout)
- [Why this structure (monorepo rationale)](#why-this-structure-monorepo-rationale)
- [Prerequisites](#prerequisites)
- [Getting started](#getting-started)
- [Everyday commands](#everyday-commands)
- [Testing](#testing)
- [API reference](#api-reference)
- [Configuration](#configuration)
- [Engineering conventions](#engineering-conventions)
- [Roadmap](#roadmap)

---

## What's inside

| App            | Path        | Stack                          | Port  | Role                                   |
| -------------- | ----------- | ------------------------------ | ----- | -------------------------------------- |
| **API**        | `apps/api`  | Go 1.26 · pgx · stdlib `net/http` | `8090` | The OMS backend service               |
| **Web**        | `apps/web`  | Next.js 16 · React 19 · Tailwind v4 · shadcn/ui | `3000` | Operations dashboard (server-side proxy to the API) |
| **Admin/pprof** | `apps/api` | Go `net/http/pprof`            | `6060` | Profiling endpoints (separate port)    |

One command — `pnpm dev` — runs the whole stack.

---

## Features

### Backend (Go API)

- **Orders** — place, fetch, list (paginated + status filter), cancel. Money is
  stored as integer **cents** (never floats). A typed **state machine** governs
  legal status transitions (`pending → paid → fulfilled`, etc.).
- **Inventory reservation** with **pessimistic locking** (`SELECT … FOR UPDATE`)
  — concurrent orders cannot oversell; proven by a 10-goroutine race test.
- **Payments** with **idempotency keys** (charge exactly once), **retries with
  exponential backoff**, and a pluggable gateway interface.
- **Webhooks** — payment-provider callbacks verified with **HMAC-SHA256** and
  **deduplicated** (replay-safe) before applying a status change.
- **Notification worker** using the **transactional outbox** pattern + a
  **worker pool** (`FOR UPDATE SKIP LOCKED` work queue, at-least-once delivery).
- **Order saga** — placing an order orchestrates create → reserve stock → notify,
  with a **compensating action** (fail the order) if reservation fails.
- **Kafka consumer** (event-driven) with at-least-once processing, retries, and a
  **dead-letter queue** — built and unit-tested against a fake reader.
- **Platform**: env-based **config**, structured **JSON logging** (`log/slog`),
  **graceful shutdown** (drains in-flight requests on SIGTERM), liveness
  (`/healthz`) vs readiness (`/readyz`, pings the DB), embedded SQL **migrator**,
  and **connection pooling** (pgxpool).
- **Hardening & observability**: HTTP middleware (request IDs, panic recovery,
  access logging, per-request timeouts), **rate limiting** (token bucket),
  **Prometheus metrics** (`/metrics`), and **pprof** profiling.

### Frontend (Next.js dashboard)

- **Overview** — API health, order counts, recent activity.
- **Orders** — sortable table with **status badges**, status filter, pagination.
- **Create order** — validated form (dollars → cents) via a **Server Action**.
- **Order detail** — line items, totals, and **cancel** (with confirm dialog).
- **Inventory** — stock per SKU (available / reserved / on-hand).
- **Shopify-admin aesthetic** — dark top bar, collapsible icon sidebar
  (shadcn `sidebar`), Inter typography, Polaris-style tone badges.
- **Server-side proxy** — the browser never calls the API directly; React Server
  Components (reads) and Server Actions (writes) call it server-to-server, so
  there's no CORS and the API stays private.

---

## Architecture

```
                ┌──────────────────────────────────────────────┐
   Browser ───▶ │  apps/web  (Next.js 16, RSC + Server Actions) │
                │  • reads  → Server Components                  │
                │  • writes → Server Actions                     │
                └───────────────────────┬──────────────────────┘
                          server-to-server (no CORS)
                                        │  OMS_API_URL
                ┌───────────────────────▼──────────────────────┐
                │  apps/api  (Go modular monolith :8090)        │
                │                                               │
                │   httpapi  ──▶  app (orchestration / saga)    │
                │                  │     │       │       │       │
                │              order  inventory payment notification
                │                  │     │       │       │       │
                │                  └─────┴───────┴───────┘       │
                │                  repository layer (pgx)        │
                └───────────────────────┬──────────────────────┘
                                        │
                          ┌─────────────┴─────────────┐
                          ▼                           ▼
                     PostgreSQL                  Kafka (events, optional)
```

**Request flow inside the API** follows a strict layering:
`handler (httpapi) → orchestration (app) → service (domain) → repository (pgx) → Postgres`.
Each module (`order`, `inventory`, `payment`, `notification`) is independent and
talks to others only through the `app` orchestration layer — a **modular
monolith** that can be split into microservices later along those seams.

---

## Tech stack

| Concern            | Choice                                                        |
| ------------------ | ------------------------------------------------------------- |
| Backend language   | **Go 1.26**                                                   |
| HTTP               | stdlib `net/http` (Go 1.22+ routing) — no web framework       |
| DB / driver        | **PostgreSQL** · `jackc/pgx` v5 (+ pgxpool)                   |
| Migrations         | embedded SQL migrator (plain `.sql`, ordered)                 |
| Logging / metrics  | `log/slog` (JSON) · Prometheus client · pprof                |
| Events             | `segmentio/kafka-go`                                          |
| Frontend           | **Next.js 16** (App Router, RSC) · **React 19**              |
| Styling / UI       | **Tailwind v4** · **shadcn/ui** (Base UI) · lucide icons      |
| Forms / validation | react-hook-form patterns · **zod** · sonner toasts            |
| Monorepo tooling   | **pnpm workspaces** · **Turborepo** · **Go workspace** (`go.work`) |
| Orchestration      | root **Makefile** + `turbo.json`                             |

---

## Repository layout

```
oms-platform/
├── apps/
│   ├── api/                         # Go backend (module github.com/muhammadjamil/oms)
│   │   ├── cmd/oms/main.go          # entrypoint — composition root; wiring + graceful shutdown
│   │   ├── internal/                # private application code (compiler-enforced)
│   │   │   ├── app/                 # orchestration layer — the place-order saga
│   │   │   ├── config/              # env-based configuration
│   │   │   ├── httpapi/             # HTTP layer: router, middleware, handlers, JSON
│   │   │   ├── order/               # ORDER domain (entity, state machine) + service + repo
│   │   │   │   └── postgresrepo/    # pgx implementation (keeps domain SQL-free)
│   │   │   ├── inventory/           # stock reservation (pessimistic locking)
│   │   │   ├── payment/             # idempotent charges, retries, HMAC webhooks
│   │   │   ├── notification/        # outbox dispatcher + worker pool
│   │   │   ├── events/kafka/        # resilient Kafka consumer (retries + DLQ)
│   │   │   ├── observability/       # Prometheus metrics
│   │   │   └── platform/postgres/   # connection pool + migrator (infra, not domain)
│   │   ├── migrations/              # 0001…0004 ordered SQL migrations
│   │   ├── docs/infrastructure.md   # which shared containers we connect to
│   │   ├── Makefile                 # Go-specific tasks (run, build, test, vet)
│   │   ├── go.mod / go.sum
│   │   ├── package.json             # thin wrapper so Turbo can orchestrate the Go app
│   │   └── README.md
│   │
│   └── web/                         # Next.js operations dashboard (@oms/web)
│       ├── app/                     # App Router pages (RSC) + Server Actions
│       │   ├── page.tsx             # overview
│       │   ├── orders/              # list, [id] detail, new (form)
│       │   ├── inventory/
│       │   ├── actions.ts           # Server Actions (place / cancel order)
│       │   ├── layout.tsx           # app shell (sidebar + header)
│       │   └── globals.css          # Shopify-admin theme tokens
│       ├── components/              # app-sidebar, app-header, status-badge, ui/ (shadcn)
│       ├── lib/                     # oms.ts (server-only API client), types, format helpers
│       ├── hooks/                   # use-mobile (useSyncExternalStore)
│       ├── tsconfig.json            # extends @oms/tsconfig
│       └── README.md
│
├── packages/
│   └── tsconfig/                    # shared TypeScript config consumed via `workspace:*`
│       ├── base.json                # strict base used by all TS packages
│       └── nextjs.json              # Next-specific preset
│
├── go.work                          # Go workspace — `go ./...` resolves all Go modules
├── pnpm-workspace.yaml              # JS workspace globs (apps/*, packages/*)
├── turbo.json                       # task pipeline (build/dev/lint/test/typecheck)
├── package.json                     # root scripts (delegate to Turbo)
├── Makefile                         # top-level orchestration
├── .nvmrc / .editorconfig / .gitignore
└── README.md                        # you are here
```

---

## Why this structure (monorepo rationale)

This follows the **`apps/` + `packages/` polyglot monorepo** convention used
widely across large product teams (it's the Turborepo/Vercel standard, and the
same shape Google/Meta use at scale — they just swap the build tool for
Bazel/Buck).

- **`apps/*` are deployables, `packages/*` are shared libraries.** A clear,
  enforced boundary: apps depend on packages, never the reverse.
- **One source of truth.** Frontend and backend evolve together in one commit —
  no version-skew between the API contract and the client that consumes it.
- **Two workspaces, one repo.** JavaScript is managed by **pnpm workspaces +
  Turborepo**; Go is managed by a **Go workspace (`go.work`)**. Turbo gives
  caching and task orchestration (`turbo run build` builds only what changed);
  `go.work` lets `go build ./...` resolve every Go module from the root.
- **Polyglot under one task runner.** The Go app carries a thin `package.json`
  so `pnpm dev` / `pnpm build` fan out to **both** the Go service and the Next
  app — a single, consistent developer interface.
- **Shared config, not copy-paste.** `packages/tsconfig` is consumed by the web
  app via `workspace:*`, so TypeScript settings live in exactly one place.

**At hyperscaler scale**, the next step is replacing Turborepo with **Bazel** (or
Buck2) for hermetic, language-agnostic builds and remote caching, and splitting
`apps/api`'s modules into independently deployable services along the existing
package seams. The layout here is deliberately ready for that.

---

## Prerequisites

- **Node.js ≥ 20** and **pnpm 10** (`corepack enable` or `npm i -g pnpm`)
- **Go 1.26+**
- **PostgreSQL** reachable (this repo connects to an existing local Postgres —
  see [`apps/api/docs/infrastructure.md`](apps/api/docs/infrastructure.md))

No Docker is required to run locally.

---

## Getting started

```bash
# 1. Install JS dependencies for the whole workspace
pnpm install

# 2. Make sure Postgres is up and the `oms` database exists
#    (default DSN: postgres://copilot:copilot@localhost:5433/oms)
#    The API auto-runs migrations and seeds demo inventory on boot.

# 3. Run the entire stack (API :8090 + dashboard :3000) with one command
pnpm dev
```

Then open **http://localhost:3000**.

Run them individually if you prefer:

```bash
pnpm dev:api     # just the Go API  (:8090, pprof :6060)
pnpm dev:web     # just the dashboard (:3000)
```

---

## Everyday commands

All commands run from the repo root and fan out through Turborepo.

| Command           | What it does                                              |
| ----------------- | -------------------------------------------------------- |
| `pnpm dev`        | Run API + web together (watch mode)                      |
| `pnpm build`      | Build the Go binary **and** the Next production bundle   |
| `pnpm lint`       | `go vet` + ESLint                                        |
| `pnpm typecheck`  | `go build ./...` + `tsc --noEmit`                        |
| `pnpm test`       | Unit tests across both apps                              |
| `pnpm clean`      | Remove build artifacts                                   |
| `make help`       | List top-level Make targets (incl. `db-shell`)           |

Turbo **caches** task results — re-running an unchanged task replays instantly.

---

## Testing

```bash
make api-test       # Go unit tests with the race detector
make api-itest      # Go integration tests (real Postgres on :5433)
pnpm --filter @oms/web lint   # web lint/typecheck
```

- **Unit tests** use in-memory fakes (no infra) and run under `-race`.
- **Integration tests** are build-tagged (`//go:build integration`) and run
  against a real Postgres — they apply the migrations and exercise the actual
  SQL (incl. the locking/concurrency guarantees).

---

## API reference

| Method | Path                       | Description                                  |
| ------ | -------------------------- | -------------------------------------------- |
| GET    | `/healthz`                 | Liveness (process alive)                     |
| GET    | `/readyz`                  | Readiness (pings the DB)                     |
| GET    | `/version`                 | Build version                                |
| GET    | `/metrics`                 | Prometheus metrics                           |
| POST   | `/orders`                  | Place an order (reserves stock, notifies)    |
| GET    | `/orders?limit&offset&status` | List orders (paginated, filterable)       |
| GET    | `/orders/{id}`             | Fetch one order                              |
| POST   | `/orders/{id}/cancel`      | Cancel an order (releases stock)             |
| GET    | `/inventory`               | List stock per SKU                           |
| POST   | `/webhooks/payment`        | Payment provider webhook (HMAC-verified)     |

Profiling: `http://localhost:6060/debug/pprof/` (separate admin port).

---

## Configuration

### API (`apps/api`)

| Variable                   | Default                                                   | Purpose                       |
| -------------------------- | -------------------------------------------------------- | ----------------------------- |
| `PORT`                     | `8090`                                                   | HTTP listen port              |
| `APP_ENV`                  | `development`                                            | Environment name (logs)       |
| `DATABASE_URL`             | `postgres://copilot:copilot@localhost:5433/oms?sslmode=disable` | Postgres DSN          |
| `MIGRATIONS_DIR`           | `migrations`                                             | Migrations directory          |
| `SHUTDOWN_TIMEOUT_SECONDS` | `10`                                                     | Graceful-drain window         |
| `PAYMENT_WEBHOOK_SECRET`   | `dev-secret-change-me`                                   | HMAC secret for webhooks      |
| `SEED_DEV_INVENTORY`       | `true`                                                   | Seed demo SKUs on boot        |

### Web (`apps/web/.env.local`)

| Variable      | Default                  | Purpose                          |
| ------------- | ------------------------ | -------------------------------- |
| `OMS_API_URL` | `http://localhost:8090`  | Backend base URL (server-side)   |

---

## Engineering conventions

- **Dependency direction**: domain depends on nothing; repositories implement
  interfaces defined by the consumer; `main` is the only composition root.
- **Errors are values** with sentinel + `%w` wrapping; HTTP status mapping lives
  in one place (`writeDomainError`).
- **Money is integer cents** everywhere — never floats.
- **Context first**: every I/O call takes `ctx` for cancellation/timeouts.
- **Tests at every layer**: domain (pure), service (fakes), handler (httptest),
  repo (real Postgres, build-tagged).
- **Web**: Server Components for reads, Server Actions for writes; the API client
  is `server-only`; this shadcn build is **Base UI** (use `render`, not
  `asChild`).

---

## Roadmap

- Order-pay endpoint wiring `payment.Charge` into the saga
- Per-client (not just global) rate limiting
- OpenTelemetry tracing across web → API
- Splitting a module out over Kafka into a separate service
- Frontend test suite (Vitest + Playwright) and auth on the dashboard

---

Built as a hands-on study in production-grade Go and modern full-stack
architecture. Every layer is heavily commented to read as a learning artifact.
