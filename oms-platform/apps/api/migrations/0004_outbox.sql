-- Migration 0004: notification outbox (the OUTBOX pattern).
--
-- WHY an outbox table? When a business change happens (e.g. an order is placed)
-- we want to ALSO send a notification. If we called the email/SMS provider
-- directly inside the request, two bad things happen:
--   1) The provider is slow/down -> the user's request is slow/fails.
--   2) We commit the order to the DB but the email call crashes right after
--      -> we have NO record we still owe an email. The notification is lost.
--
-- The outbox fixes this: in the SAME database transaction that writes the
-- business change, we INSERT a row here. Commit is atomic, so "order saved" and
-- "notification owed" are saved together or not at all. A separate background
-- dispatcher later reads unsent rows and actually delivers them. This gives
-- AT-LEAST-ONCE delivery: a crash mid-send just leaves the row 'pending' (or
-- 'processing'), so the next poll retries it. (At-least-once, not exactly-once,
-- is why downstream consumers should be idempotent.)

CREATE TABLE IF NOT EXISTS notification_outbox (
    id          TEXT        PRIMARY KEY,
    kind        TEXT        NOT NULL,                  -- order_confirmation, order_cancelled, payment_receipt
    recipient   TEXT        NOT NULL,                  -- email address / phone number
    payload     JSONB       NOT NULL,                  -- arbitrary event data the Sender renders
    status      TEXT        NOT NULL DEFAULT 'pending',-- pending | processing | sent | failed
    attempts    INT         NOT NULL DEFAULT 0,        -- delivery attempts so far (for retry/backoff caps)
    created_at  TIMESTAMPTZ NOT NULL,
    updated_at  TIMESTAMPTZ NOT NULL
);

-- The poller's hot query is "find the oldest pending rows". An index on status
-- lets Postgres skip already-sent rows instead of scanning the whole table as
-- the outbox grows. (created_at ordering is satisfied well enough by the table
-- for teaching scale; a composite (status, created_at) index would help at
-- larger volume.)
CREATE INDEX IF NOT EXISTS idx_notification_outbox_status ON notification_outbox (status);
