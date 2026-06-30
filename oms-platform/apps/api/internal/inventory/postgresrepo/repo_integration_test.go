//go:build integration

// This file only compiles/runs under `go test -tags=integration`, keeping the
// default unit-test stage fast and DB-free. The blank line after the build tag
// is required syntax for Go's conditional compilation.
package postgresrepo

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/muhammadjamil/oms/internal/inventory"
	pg "github.com/muhammadjamil/oms/internal/platform/postgres"
	"github.com/muhammadjamil/oms/migrations"
)

func testDSN() string {
	if v := os.Getenv("TEST_DATABASE_URL"); v != "" {
		return v
	}
	// Default points at the already-running shared Postgres (host :5433),
	// dedicated `oms` database — same target as the order integration tests.
	return "postgres://copilot:copilot@localhost:5433/oms?sslmode=disable"
}

// setup connects, migrates (applying 0001 + our 0002), truncates the inventory
// tables, seeds a couple of SKUs, and returns a clean Repo. t.Cleanup closes the
// pool so tests don't leak connections.
func setup(t *testing.T) *Repo {
	t.Helper()
	ctx := context.Background()

	pool, err := pg.Connect(ctx, testDSN(), pg.PoolConfig{})
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	if err := pg.Migrate(ctx, pool, migrations.FS); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	// TRUNCATE both tables so each test starts from a known-empty state. (0001
	// also creates `orders`; that's harmless and we leave it alone.)
	if _, err := pool.Exec(ctx, "TRUNCATE inventory, inventory_reservations"); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	// Seed a couple of SKUs with generous stock for the non-concurrency tests.
	if _, err := pool.Exec(ctx,
		`INSERT INTO inventory (sku, available, reserved) VALUES ('BOOK-1', 5, 0), ('PEN-1', 10, 0)`,
	); err != nil {
		t.Fatalf("seed: %v", err)
	}
	t.Cleanup(pool.Close)
	return New(pool)
}

// seedSKU resets a single SKU to a known available count (used by the
// concurrency test which needs available=1 specifically).
func seedSKU(t *testing.T, r *Repo, sku string, available int) {
	t.Helper()
	if _, err := r.pool.Exec(context.Background(),
		`INSERT INTO inventory (sku, available, reserved) VALUES ($1, $2, 0)
		 ON CONFLICT (sku) DO UPDATE SET available = EXCLUDED.available, reserved = 0`,
		sku, available,
	); err != nil {
		t.Fatalf("seed sku %s: %v", sku, err)
	}
}

func availableFor(t *testing.T, r *Repo, sku string) (available, reserved int) {
	t.Helper()
	if err := r.pool.QueryRow(context.Background(),
		`SELECT available, reserved FROM inventory WHERE sku = $1`, sku,
	).Scan(&available, &reserved); err != nil {
		t.Fatalf("read sku %s: %v", sku, err)
	}
	return available, reserved
}

func TestReserveAndRelease(t *testing.T) {
	r := setup(t)
	ctx := context.Background()

	lines := []inventory.Line{{SKU: "BOOK-1", Quantity: 2}}
	if err := r.Reserve(ctx, "ord-1", lines, time.Now().UTC()); err != nil {
		t.Fatalf("reserve: %v", err)
	}
	if a, res := availableFor(t, r, "BOOK-1"); a != 3 || res != 2 {
		t.Errorf("after reserve: available=%d reserved=%d, want 3/2", a, res)
	}

	if err := r.Release(ctx, "ord-1"); err != nil {
		t.Fatalf("release: %v", err)
	}
	if a, res := availableFor(t, r, "BOOK-1"); a != 5 || res != 0 {
		t.Errorf("after release: available=%d reserved=%d, want 5/0", a, res)
	}
}

