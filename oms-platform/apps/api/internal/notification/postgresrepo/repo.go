// Package postgresrepo is the Postgres-backed implementation of the notification
// outbox Store. Like order/postgresrepo, it lives in its own package so the
// domain (package notification) stays free of pgx/SQL. It imports the domain;
// the domain never imports it. The notification.Store interface is satisfied
// structurally — this type doesn't even import that interface name.
package postgresrepo

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/muhammadjamil/oms/internal/notification"
)

// statusProcessing is the transient "claimed" marker. It is NOT part of the
// domain's Status enum because only the repo's work-queue mechanism uses it: a
// row is flipped pending -> processing the instant a dispatcher claims it, so a
// second dispatcher's FetchPending won't see it as pending.
const statusProcessing = "processing"

// Repo wraps the pool. Stateless and shared across goroutines (pgxpool is
// concurrency-safe), exactly like order/postgresrepo.Repo.
type Repo struct {
	pool *pgxpool.Pool
}

func New(pool *pgxpool.Pool) *Repo {
	return &Repo{pool: pool}
}

// Enqueue inserts a pending outbox row. ctx is first so a cancelled producer
// request aborts the insert. created_at/updated_at come from the domain object
// so the caller's injected clock controls time.
func (r *Repo) Enqueue(ctx context.Context, n notification.Notification) error {
	const q = `
		INSERT INTO notification_outbox
			(id, kind, recipient, payload, status, attempts, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`
	status := n.Status
	if status == "" {
		status = notification.StatusPending
	}
	_, err := r.pool.Exec(ctx, q,
		n.ID, string(n.Kind), n.Recipient, []byte(n.Payload),
		string(status), n.Attempts, n.CreatedAt, n.UpdatedAt)
	if err != nil {
		return fmt.Errorf("insert outbox row: %w", err)
	}
	return nil
}

// FetchPending atomically CLAIMS up to `limit` pending rows for THIS dispatcher
// and returns them, flipping their status to 'processing'.
//
// The query is the canonical SQL work-queue pattern:
//
//	UPDATE ... SET status='processing'
//	WHERE id IN (
//	    SELECT id FROM notification_outbox
//	    WHERE status='pending'
//	    ORDER BY created_at
//	    LIMIT $1
//	    FOR UPDATE SKIP LOCKED   -- <- the magic
//	)
//	RETURNING ...
//
// WHY `FOR UPDATE SKIP LOCKED`?
//   - FOR UPDATE row-locks the selected pending rows inside this statement's
//     implicit transaction, so no other dispatcher can grab them simultaneously.
//   - SKIP LOCKED tells Postgres "if a row is already locked by another
//     dispatcher's concurrent SELECT, don't wait for it — skip it and take the
//     next one." Without SKIP LOCKED, a second dispatcher would BLOCK until the
//     first commits, serialising all workers. With it, N dispatchers each claim
//     a DISJOINT set of rows and run fully in parallel.
//   - Flipping to 'processing' in the same statement means the claim is durable
//     once the statement commits: another poll won't re-see these as pending.
//
// This is how you build a safe, horizontally-scalable job queue on plain
// Postgres — no Redis, no Kafka — for moderate volumes.
func (r *Repo) FetchPending(ctx context.Context, limit int) ([]notification.Notification, error) {
	const q = `
		UPDATE notification_outbox AS o
		SET status = $1, updated_at = now()
		WHERE o.id IN (
			SELECT id FROM notification_outbox
			WHERE status = 'pending'
			ORDER BY created_at
			LIMIT $2
			FOR UPDATE SKIP LOCKED
		)
		RETURNING id, kind, recipient, payload, status, attempts, created_at, updated_at`

	rows, err := r.pool.Query(ctx, q, statusProcessing, limit)
	if err != nil {
		return nil, fmt.Errorf("claim pending notifications: %w", err)
	}
	defer rows.Close()

	var out []notification.Notification
	for rows.Next() {
		n, err := scanNotification(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *n)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate claimed notifications: %w", err)
	}
	return out, nil
}

// MarkSent moves a row to its terminal 'sent' state. Idempotent-ish: if the row
// is gone we report ErrNotFound so the caller knows the update no-oped.
func (r *Repo) MarkSent(ctx context.Context, id string) error {
	const q = `
		UPDATE notification_outbox
		SET status = $1, updated_at = now()
		WHERE id = $2`
	tag, err := r.pool.Exec(ctx, q, string(notification.StatusSent), id)
	if err != nil {
		return fmt.Errorf("mark sent: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return notification.ErrNotFound
	}
	return nil
}

// MarkFailed records a terminal 'failed' state and the attempt count for
// observability/alerting. (A real system might route these to a dead-letter
// table for manual replay.)
func (r *Repo) MarkFailed(ctx context.Context, id string, attempts int) error {
	const q = `
		UPDATE notification_outbox
		SET status = $1, attempts = $2, updated_at = now()
		WHERE id = $3`
	tag, err := r.pool.Exec(ctx, q, string(notification.StatusFailed), attempts, id)
	if err != nil {
		return fmt.Errorf("mark failed: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return notification.ErrNotFound
	}
	return nil
}

// rowScanner is satisfied by pgx.Row and pgx.Rows alike, so scanNotification
// works for both single- and multi-row queries (mirrors order/postgresrepo).
type rowScanner interface {
	Scan(dest ...any) error
}

func scanNotification(row rowScanner) (*notification.Notification, error) {
	var (
		n       notification.Notification
		kind    string
		status  string
		payload []byte
	)
	err := row.Scan(&n.ID, &kind, &n.Recipient, &payload, &status, &n.Attempts, &n.CreatedAt, &n.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, notification.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scan notification: %w", err)
	}
	n.Kind = notification.Kind(kind)
	n.Status = notification.Status(status)
	// Copy payload bytes into the RawMessage; pgx may reuse the backing buffer.
	n.Payload = append([]byte(nil), payload...)
	return &n, nil
}
