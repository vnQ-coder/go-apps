// Package postgresrepo is the Postgres-backed implementation of order storage.
//
// It lives in its OWN package (not in package order) so the domain stays free
// of pgx/SQL imports. It imports the domain, never the reverse. The service
// layer (Phase 5) will declare the interface it needs; this type satisfies that
// interface implicitly — Go interfaces are satisfied structurally, so the repo
// does not import or even know about the interface.
package postgresrepo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/muhammadjamil/oms/internal/order"
)

// Repo wraps the connection pool. It carries no per-request state, so a single
// Repo is shared across all goroutines — pgxpool is concurrency-safe.
type Repo struct {
	pool *pgxpool.Pool
}

func New(pool *pgxpool.Pool) *Repo {
	return &Repo{pool: pool}
}

// Create inserts a new order. We marshal Items to JSONB. Note ctx is the FIRST
// argument on every method — it carries cancellation/deadline from the inbound
// HTTP request all the way to the DB driver, so a cancelled request aborts its
// query instead of wasting DB work.
func (r *Repo) Create(ctx context.Context, o *order.Order) error {
	items, err := json.Marshal(o.Items)
	if err != nil {
		return fmt.Errorf("marshal items: %w", err)
	}
	const q = `
		INSERT INTO orders (id, customer_id, status, total_cents, items, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`
	_, err = r.pool.Exec(ctx, q,
		o.ID, o.CustomerID, string(o.Status), o.TotalCents, items, o.CreatedAt, o.UpdatedAt)
	if err != nil {
		return fmt.Errorf("insert order: %w", err)
	}
	return nil
}

// GetByID loads one order. pgx.ErrNoRows is mapped to our ErrNotFound so
// callers depend on our package's error, not pgx's.
func (r *Repo) GetByID(ctx context.Context, id string) (*order.Order, error) {
	const q = `
		SELECT id, customer_id, status, total_cents, items, created_at, updated_at
		FROM orders WHERE id = $1`
	return scanOrder(r.pool.QueryRow(ctx, q, id))
}

// UpdateStatus persists a status change with an optimistic guard: it only
// updates if the CURRENT status still matches what the caller last saw
// (expectedFrom). If a concurrent writer already moved the row, 0 rows match
// and we report a conflict. This is optimistic concurrency control at the SQL
// level — no locks held, conflicts detected at write time. (Deeper in Phase 6.)
func (r *Repo) UpdateStatus(ctx context.Context, id string, expectedFrom, to order.Status, updatedAt time.Time) error {
	const q = `
		UPDATE orders SET status = $1, updated_at = $2
		WHERE id = $3 AND status = $4`
	tag, err := r.pool.Exec(ctx, q, string(to), updatedAt, id, string(expectedFrom))
	if err != nil {
		return fmt.Errorf("update status: %w", err)
	}
	if tag.RowsAffected() == 0 {
		// Either the row doesn't exist or its status already changed.
		return order.ErrNotFound
	}
	return nil
}

// List returns a page of orders, newest first, optionally filtered by status.
// We build the WHERE clause with a parameterized status to stay injection-safe,
// and always bound the result with LIMIT/OFFSET. ORDER BY created_at DESC gives
// a stable, useful default for an ops view.
func (r *Repo) List(ctx context.Context, p order.ListParams) ([]*order.Order, error) {
	const base = `
		SELECT id, customer_id, status, total_cents, items, created_at, updated_at
		FROM orders`
	var (
		rows pgx.Rows
		err  error
	)
	if p.Status != "" {
		rows, err = r.pool.Query(ctx, base+`
			WHERE status = $1 ORDER BY created_at DESC LIMIT $2 OFFSET $3`,
			string(p.Status), p.Limit, p.Offset)
	} else {
		rows, err = r.pool.Query(ctx, base+`
			ORDER BY created_at DESC LIMIT $1 OFFSET $2`, p.Limit, p.Offset)
	}
	if err != nil {
		return nil, fmt.Errorf("query orders: %w", err)
	}
	defer rows.Close()

	var out []*order.Order
	for rows.Next() {
		o, err := scanOrder(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	if err := rows.Err(); err != nil { // surface iteration errors (e.g. conn drop)
		return nil, fmt.Errorf("iterate orders: %w", err)
	}
	return out, nil
}

// Count returns the total number of orders matching the status filter, so the
// UI can compute page counts. Kept as a separate query for clarity.
func (r *Repo) Count(ctx context.Context, status order.Status) (int, error) {
	var n int
	var err error
	if status != "" {
		err = r.pool.QueryRow(ctx, `SELECT count(*) FROM orders WHERE status = $1`, string(status)).Scan(&n)
	} else {
		err = r.pool.QueryRow(ctx, `SELECT count(*) FROM orders`).Scan(&n)
	}
	if err != nil {
		return 0, fmt.Errorf("count orders: %w", err)
	}
	return n, nil
}

// rowScanner is satisfied by both pgx.Row and pgx.Rows, so scanOrder works for
// single-row and multi-row queries. Accepting an interface keeps it reusable.
type rowScanner interface {
	Scan(dest ...any) error
}

func scanOrder(row rowScanner) (*order.Order, error) {
	var (
		o         order.Order
		status    string
		itemsJSON []byte
	)
	err := row.Scan(&o.ID, &o.CustomerID, &status, &o.TotalCents, &itemsJSON, &o.CreatedAt, &o.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, order.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scan order: %w", err)
	}
	o.Status = order.Status(status)
	if err := json.Unmarshal(itemsJSON, &o.Items); err != nil {
		return nil, fmt.Errorf("unmarshal items: %w", err)
	}
	return &o, nil
}