func TestReserveInsufficientRollsBack(t *testing.T) {
	r := setup(t)
	ctx := context.Background()

	// BOOK-1 fits (5>=2) but PEN-1 doesn't (10<99). The whole tx must roll back.
	err := r.Reserve(ctx, "ord-1", []inventory.Line{
		{SKU: "BOOK-1", Quantity: 2},
		{SKU: "PEN-1", Quantity: 99},
	}, time.Now().UTC())
	if !errors.Is(err, inventory.ErrInsufficientStock) {
		t.Fatalf("got %v, want ErrInsufficientStock", err)
	}
	if a, res := availableFor(t, r, "BOOK-1"); a != 5 || res != 0 {
		t.Errorf("BOOK-1 not rolled back: available=%d reserved=%d, want 5/0", a, res)
	}
}

func TestReserveUnknownSKU(t *testing.T) {
	r := setup(t)
	err := r.Reserve(context.Background(), "ord-1",
		[]inventory.Line{{SKU: "GHOST", Quantity: 1}}, time.Now().UTC())
	if !errors.Is(err, inventory.ErrSKUNotFound) {
		t.Fatalf("got %v, want ErrSKUNotFound", err)
	}
}

func TestReserveIdempotent(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	lines := []inventory.Line{{SKU: "BOOK-1", Quantity: 2}}

	if err := r.Reserve(ctx, "ord-1", lines, time.Now().UTC()); err != nil {
		t.Fatalf("first reserve: %v", err)
	}
	if err := r.Reserve(ctx, "ord-1", lines, time.Now().UTC()); err != nil {
		t.Fatalf("second reserve (idempotent): %v", err)
	}
	// Stock decremented exactly once.
	if a, res := availableFor(t, r, "BOOK-1"); a != 3 || res != 2 {
		t.Errorf("idempotent re-reserve double-counted: available=%d reserved=%d, want 3/2", a, res)
	}
}

// TestConcurrentReserveNoOverselling is the proof that pessimistic locking
// prevents overselling. We seed exactly ONE unit, then fire 10 goroutines that
// each try to reserve 1 unit under a DISTINCT order_id. Exactly one must win;
// the other nine must get ErrInsufficientStock. If our SELECT ... FOR UPDATE
// were missing, multiple goroutines would read available=1 simultaneously and
// oversell, driving stock negative (and the DB CHECK would error instead).
func TestConcurrentReserveNoOverselling(t *testing.T) {
	r := setup(t)
	seedSKU(t, r, "LIMITED-1", 1)

	const goroutines = 10

	var (
		wg        sync.WaitGroup
		mu        sync.Mutex // guards the counters below
		successes int
		insuffic  int
		others    []error
	)

	wg.Add(goroutines)
	for i := 0; i < goroutines; i++ {
		go func(n int) {
			defer wg.Done()
			// Distinct order_id per goroutine so idempotency doesn't mask a real
			// double-reserve — each is a genuinely independent attempt.
			orderID := "ord-conc-" + itoa(n)
			err := r.Reserve(context.Background(), orderID,
				[]inventory.Line{{SKU: "LIMITED-1", Quantity: 1}}, time.Now().UTC())

			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				successes++
			case errors.Is(err, inventory.ErrInsufficientStock):
				insuffic++
			default:
				others = append(others, err)
			}
		}(i)
	}
	wg.Wait()

	if len(others) > 0 {
		t.Fatalf("unexpected errors (overselling would surface as a CHECK violation here): %v", others)
	}
	if successes != 1 {
		t.Errorf("got %d successes, want exactly 1 (overselling!)", successes)
	}
	if insuffic != goroutines-1 {
		t.Errorf("got %d insufficient-stock failures, want %d", insuffic, goroutines-1)
	}
	// Ground truth: the row must read available=0, reserved=1 — never negative.
	if a, res := availableFor(t, r, "LIMITED-1"); a != 0 || res != 1 {
		t.Errorf("final stock: available=%d reserved=%d, want 0/1", a, res)
	}
}

// itoa is a tiny dependency-free int->string helper for building order ids.
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
