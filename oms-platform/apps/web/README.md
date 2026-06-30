# OMS Ops Dashboard (Next.js 16)

Internal operations console for the Go OMS API. Built with Next.js 16 (App
Router + React Server Components), TypeScript, Tailwind v4, and shadcn/ui
(Base UI under the hood).

## How it talks to the backend

The browser never calls the Go API directly. **Server Components** (reads) and
**Server Actions** (writes: place/cancel) call the Go API server-to-server via
`lib/oms.ts`, which is `server-only`. No CORS, API stays private.

```
Browser ──▶ Next.js (RSC + Server Actions) ──▶ Go OMS API (:8090)
```

## Configure

`.env.local`:

```
OMS_API_URL=http://localhost:8090
```

## Run (dev)

The Go API must be running first (see `../oms`). Then:

```bash
pnpm install      # first time
pnpm dev          # http://localhost:3000
```

## Pages

| Route          | What it does                                          |
|----------------|-------------------------------------------------------|
| `/`            | Overview: API health, order counts, recent orders     |
| `/orders`      | Orders table with status filter + pagination          |
| `/orders/new`  | Place-order form (dollars→cents, zod-validated)        |
| `/orders/[id]` | Order detail + cancel (confirm dialog)                |
| `/inventory`   | Stock per SKU (available / reserved / on hand)        |

## Notable Next 16 / shadcn details

- `params` and `searchParams` are **Promises** — always `await` them.
- API-backed pages export `dynamic = "force-dynamic"` (live data, never
  prerendered at build).
- shadcn here uses **Base UI**, not Radix: composition is via the `render`
  prop (e.g. `<Button render={<Link href=… />}>`), not `asChild`.

## Commands

```bash
pnpm dev      # dev server
pnpm build    # production build
pnpm start    # serve the build
pnpm lint     # eslint
```
