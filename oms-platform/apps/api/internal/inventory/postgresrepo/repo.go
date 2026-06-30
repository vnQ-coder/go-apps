// Package postgresrepo is the Postgres-backed implementation of inventory
// storage. As with order's postgresrepo, it lives in its OWN package so the
// inventory DOMAIN stays free of pgx/SQL. It imports the inventory package
// (for the Line type and the sentinel errors) — never the reverse. It satisfies
// inventory.Repository structurally, so it doesn't import the interface itself.
//
// This is the heart of Phase 6: PESSIMISTIC locking with SELECT ... FOR UPDATE
// inside a transaction to prevent overselling under concurrency.
package postgresrepo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/muhammadjamil/oms/internal/inventory"
)

// Repo wraps the connection pool. Stateless and concurrency-safe: pgxpool hands
// out a connection per query/transaction, so one Repo is shared across all
// goroutines.
type Repo struct {
	pool *pgxpool.Pool
}

func New(pool *pgxpool.Pool) *Repo {
	return &Repo{pool: pool}
}

// Reserve is the all-or-nothing reservation, and the whole point of this phase.
//
// THE CONCURRENCY PROBLEM: two requests both read "available = 1" for the same
// SKU, both decide "yes there's stock", both decrement → available = -1. That's
// overselling. A naive read-then-write has a race window between the read and
// the write.
//
// THE FIX — PESSIMISTIC LOCK: SELECT ... FOR UPDATE. Inside a transaction, that
// statement takes a ROW-LEVEL write lock on each selected row. A second
// transaction that tries to SELECT ... FOR UPDATE the same row BLOCKS until the
// first transaction commits or rolls back. So the read-check-write becomes
// effectively serialized per row: the loser sees the ALREADY-decremented value
// and correctly fails. No overselling possible. It's "pessimistic" because we
// take the lock UP FRONT, assuming a conflict, rather than detecting it after
// the fact (that would be optimistic, like order.UpdateStatus).
//
// Steps, all inside ONE transaction:
//  1. Idempotency check: if order_id already reserved, commit and return nil.
//  2. For each line (caller pre-sorted by SKU to avoid deadlocks), SELECT the
//     row FOR UPDATE → this acquires the lock and reads current available.
//  3. Verify enough stock; if not, ROLL BACK everything and return the sentinel.
//  4. UPDATE: available -= qty, reserved += qty.
//  5. INSERT the reservation row (records what was held).
//  6. Commit.
func (r *Repo) Reserve(ctx context.Context, orderID string, lines []inventory.Line, now time.Time) error {
	// Begin a transaction. Everything below shares this tx, so the locks taken
	// by FOR UPDATE are held until we Commit/Rollback.
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	// defer Rollback is the safety net: if we return early (error or panic)
	// without committing, the tx is rolled back and locks released. Rollback
	// after a successful Commit is a harmless no-op (pgx returns ErrTxClosed,
	// which we deliberately ignore), so this single defer covers every path.
	defer tx.Rollback(ctx)

	// Step 1: idempotency. If we've already reserved for this order, do nothing.
	// A SELECT here is enough; the PRIMARY KEY on order_id also makes the later
	// INSERT fail if a concurrent duplicate slips past this check.
	var exists bool
	err = tx.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM inventory_reservations WHERE order_id = $1)`,
		orderID,
	).Scan(&exists)
	if err != nil {
		return fmt.Errorf("check existing reservation: %w", err)
	}
	if exists {
		// Already reserved → idempotent success. Commit (nothing changed) and
		// return. We commit rather than rollback purely for symmetry/clarity;
		// either is fine since we made no writes.
		if err := tx.Commit(ctx); err != nil {
			return fmt.Errorf("commit idempotent reserve: %w", err)
		}
		return nil
	}

	// Steps 2–4: lock, verify, decrement — per line, in the caller's SKU order.
	for _, l := range lines {
		var available int
		// SELECT ... FOR UPDATE: take the row lock and read current stock. If a
		// concurrent reservation holds this row, this line BLOCKS here until the
		// other tx finishes — and then we read its post-decrement value.
		err := tx.QueryRow(ctx,
			`SELECT available FROM inventory WHERE sku = $1 FOR UPDATE`,
			l.SKU,
		).Scan(&available)
		if errors.Is(err, pgx.ErrNoRows) {
			// Unknown SKU. Returning here triggers the deferred Rollback, undoing
			// any earlier lines' decrements — preserving all-or-nothing.
			return fmt.Errorf("sku %s: %w", l.SKU, inventory.ErrSKUNotFound)
		}
		if err != nil {
			return fmt.Errorf("lock sku %s: %w", l.SKU, err)
		}

		if available < l.Quantity {
			// Not enough stock. Roll back the WHOLE reservation (deferred) and
			// report the domain sentinel. Nothing is left half-reserved.
			return fmt.Errorf("sku %s: have %d, need %d: %w",
				l.SKU, available, l.Quantity, inventory.ErrInsufficientStock)
		}

		// Enough stock: move qty from available → reserved. The CHECK constraint
		// in the schema is a backstop; our logic above already guarantees this
		// won't drive available negative.
		if _, err := tx.Exec(ctx,
			`UPDATE inventory SET available = available - $1, reserved = reserved + $1 WHERE sku = $2`,
			l.Quantity, l.SKU,
		); err != nil {
			return fmt.Errorf("decrement sku %s: %w", l.SKU, err)
		}
	}

	// Step 5: record WHAT we held, so Release can reverse exactly these amounts.
	linesJSON, err := json.Marshal(lines)
	if err != nil {
		return fmt.Errorf("marshal reserved lines: %w", err)
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO inventory_reservations (order_id, created_at, lines) VALUES ($1, $2, $3)`,
		orderID, now, linesJSON,
	); err != nil {
		return fmt.Errorf("insert reservation: %w", err)
	}

	// Step 6: commit. Only now are the decrements durable and the locks released.
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit reserve: %w", err)
	}
	return nil
}

