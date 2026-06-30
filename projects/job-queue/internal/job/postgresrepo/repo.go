// Package postgresrepo is the Postgres adapter implementing job.Store via pgx.
//
// WHAT: SQL behind the domain's Store port. The interesting method is ClaimDue,
// which uses `FOR UPDATE SKIP LOCKED` — the reliable, contention-free way to let
// many workers (and many service instances) pull from one queue table.
//
// WHY SKIP LOCKED is the right tool:
//   - `FOR UPDATE` locks the selected rows so no other transaction can grab
//     them.
//   - `SKIP LOCKED` tells Postgres "don't wait for rows another worker already
//     locked — just skip them and give me the next free ones."
//   - Result: worker A and worker B running the same query at the same instant
//     get DISJOINT sets of jobs. No double-processing, no polling lock table,
//     no Redis needed.
//
// Analogy: a buffet line where each tray, once a guest's hand is on it, is
// invisible to the next guest. Everyone keeps moving; nobody fights over a
// tray.
//
// JS: BullMQ leans on Redis + Lua to get this exclusivity. With Postgres,
// SKIP LOCKED gives the same guarantee using the database you already have.
package postgresrepo

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/muhammadjamil/job-queue/internal/job"
)

// Repo is the pgx-backed implementation of job.Store.
type Repo struct {
	pool *pgxpool.Pool
}

// New returns a Repo bound to a pool.
func New(pool *pgxpool.Pool) *Repo { return &Repo{pool: pool} }

// Compile-time assertion: *Repo must satisfy job.Store. If a method signature
// drifts, the build breaks here with a clear message rather than at a call site.
var _ job.Store = (*Repo)(nil)

// columns lists the job columns in a fixed order shared by every SELECT/RETURNING
// so scanRow can be reused everywhere.
const columns = `id, type, payload, status, attempts, max_attempts, last_error, run_at, created_at, updated_at`

// Enqueue inserts a new job row.
func (r *Repo) Enqueue(ctx context.Context, j job.Job) error {
	const q = `
INSERT INTO jobs.jobs (` + columns + `)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`
	_, err := r.pool.Exec(ctx, q,
		j.ID, j.Type, j.Payload, j.Status, j.Attempts, j.MaxAttempts,
		j.LastError, j.RunAt, j.CreatedAt, j.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("postgresrepo: enqueue: %w", err)
	}
	return nil
}

// GetByID returns one job or job.ErrNotFound.
func (r *Repo) GetByID(ctx context.Context, id string) (job.Job, error) {
	const q = `SELECT ` + columns + ` FROM jobs.jobs WHERE id = $1`
	row := r.pool.QueryRow(ctx, q, id)
	j, err := scanRow(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return job.Job{}, job.ErrNotFound
	}
	if err != nil {
		return job.Job{}, fmt.Errorf("postgresrepo: get by id: %w", err)
	}
	return j, nil
}

// List returns jobs, optionally filtered by status, newest first.
func (r *Repo) List(ctx context.Context, status job.Status, limit int) ([]job.Job, error) {
	// Two query shapes to keep the parameter list simple and the planner happy.
	var (
		rows pgx.Rows
		err  error
	)
	if status == "" {
		const q = `SELECT ` + columns + ` FROM jobs.jobs ORDER BY created_at DESC LIMIT $1`
		rows, err = r.pool.Query(ctx, q, limit)
	} else {
		const q = `SELECT ` + columns + ` FROM jobs.jobs WHERE status = $1 ORDER BY created_at DESC LIMIT $2`
		rows, err = r.pool.Query(ctx, q, status, limit)
	}
	if err != nil {
		return nil, fmt.Errorf("postgresrepo: list: %w", err)
	}
	defer rows.Close()

	var out []job.Job
	for rows.Next() {
		j, err := scanRow(rows)
		if err != nil {
			return nil, fmt.Errorf("postgresrepo: list scan: %w", err)
		}
		out = append(out, j)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("postgresrepo: list iterate: %w", err)
	}
	return out, nil
}

