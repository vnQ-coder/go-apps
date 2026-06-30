//go:build integration

// This file only compiles/runs under `go test -tags=integration`, keeping the
// default `go test ./...` fast and dependency-free while integration tests run
// in a stage that has Postgres available. The build tag (with the required blank
// line after it) is how Go does conditional compilation.
package postgresrepo

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/muhammadjamil/oms/internal/payment"
	pg "github.com/muhammadjamil/oms/internal/platform/postgres"
	"github.com/muhammadjamil/oms/migrations"
)

func testDSN() string {
	if v := os.Getenv("TEST_DATABASE_URL"); v != "" {
		return v
	}
	// Default points at the already-running shared Postgres (host :5433),
	// using our dedicated `oms` database.
	return "postgres://copilot:copilot@localhost:5433/oms?sslmode=disable"
}

// setup connects, migrates, and returns a clean Repo. t.Cleanup truncates our
// tables and closes the pool after each test so tests don't leak state.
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
	// Truncate every table this repo touches. CASCADE keeps it simple if FKs are
	// added later; order doesn't matter for these independent tables.
	if _, err := pool.Exec(ctx,
		"TRUNCATE payments, idempotency_keys, processed_webhook_events"); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	t.Cleanup(pool.Close)
	return New(pool)
}

// TestIdempotentCreate is the real-DB proof of the idempotency guarantee:
// inserting the same key twice produces exactly ONE payment row, and the second
// insert surfaces ErrIdempotencyKeyExists so the service can recover the winner.
func TestIdempotentCreate(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	now := time.Now().UTC()

	p1, err := payment.New("pay-1", "ord-1", 1500, now)
	if err != nil {
		t.Fatalf("build payment: %v", err)
	}
	if err := r.CreateWithIdempotencyKey(ctx, p1, "key-1"); err != nil {
		t.Fatalf("first create: %v", err)
	}

	// Second attempt with the SAME key (different payment id) must be rejected
	// with the race sentinel — the unique PK on idempotency_keys enforces it.
	p2, _ := payment.New("pay-2", "ord-1", 1500, now)
	err = r.CreateWithIdempotencyKey(ctx, p2, "key-1")
	if !errors.Is(err, payment.ErrIdempotencyKeyExists) {
		t.Fatalf("second create: got %v, want ErrIdempotencyKeyExists", err)
	}

	// Exactly one payment row should exist (the second insert's payment must
	// have been rolled back inside the transaction).
	var count int
	if err := r.pool.QueryRow(ctx, "SELECT count(*) FROM payments").Scan(&count); err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != 1 {
		t.Errorf("payments rows: got %d, want 1", count)
	}

	// And the key resolves to the FIRST payment.
	got, err := r.GetPaymentByIdempotencyKey(ctx, "key-1")
	if err != nil {
		t.Fatalf("lookup by key: %v", err)
	}
	if got.ID != "pay-1" {
		t.Errorf("key resolved to %s, want pay-1", got.ID)
	}
}
