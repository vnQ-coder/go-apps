-- Migration 0003: payments, idempotency keys, and processed webhook events.
--
-- Same minimal strategy as 0001/0002: plain .sql applied in lexical order by our
-- embedded migrator. Everything is IF NOT EXISTS so re-running migrations (e.g.
-- in tests that call Migrate before every run) is safe and idempotent.

-- payments holds one row per charge attempt that reached our system. Money is
-- stored in integer CENTS (BIGINT), never a float — see the discussion in the
-- order domain: floats silently lose pennies. status is a TEXT enum mirroring
-- the Go payment.Status string-typed enum (pending/succeeded/failed), chosen
-- over an integer code so the persisted value stays human-readable and stable.
CREATE TABLE IF NOT EXISTS payments (
    id           TEXT PRIMARY KEY,
    order_id     TEXT        NOT NULL,
    amount_cents BIGINT      NOT NULL CHECK (amount_cents >= 0),
    status       TEXT        NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL,
    updated_at   TIMESTAMPTZ NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_payments_order_id ON payments (order_id);

-- idempotency_keys is what makes Charge safe to retry. A client (or our own
-- retry logic / a flaky network) may send the SAME charge request twice. By
-- requiring a caller-supplied key and storing key -> payment_id, a duplicate
-- request resolves to the already-created payment instead of charging again.
-- The PRIMARY KEY on `key` is the actual enforcement: a second INSERT with the
-- same key fails with a unique violation (SQLSTATE 23505), which the service
-- catches to recover the winning payment. This is "charge exactly once".
CREATE TABLE IF NOT EXISTS idempotency_keys (
    key         TEXT PRIMARY KEY,
    payment_id  TEXT        NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL
);

-- processed_webhook_events deduplicates replayed provider webhooks. Payment
-- providers guarantee AT-LEAST-once delivery, so the same event_id can arrive
-- multiple times (retries, network blips). Recording each processed event_id
-- and short-circuiting on a repeat makes ProcessEvent idempotent — we apply the
-- side effect (status update) exactly once even under redelivery.
CREATE TABLE IF NOT EXISTS processed_webhook_events (
    event_id    TEXT PRIMARY KEY,
    received_at TIMESTAMPTZ NOT NULL
);