// ClaimDue atomically claims up to `limit` pending, due jobs.
//
// THE QUERY (this is the whole point of the project):
//
//	UPDATE jobs.jobs
//	   SET status = 'running', updated_at = now()
//	 WHERE id IN (
//	     SELECT id FROM jobs.jobs
//	      WHERE status = 'pending' AND run_at <= now()
//	      ORDER BY run_at
//	      LIMIT $1
//	      FOR UPDATE SKIP LOCKED   -- <- the magic
//	 )
//	RETURNING ...
//
// The inner SELECT locks the chosen pending rows and SKIPs any a concurrent
// worker already locked. The outer UPDATE flips them to 'running' and RETURNs
// them — all in one statement, one implicit transaction. Two workers calling
// this simultaneously get non-overlapping batches.
func (r *Repo) ClaimDue(ctx context.Context, limit int) ([]job.Job, error) {
	const q = `
UPDATE jobs.jobs
   SET status = 'running', updated_at = now()
 WHERE id IN (
     SELECT id FROM jobs.jobs
      WHERE status = 'pending' AND run_at <= now()
      ORDER BY run_at
      LIMIT $1
      FOR UPDATE SKIP LOCKED
 )
RETURNING ` + columns

	rows, err := r.pool.Query(ctx, q, limit)
	if err != nil {
		return nil, fmt.Errorf("postgresrepo: claim due: %w", err)
	}
	defer rows.Close()

	var out []job.Job
	for rows.Next() {
		j, err := scanRow(rows)
		if err != nil {
			return nil, fmt.Errorf("postgresrepo: claim scan: %w", err)
		}
		out = append(out, j)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("postgresrepo: claim iterate: %w", err)
	}
	return out, nil
}

// MarkDone flips a job to terminal 'done'.
func (r *Repo) MarkDone(ctx context.Context, id string) error {
	const q = `UPDATE jobs.jobs SET status = 'done', updated_at = now() WHERE id = $1`
	return r.exec(ctx, "mark done", q, id)
}

// Reschedule records a failed attempt and returns the job to 'pending' with a
// future run_at (the backoff time computed by the worker).
func (r *Repo) Reschedule(ctx context.Context, id string, attempt int, nextRunAt time.Time, lastErr string) error {
	const q = `
UPDATE jobs.jobs
   SET status = 'pending', attempts = $2, run_at = $3, last_error = $4, updated_at = now()
 WHERE id = $1`
	return r.exec(ctx, "reschedule", q, id, attempt, nextRunAt, lastErr)
}

// MarkFailed flips a job to terminal 'failed' (dead-letter).
func (r *Repo) MarkFailed(ctx context.Context, id string, attempt int, lastErr string) error {
	const q = `
UPDATE jobs.jobs
   SET status = 'failed', attempts = $2, last_error = $3, updated_at = now()
 WHERE id = $1`
	return r.exec(ctx, "mark failed", q, id, attempt, lastErr)
}

// exec runs an UPDATE expected to touch exactly one row, mapping a zero-row
// result to job.ErrNotFound.
func (r *Repo) exec(ctx context.Context, op, q string, args ...any) error {
	tag, err := r.pool.Exec(ctx, q, args...)
	if err != nil {
		return fmt.Errorf("postgresrepo: %s: %w", op, err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("postgresrepo: %s: %w", op, job.ErrNotFound)
	}
	return nil
}

// rowScanner abstracts pgx.Row and pgx.Rows (both have Scan) so scanRow serves
// single-row and multi-row queries.
type rowScanner interface {
	Scan(dest ...any) error
}

// scanRow reads one job row in the fixed `columns` order.
func scanRow(s rowScanner) (job.Job, error) {
	var j job.Job
	err := s.Scan(
		&j.ID, &j.Type, &j.Payload, &j.Status, &j.Attempts, &j.MaxAttempts,
		&j.LastError, &j.RunAt, &j.CreatedAt, &j.UpdatedAt,
	)
	return j, err
}
