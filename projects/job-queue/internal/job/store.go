package job

import (
	"context"
	"time"
)

// Store is the persistence port for jobs. It is CONSUMER-OWNED: it lives in the
// domain package (the consumer) and is implemented by adapters (postgresrepo,
// or an in-memory fake in tests).
//
// WHY define the interface here and not in postgresrepo: in hexagonal terms the
// domain declares what it needs; adapters supply it. This inverts the
// dependency so the domain never imports pgx, and tests can substitute a fake.
//
// Analogy: the domain posts a job description ("I need something that can claim
// due work and mark it done"); Postgres applies for the job. The domain never
// learns Postgres's home address.
//
// JS: equivalent to a TypeScript `interface JobStore { claimDue(...) }` that
// both a Prisma-backed repo and a test double implement.
type Store interface {
	// Enqueue persists a new job. The job's ID/timestamps are expected to be
	// set by the caller (Service) before insert; implementations write the row.
	Enqueue(ctx context.Context, j Job) error

	// GetByID returns the job, or ErrNotFound.
	GetByID(ctx context.Context, id string) (Job, error)

	// List returns jobs, optionally filtered by status (empty = all),
	// newest first.
	List(ctx context.Context, status Status, limit int) ([]Job, error)

	// ClaimDue atomically claims up to `limit` jobs that are pending and due
	// (run_at <= now), flipping them to 'running' and returning them.
	//
	// THIS IS THE CONCURRENCY-CRITICAL METHOD. The Postgres implementation uses
	// `FOR UPDATE SKIP LOCKED` so that N concurrent workers / service instances
	// never claim the same row. See postgresrepo for the SQL.
	//
	// JS: BullMQ achieves the same "exactly one worker gets the job" guarantee
	// with Redis Lua scripts + BRPOPLPUSH. We get it from Postgres row locks.
	ClaimDue(ctx context.Context, limit int) ([]Job, error)

	// MarkDone transitions a running job to 'done' (terminal, success).
	MarkDone(ctx context.Context, id string) error

	// Reschedule records a failed attempt: bumps attempts, sets run_at to the
	// next backoff time, stores lastErr, and returns the job to 'pending' so it
	// will be claimed again when due.
	Reschedule(ctx context.Context, id string, attempt int, nextRunAt time.Time, lastErr string) error

	// MarkFailed transitions a job to 'failed' (terminal, dead-letter) after
	// retries are exhausted, recording the final error.
	MarkFailed(ctx context.Context, id string, attempt int, lastErr string) error
}
