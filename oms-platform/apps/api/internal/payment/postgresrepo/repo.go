// Package postgresrepo is the Postgres-backed implementation of payment storage.
//
// Like the order repo, it lives in its OWN package so the payment domain stays
// free of pgx/SQL imports. It imports the domain (internal/payment), never the
// reverse. The service declares the Repository interface it needs; this Repo
// satisfies it structurally — Go interfaces are implicit, so this package does
// not import or even reference that interface by name.
package postgresrepo

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/muhammadjamil/oms/internal/payment"
)

// uniqueViolation is the Postgres SQLSTATE for a unique-constraint violation.
// Mapping this specific code (not just "any insert error") to a domain sentinel
// is what lets the service distinguish an idempotency-key RACE from a real DB
// failure. Magic string in one place, named.
const uniqueViolation = "23505"

// Repo wraps the connection pool. It is stateless per request, so a single Repo
// is shared across all goroutines — pgxpool is concurrency-safe.
type Repo struct {
	pool *pgxpool.Pool
}

func New(pool *pgxpool.Pool) *Repo {
	return &Repo{pool: pool}
}

// isUniqueViolation reports whether err is a Postgres 23505. We unwrap into a
// *pgconn.PgError (pgx's typed error) and check its Code. This is the robust way
// to detect a specific DB condition rather than string-matching the message.
func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == uniqueViolation
}

// GetPaymentByIdempotencyKey resolves a key to its payment via a join. A missing
// key maps to payment.ErrNotFound so the service depends only on our domain.
func (r *Repo) GetPaymentByIdempotencyKey(ctx context.Context, key string) (*payment.Payment, error) {
	const q = `
		SELECT p.id, p.order_id, p.amount_cents, p.status, p.created_at, p.updated_at
		FROM idempotency_keys k
		JOIN payments p ON p.id = k.payment_id
		WHERE k.key = $1`
	return scanPayment(r.pool.QueryRow(ctx, q, key))
}

// CreateWithIdempotencyKey inserts the payment AND the key->payment mapping in a
// SINGLE transaction. Atomicity is the whole point: we must never end up with a
// payment but no key, or a key pointing at a half-written payment.
//
// If the key already exists (concurrent request with the same key), the second
// INSERT raises a 23505 which we translate to ErrIdempotencyKeyExists so the
// service can recover the winning payment. We roll back on any error so no
// partial state survives.
func (r *Repo) CreateWithIdempotencyKey(ctx context.Context, p *payment.Payment, key string) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	// Rollback is a no-op once the tx is committed, so this deferred call is the
	// safe "undo unless we explicitly committed" pattern.
	defer tx.Rollback(ctx)

	const insertPayment = `
		INSERT INTO payments (id, order_id, amount_cents, status, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6)`
	if _, err := tx.Exec(ctx, insertPayment,
		p.ID, p.OrderID, p.AmountCents, string(p.Status), p.CreatedAt, p.UpdatedAt); err != nil {
		return fmt.Errorf("insert payment: %w", err)
	}

	const insertKey = `
		INSERT INTO idempotency_keys (key, payment_id, created_at)
		VALUES ($1, $2, $3)`
	if _, err := tx.Exec(ctx, insertKey, key, p.ID, p.CreatedAt); err != nil {
		if isUniqueViolation(err) {
			// Translate the race into a recognizable sentinel. We wrap so callers
			// can both errors.Is it and see the underlying detail.
			return fmt.Errorf("%w: %v", payment.ErrIdempotencyKeyExists, err)
		}
		return fmt.Errorf("insert idempotency key: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit tx: %w", err)
	}
	return nil
}

// UpdatePaymentStatus persists a resolved status. A missing row maps to
// ErrNotFound.
func (r *Repo) UpdatePaymentStatus(ctx context.Context, id string, status payment.Status, updatedAt time.Time) error {
	const q = `UPDATE payments SET status = $1, updated_at = $2 WHERE id = $3`
	tag, err := r.pool.Exec(ctx, q, string(status), updatedAt, id)
	if err != nil {
		return fmt.Errorf("update payment status: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return payment.ErrNotFound
	}
	return nil
}

// GetPaymentByID loads one payment; pgx.ErrNoRows maps to our ErrNotFound.
func (r *Repo) GetPaymentByID(ctx context.Context, id string) (*payment.Payment, error) {
	const q = `
		SELECT id, order_id, amount_cents, status, created_at, updated_at
		FROM payments WHERE id = $1`
	return scanPayment(r.pool.QueryRow(ctx, q, id))
}

// MarkWebhookProcessed records an event id as handled. A duplicate id (a
// replayed webhook) raises a 23505 which we translate to
// ErrEventAlreadyProcessed so the processor can dedup. The unique PK on event_id
// is the actual enforcement; this method just classifies the resulting error.
func (r *Repo) MarkWebhookProcessed(ctx context.Context, eventID string, receivedAt time.Time) error {
	const q = `INSERT INTO processed_webhook_events (event_id, received_at) VALUES ($1, $2)`
	if _, err := r.pool.Exec(ctx, q, eventID, receivedAt); err != nil {
		if isUniqueViolation(err) {
			return fmt.Errorf("%w: %v", payment.ErrEventAlreadyProcessed, err)
		}
		return fmt.Errorf("record webhook event: %w", err)
	}
	return nil
}

// rowScanner is satisfied by both pgx.Row and pgx.Rows, keeping scanPayment
// reusable for single- and multi-row queries.
type rowScanner interface {
	Scan(dest ...any) error
}

func scanPayment(row rowScanner) (*payment.Payment, error) {
	var (
		p      payment.Payment
		status string
	)
	err := row.Scan(&p.ID, &p.OrderID, &p.AmountCents, &status, &p.CreatedAt, &p.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, payment.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scan payment: %w", err)
	}
	p.Status = payment.Status(status)
	return &p, nil
}