// Release reverses a reservation in one transaction: give the held units back
// (available += qty, reserved -= qty for each held line) and delete the
// reservation row. Idempotent: if there's no reservation for orderID, it's a
// no-op success — releasing twice, or releasing something never reserved, must
// not error or corrupt counts.
func (r *Repo) Release(ctx context.Context, orderID string) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	// Read the held lines. FOR UPDATE locks the reservation row so two concurrent
	// Releases of the same order can't both reverse it (the second sees no row
	// after the first deletes and commits).
	var linesJSON []byte
	err = tx.QueryRow(ctx,
		`SELECT lines FROM inventory_reservations WHERE order_id = $1 FOR UPDATE`,
		orderID,
	).Scan(&linesJSON)
	if errors.Is(err, pgx.ErrNoRows) {
		// Nothing to release → idempotent success.
		return nil
	}
	if err != nil {
		return fmt.Errorf("load reservation %s: %w", orderID, err)
	}

	var lines []inventory.Line
	if err := json.Unmarshal(linesJSON, &lines); err != nil {
		return fmt.Errorf("unmarshal reserved lines: %w", err)
	}

	// Reverse each line. We also lock the inventory rows (implicitly, via the
	// UPDATE, which takes a row lock) so the counts stay consistent under
	// concurrent reserve/release.
	for _, l := range lines {
		if _, err := tx.Exec(ctx,
			`UPDATE inventory SET available = available + $1, reserved = reserved - $1 WHERE sku = $2`,
			l.Quantity, l.SKU,
		); err != nil {
			return fmt.Errorf("restore sku %s: %w", l.SKU, err)
		}
	}

	// Drop the reservation record so a future Reserve with this order_id is
	// treated as fresh, and a repeat Release is the no-op above.
	if _, err := tx.Exec(ctx,
		`DELETE FROM inventory_reservations WHERE order_id = $1`, orderID,
	); err != nil {
		return fmt.Errorf("delete reservation %s: %w", orderID, err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit release: %w", err)
	}
	return nil
}

// List returns all stock rows, ordered by SKU. A plain read — no transaction
// needed (a single SELECT is already a consistent snapshot).
func (r *Repo) List(ctx context.Context) ([]inventory.Stock, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT sku, available, reserved FROM inventory ORDER BY sku`)
	if err != nil {
		return nil, fmt.Errorf("query inventory: %w", err)
	}
	defer rows.Close()

	var out []inventory.Stock
	for rows.Next() {
		var s inventory.Stock
		if err := rows.Scan(&s.SKU, &s.Available, &s.Reserved); err != nil {
			return nil, fmt.Errorf("scan stock: %w", err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate inventory: %w", err)
	}
	return out, nil
}
