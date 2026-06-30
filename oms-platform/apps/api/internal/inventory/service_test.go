package inventory

import (
	"context"
	"errors"
	"testing"
	"time"
)

// testNow is a fixed clock so reservation timestamps are deterministic.
var testNow = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

// fakeRepo is an in-memory Repository for unit tests. Because Repository is
// defined in THIS package, we satisfy it with a small map-backed fake — no DB,
// no mocking framework. The fake actually BEHAVES like the real store
// (all-or-nothing, idempotent, restores on release), so the tests exercise the
// service's real orchestration against realistic storage behavior. This is
// "prefer a real fake over a mock": we assert on resulting STATE, not on calls.
//
// Note: the fake is single-threaded by design. The PESSIMISTIC-LOCK concurrency
// guarantee is a property of Postgres row locks, not of the service logic, so it
// is proven in the integration test, not here.
type fakeRepo struct {
	stock        map[string]int    // sku -> available
	reserved     map[string]int    // sku -> reserved
	reservations map[string][]Line // order_id -> held lines (idempotency record)
}

func newFakeRepo(initial map[string]int) *fakeRepo {
	stock := map[string]int{}
	for k, v := range initial {
		stock[k] = v
	}
	return &fakeRepo{
		stock:        stock,
		reserved:     map[string]int{},
		reservations: map[string][]Line{},
	}
}

func (f *fakeRepo) Reserve(_ context.Context, orderID string, lines []Line, _ time.Time) error {
	// Idempotency: already reserved → no-op success.
	if _, ok := f.reservations[orderID]; ok {
		return nil
	}
	// First pass: validate ALL lines before mutating anything, so a failure
	// leaves state untouched (all-or-nothing, mirroring the tx rollback).
	for _, l := range lines {
		avail, ok := f.stock[l.SKU]
		if !ok {
			return ErrSKUNotFound
		}
		if avail < l.Quantity {
			return ErrInsufficientStock
		}
	}
	// Second pass: commit the decrements now that we know they all succeed.
	for _, l := range lines {
		f.stock[l.SKU] -= l.Quantity
		f.reserved[l.SKU] += l.Quantity
	}
	cp := make([]Line, len(lines))
	copy(cp, lines)
	f.reservations[orderID] = cp
	return nil
}

func (f *fakeRepo) List(_ context.Context) ([]Stock, error) {
	var out []Stock
	for sku, avail := range f.stock {
		out = append(out, Stock{SKU: sku, Available: avail, Reserved: f.reserved[sku]})
	}
	return out, nil
}

func (f *fakeRepo) Release(_ context.Context, orderID string) error {
	lines, ok := f.reservations[orderID]
	if !ok {
		return nil // idempotent: nothing to release
	}
	for _, l := range lines {
		f.stock[l.SKU] += l.Quantity
		f.reserved[l.SKU] -= l.Quantity
	}
	delete(f.reservations, orderID)
	return nil
}

func newService(initial map[string]int) (*Service, *fakeRepo) {
	repo := newFakeRepo(initial)
	svc := NewService(repo, func() time.Time { return testNow })
	return svc, repo
}

