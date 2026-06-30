//go:build integration

// This file only compiles/runs under `go test -tags=integration`. That keeps
// the default `go test ./...` fast and dependency-free (CI unit stage), while
// integration tests run in a stage that has Postgres available. The build tag
// above (with the required blank line after it) is how Go does conditional
// compilation.
package postgresrepo

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/muhammadjamil/oms/internal/order"
	pg "github.com/muhammadjamil/oms/internal/platform/postgres"
	"github.com/muhammadjamil/oms/migrations"
)

func testDSN() string {
	if v := os.Getenv("TEST_DATABASE_URL"); v != "" {
		return v
	}
	// Default points at the already-running shared Postgres (container
	// copilot-postgres on host :5433), using our dedicated `oms` database.
	return "postgres://copilot:copilot@localhost:5433/oms?sslmode=disable"
}

// setup connects, migrates, and returns a clean Repo. It uses t.Cleanup to
// truncate the table and close the pool after each test, so tests don't leak
// state into each other.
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
	if _, err := pool.Exec(ctx, "TRUNCATE orders"); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	t.Cleanup(pool.Close)
	return New(pool)
}

func makeOrder(t *testing.T, id string) *order.Order {
	t.Helper()
	o, err := order.New(id, "cust-1", []order.Item{
		{SKU: "BOOK-1", Quantity: 2, UnitPriceCents: 1500},
	}, time.Now().UTC())
	if err != nil {
		t.Fatalf("build order: %v", err)
	}
	return o
}

func TestCreateAndGet(t *testing.T) {
	r := setup(t)
	ctx := context.Background()

	want := makeOrder(t, "ord-1")
	if err := r.Create(ctx, want); err != nil {
		t.Fatalf("create: %v", err)
	}

	got, err := r.GetByID(ctx, "ord-1")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.ID != want.ID || got.TotalCents != 3000 || got.Status != order.StatusPending {
		t.Errorf("round-trip mismatch: %+v", got)
	}
	if len(got.Items) != 1 || got.Items[0].SKU != "BOOK-1" {
		t.Errorf("items not preserved: %+v", got.Items)
	}
}

func TestGetNotFound(t *testing.T) {
	r := setup(t)
	_, err := r.GetByID(context.Background(), "missing")
	if !errors.Is(err, order.ErrNotFound) {
		t.Errorf("got %v, want ErrNotFound", err)
	}
}

func TestListAndCount(t *testing.T) {
	r := setup(t)
	ctx := context.Background()

	for _, id := range []string{"ord-a", "ord-b", "ord-c"} {
		if err := r.Create(ctx, makeOrder(t, id)); err != nil {
			t.Fatalf("create %s: %v", id, err)
		}
	}

	// Page of 2 from a pool of 3.
	page, err := r.List(ctx, order.ListParams{Limit: 2, Offset: 0})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(page) != 2 {
		t.Errorf("page size: got %d, want 2", len(page))
	}

	total, err := r.Count(ctx, "")
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	if total != 3 {
		t.Errorf("count: got %d, want 3", total)
	}

	// Status filter: all are pending, so cancelled count is 0.
	cancelled, _ := r.Count(ctx, order.StatusCancelled)
	if cancelled != 0 {
		t.Errorf("cancelled count: got %d, want 0", cancelled)
	}
}

// TestUpdateStatusOptimistic proves the optimistic guard: a second update using
// a stale expectedFrom is rejected, which is how we detect concurrent writes.
func TestUpdateStatusOptimistic(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	o := makeOrder(t, "ord-2")
	if err := r.Create(ctx, o); err != nil {
		t.Fatalf("create: %v", err)
	}

	// First transition pending -> paid succeeds.
	if err := r.UpdateStatus(ctx, "ord-2", order.StatusPending, order.StatusPaid, time.Now().UTC()); err != nil {
		t.Fatalf("first update: %v", err)
	}
	// A second writer who still thinks it's pending must be rejected.
	err := r.UpdateStatus(ctx, "ord-2", order.StatusPending, order.StatusCancelled, time.Now().UTC())
	if !errors.Is(err, order.ErrNotFound) {
		t.Errorf("stale update: got %v, want ErrNotFound (conflict)", err)
	}
}
