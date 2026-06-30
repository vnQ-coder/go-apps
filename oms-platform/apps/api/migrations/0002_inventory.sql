-- Migration 0002: inventory + reservations schema.
--
-- Phase 6 is about preventing OVERSELLING under concurrency. The schema here is
-- deliberately tiny because the interesting work (row locking with
-- SELECT ... FOR UPDATE) happens in the repository, not the DDL. Same migrator
-- conventions as 0001: plain .sql, IF NOT EXISTS so re-running is a no-op.

-- inventory holds the current stock position for each SKU.
--
--   available = units we can still hand out (sell/reserve).
--   reserved  = units currently held for orders that haven't shipped yet.
--
-- We keep them as two columns (instead of one "stock" number) because a
-- reservation is a two-phase thing: stock is committed to an order BEFORE the
-- order is fulfilled. Tracking "reserved" separately lets us answer "how much is
-- promised but not yet shipped?" and makes Release() symmetric with Reserve().
--
-- The CHECK(available >= 0) is a SECOND line of defense. Our application logic
-- already refuses to oversell, but a DB-level invariant means even a buggy
-- query (or a future code path we forget about) physically cannot drive stock
-- negative. Push critical invariants down to the database when you can.
CREATE TABLE IF NOT EXISTS inventory (
    sku       TEXT PRIMARY KEY,
    available INT NOT NULL CHECK (available >= 0),
    reserved  INT NOT NULL DEFAULT 0
);

-- inventory_reservations makes Reserve() IDEMPOTENT per order.
--
-- Why this matters: clients retry. A network blip after a successful Reserve
-- means the caller may send the SAME order_id again. Without a guard, the retry
-- would decrement stock a SECOND time — double-reserving for one order. By
-- recording each order_id we've already reserved for, a repeated Reserve becomes
-- a no-op success instead of corruption.
--
-- order_id is the PRIMARY KEY: it both indexes our idempotency lookup AND makes
-- a concurrent duplicate insert fail loudly (unique violation) rather than
-- sneaking through. created_at is bookkeeping (when the hold was placed).
--
-- lines (JSONB) records exactly WHAT was held — the [{sku, quantity}, ...] of
-- this reservation. Why store it? Release() must reverse the precise amounts
-- that Reserve() decremented, but the caller of Release only knows the
-- order_id, not the original quantities. Persisting the held lines lets Release
-- look up "what did we take?" and give exactly that back. JSONB (vs a child
-- table) is the right tradeoff here for the same reason as orders.items: a
-- reservation is read/written as one whole unit, never queried across.
CREATE TABLE IF NOT EXISTS inventory_reservations (
    order_id   TEXT PRIMARY KEY,
    created_at TIMESTAMPTZ NOT NULL,
    lines      JSONB       NOT NULL
);