func TestReserveSuccess(t *testing.T) {
	svc, repo := newService(map[string]int{"BOOK-1": 5, "PEN-1": 10})

	err := svc.Reserve(context.Background(), "ord-1", []Line{
		{SKU: "BOOK-1", Quantity: 2},
		{SKU: "PEN-1", Quantity: 3},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if repo.stock["BOOK-1"] != 3 || repo.reserved["BOOK-1"] != 2 {
		t.Errorf("BOOK-1: got available=%d reserved=%d, want 3/2", repo.stock["BOOK-1"], repo.reserved["BOOK-1"])
	}
	if repo.stock["PEN-1"] != 7 || repo.reserved["PEN-1"] != 3 {
		t.Errorf("PEN-1: got available=%d reserved=%d, want 7/3", repo.stock["PEN-1"], repo.reserved["PEN-1"])
	}
}

func TestReserveInsufficientStockChangesNothing(t *testing.T) {
	// First line fits, second does not. The whole reservation must roll back, so
	// even BOOK-1 (which would have fit) stays untouched — all-or-nothing.
	svc, repo := newService(map[string]int{"BOOK-1": 5, "PEN-1": 1})

	err := svc.Reserve(context.Background(), "ord-1", []Line{
		{SKU: "BOOK-1", Quantity: 2},
		{SKU: "PEN-1", Quantity: 3}, // only 1 available
	})
	if !errors.Is(err, ErrInsufficientStock) {
		t.Fatalf("got %v, want ErrInsufficientStock", err)
	}
	if repo.stock["BOOK-1"] != 5 || repo.reserved["BOOK-1"] != 0 {
		t.Errorf("BOOK-1 changed despite rollback: available=%d reserved=%d", repo.stock["BOOK-1"], repo.reserved["BOOK-1"])
	}
	if repo.stock["PEN-1"] != 1 {
		t.Errorf("PEN-1 changed despite rollback: available=%d", repo.stock["PEN-1"])
	}
	if _, ok := repo.reservations["ord-1"]; ok {
		t.Error("a reservation row was recorded for a failed reserve")
	}
}

func TestReserveUnknownSKU(t *testing.T) {
	svc, _ := newService(map[string]int{"BOOK-1": 5})
	err := svc.Reserve(context.Background(), "ord-1", []Line{{SKU: "GHOST", Quantity: 1}})
	if !errors.Is(err, ErrSKUNotFound) {
		t.Fatalf("got %v, want ErrSKUNotFound", err)
	}
}

func TestReserveInvalidQuantity(t *testing.T) {
	svc, repo := newService(map[string]int{"BOOK-1": 5})
	err := svc.Reserve(context.Background(), "ord-1", []Line{{SKU: "BOOK-1", Quantity: 0}})
	if !errors.Is(err, ErrInvalidQuantity) {
		t.Fatalf("got %v, want ErrInvalidQuantity", err)
	}
	// Validation must happen before touching the repo: stock untouched.
	if repo.stock["BOOK-1"] != 5 {
		t.Errorf("stock changed on an invalid request: %d", repo.stock["BOOK-1"])
	}
}

func TestReserveEmptyLines(t *testing.T) {
	svc, _ := newService(map[string]int{"BOOK-1": 5})
	err := svc.Reserve(context.Background(), "ord-1", nil)
	if !errors.Is(err, ErrInvalidQuantity) {
		t.Fatalf("got %v, want ErrInvalidQuantity for empty request", err)
	}
}

func TestReserveIdempotent(t *testing.T) {
	svc, repo := newService(map[string]int{"BOOK-1": 5})
	lines := []Line{{SKU: "BOOK-1", Quantity: 2}}

	if err := svc.Reserve(context.Background(), "ord-1", lines); err != nil {
		t.Fatalf("first reserve: %v", err)
	}
	// Re-reserving the SAME order_id must be a no-op success — stock unchanged
	// from the single reservation, NOT decremented a second time.
	if err := svc.Reserve(context.Background(), "ord-1", lines); err != nil {
		t.Fatalf("second reserve (idempotent): %v", err)
	}
	if repo.stock["BOOK-1"] != 3 {
		t.Errorf("idempotent re-reserve double-decremented: available=%d, want 3", repo.stock["BOOK-1"])
	}
}

func TestReleaseRestoresStock(t *testing.T) {
	svc, repo := newService(map[string]int{"BOOK-1": 5})

	if err := svc.Reserve(context.Background(), "ord-1", []Line{{SKU: "BOOK-1", Quantity: 2}}); err != nil {
		t.Fatalf("reserve: %v", err)
	}
	if err := svc.Release(context.Background(), "ord-1"); err != nil {
		t.Fatalf("release: %v", err)
	}
	if repo.stock["BOOK-1"] != 5 || repo.reserved["BOOK-1"] != 0 {
		t.Errorf("release did not restore: available=%d reserved=%d, want 5/0", repo.stock["BOOK-1"], repo.reserved["BOOK-1"])
	}
}

func TestReleaseIdempotent(t *testing.T) {
	svc, repo := newService(map[string]int{"BOOK-1": 5})
	// Releasing an order that was never reserved is a no-op success.
	if err := svc.Release(context.Background(), "never-reserved"); err != nil {
		t.Fatalf("release of unknown order should be nil, got %v", err)
	}
	if repo.stock["BOOK-1"] != 5 {
		t.Errorf("no-op release changed stock: %d", repo.stock["BOOK-1"])
	}
}
