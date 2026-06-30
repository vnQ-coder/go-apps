-- 0001_init.sql
-- Creates the dedicated `jobs` schema and the jobs table.
--
-- WHY a dedicated schema: it namespaces this service's tables away from the
-- rest of the database (the OMS app shares this Postgres). `jobs.jobs` reads a
-- little oddly but is explicit: schema `jobs`, table `jobs`.

CREATE SCHEMA IF NOT EXISTS jobs;

CREATE TABLE IF NOT EXISTS jobs.jobs (
    id           TEXT        PRIMARY KEY,
    type         TEXT        NOT NULL,
    payload      JSONB       NOT NULL,
    status       TEXT        NOT NULL DEFAULT 'pending',
    attempts     INT         NOT NULL DEFAULT 0,
    max_attempts INT         NOT NULL DEFAULT 5,
    last_error   TEXT        NOT NULL DEFAULT '',
    run_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),

    CONSTRAINT jobs_status_check
        CHECK (status IN ('pending', 'running', 'done', 'failed'))
);

-- Index supporting the hot ClaimDue query:
--   WHERE status='pending' AND run_at <= now() ORDER BY run_at
-- A partial index on pending rows keeps it small and fast even when millions of
-- done/failed rows accumulate.
CREATE INDEX IF NOT EXISTS jobs_claim_idx
    ON jobs.jobs (run_at)
    WHERE status = 'pending';

-- Index for the List endpoint's status filter + recency ordering.
CREATE INDEX IF NOT EXISTS jobs_status_created_idx
    ON jobs.jobs (status, created_at DESC);
