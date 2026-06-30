-- Migration 0001: orders schema.
-- Plain .sql files applied in lexical order are the simplest migration strategy
-- that still scales. We run them with a tiny embedded migrator (see
-- internal/platform/postgres). Tools like golang-migrate/goose do the same with
-- more features (down-migrations, versioning table); we keep it minimal.

CREATE TABLE IF NOT EXISTS orders (
    id           TEXT PRIMARY KEY,
    customer_id  TEXT        NOT NULL,
    status       TEXT        NOT NULL,
    total_cents  BIGINT      NOT NULL CHECK (total_cents >= 0),
    -- The line items live as JSONB. For an aggregate read/written as a whole,
    -- embedding items avoids a join and keeps the order atomic. If we needed to
    -- query across items (e.g. "all orders containing SKU X"), a child table
    -- would be better. Tradeoff noted; JSONB is right for THIS access pattern.
    items        JSONB       NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL,
    updated_at   TIMESTAMPTZ NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_orders_customer_id ON orders (customer_id);
CREATE INDEX IF NOT EXISTS idx_orders_status      ON orders (status);
