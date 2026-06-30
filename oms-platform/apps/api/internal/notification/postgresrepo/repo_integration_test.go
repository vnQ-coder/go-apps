//go:build integration

// Only compiles under `go test -tags=integration`, keeping the default unit
// suite fast and DB-free. Mirrors order/postgresrepo's integration setup.
package postgresrepo

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/muhammadjamil/oms/internal/notification"
	pg "github.com/muhammadjamil/oms/internal/platform/postgres"
	"github.com/muhammadjamil/oms/migrations"
)

func testDSN() string {
	if v := os.Getenv("TEST_DATABASE_URL"); v != "" {
		return v
	}
	return "postgres://copilot:copilot@localhost:5433/oms?sslmode=disable"
}

// setup connects, migrates, truncates the outbox, and returns a clean Repo.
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
	if _, err := pool.Exec(ctx, "TRUNCATE notification_outbox"); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	t.Cleanup(pool.Close)
	return New(pool)
}

func mkNotification(id string) notification.Notification {
	now := time.Now().UTC()
	return notification.Notification{
		ID:        id,
		Kind:      notification.KindOrderConfirmation,
		Recipient: "user@example.com",
		Payload:   json.RawMessage(`{"order_id":"` + id + `"}`),
		Status:    notification.StatusPending,
		CreatedAt: now,
		UpdatedAt: now,
	}
}

// TestEnqueueFetchMarkSent exercises the happy path round-trip: enqueue ->
// FetchPending claims it (status flips off 'pending') -> MarkSent.
func TestEnqueueFetchMarkSent(t *testing.T) {
	r := setup(t)
	ctx := context.Background()

	if err := r.Enqueue(ctx, mkNotification("n-1")); err != nil {
		t.Fatalf("enqueue: %v", err)
	}

	claimed, err := r.FetchPending(ctx, 10)
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if len(claimed) != 1 || claimed[0].ID != "n-1" {
		t.Fatalf("claimed = %+v, want exactly n-1", claimed)
	}
	// FetchPending flips the row to 'processing', so it is no longer pending.
	if got := claimed[0].Status; got != notification.Status("processing") {
		t.Errorf("claimed status = %s, want processing", got)
	}

	// A second fetch must NOT return it again (it's no longer pending).
	again, err := r.FetchPending(ctx, 10)
	if err != nil {
		t.Fatalf("second fetch: %v", err)
	}
	if len(again) != 0 {
		t.Errorf("second fetch returned %d rows, want 0 (already claimed)", len(again))
	}

	if err := r.MarkSent(ctx, "n-1"); err != nil {
		t.Fatalf("mark sent: %v", err)
	}

	var status string
	if err := r.pool.QueryRow(ctx,
		"SELECT status FROM notification_outbox WHERE id=$1", "n-1").Scan(&status); err != nil {
		t.Fatalf("read back: %v", err)
	}
	if status != string(notification.StatusSent) {
		t.Errorf("final status = %s, want sent", status)
	}
}

// TestMarkFailedAndNotFound covers the failure terminal and the ErrNotFound path.
func TestMarkFailedAndNotFound(t *testing.T) {
	r := setup(t)
	ctx := context.Background()

	if err := r.Enqueue(ctx, mkNotification("n-2")); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	if err := r.MarkFailed(ctx, "n-2", 3); err != nil {
		t.Fatalf("mark failed: %v", err)
	}

	// Marking a non-existent row reports ErrNotFound.
	if err := r.MarkSent(ctx, "ghost"); !errors.Is(err, notification.ErrNotFound) {
		t.Errorf("mark sent ghost: got %v, want ErrNotFound", err)
	}
}

// TestSkipLockedNoDoubleClaim proves the work-queue guarantee: two concurrent
// FetchPending calls split the rows DISJOINTLY — no row is handed to both. This
// is the FOR UPDATE SKIP LOCKED behaviour that makes multiple dispatchers safe.
func TestSkipLockedNoDoubleClaim(t *testing.T) {
	r := setup(t)
	ctx := context.Background()

	const total = 20
	for i := 0; i < total; i++ {
		if err := r.Enqueue(ctx, mkNotification("c-"+itoa(i))); err != nil {
			t.Fatalf("enqueue: %v", err)
		}
	}

	// Two goroutines fetch concurrently, each asking for the full set. With SKIP
	// LOCKED they must partition the rows, never overlap.
	var wg sync.WaitGroup
	results := make([][]notification.Notification, 2)
	for g := 0; g < 2; g++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			got, err := r.FetchPending(ctx, total)
			if err != nil {
				t.Errorf("fetch g%d: %v", idx, err)
				return
			}
			results[idx] = got
		}(g)
	}
	wg.Wait()

	seen := map[string]int{}
	for _, batch := range results {
		for _, n := range batch {
			seen[n.ID]++
		}
	}
	for id, c := range seen {
		if c != 1 {
			t.Errorf("row %s claimed %d times, want exactly 1 (double-claim!)", id, c)
		}
	}
	if len(seen) != total {
		t.Errorf("claimed %d distinct rows total, want %d", len(seen), total)
	}
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var b []byte
	for i > 0 {
		b = append([]byte{byte('0' + i%10)}, b...)
		i /= 10
	}
	return string(b)
}
