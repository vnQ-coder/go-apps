package order

import (
	"context"
	"errors"
	"testing"
	"time"
)

// fakeRepo is an in-memory Repository for unit tests. Because Repository is an
// interface defined in THIS package, we can satisfy it with a tiny map-backed
// fake — no database, no mocking framework. This is "prefer a real fake over a
// mock" in action: the fake actually behaves like storage, so tests exercise
// real logic, not just call assertions.
type fakeRepo struct {
	orders  map[string]*Order
	failNew bool // simulate a storage failure on Create
}

func newFakeRepo() *fakeRepo { return &fakeRepo{orders: map[string]*Order{}} }

func (f *fakeRepo) Create(_ context.Context, o *Order) error {
	if f.failNew {
		return errors.New("db down")
	}
	cp := *o
	f.orders[o.ID] = &cp
	return nil
}

func (f *fakeRepo) GetByID(_ context.Context, id string) (*Order, error) {
	o, ok := f.orders[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *o
	return &cp, nil
}

func (f *fakeRepo) UpdateStatus(_ context.Context, id string, from, to Status, updatedAt time.Time) error {
	o, ok := f.orders[id]
	if !ok || o.Status != from { // emulate the optimistic guard
		return ErrNotFound
	}
	o.Status = to
	o.UpdatedAt = updatedAt
	return nil
}

func (f *fakeRepo) List(_ context.Context, p ListParams) ([]*Order, error) {
	var out []*Order
	for _, o := range f.orders {
		if p.Status != "" && o.Status != p.Status {
			continue
		}
		cp := *o
		out = append(out, &cp)
	}
	return out, nil
}

func (f *fakeRepo) Count(_ context.Context, status Status) (int, error) {
	n := 0
	for _, o := range f.orders {
		if status == "" || o.Status == status {
			n++
		}
	}
	return n, nil
}

// fixedDeps gives the service deterministic ID + clock so assertions are stable.
func fixedDeps() (func() string, func() time.Time) {
	n := 0
	idgen := func() string { n++; return "ord-fixed" }
	clock := func() time.Time { return testNow }
	return idgen, clock
}

func TestPlaceOrder(t *testing.T) {
	repo := newFakeRepo()
	idgen, clock := fixedDeps()
	svc := NewService(repo, idgen, clock)

	o, err := svc.PlaceOrder(context.Background(), PlaceOrderInput{
		CustomerID: "cust-1",
		Items:      validItems(),
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if o.ID != "ord-fixed" || o.Status != StatusPending || o.TotalCents != 3300 {
		t.Errorf("unexpected order: %+v", o)
	}
	if _, ok := repo.orders["ord-fixed"]; !ok {
		t.Error("order was not persisted")
	}
}

func TestPlaceOrderValidationStopsBeforeDB(t *testing.T) {
	repo := newFakeRepo()
	idgen, clock := fixedDeps()
	svc := NewService(repo, idgen, clock)

	_, err := svc.PlaceOrder(context.Background(), PlaceOrderInput{CustomerID: ""})
	if !errors.Is(err, ErrEmptyCustomer) {
		t.Fatalf("got %v, want ErrEmptyCustomer", err)
	}
	if len(repo.orders) != 0 {
		t.Error("nothing should have been persisted on a validation failure")
	}
}

func TestCancelOrder(t *testing.T) {
	repo := newFakeRepo()
	idgen, clock := fixedDeps()
	svc := NewService(repo, idgen, clock)

	o, _ := svc.PlaceOrder(context.Background(), PlaceOrderInput{CustomerID: "c", Items: validItems()})

	cancelled, err := svc.CancelOrder(context.Background(), o.ID)
	if err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if cancelled.Status != StatusCancelled {
		t.Errorf("status: got %s, want cancelled", cancelled.Status)
	}
}

func TestListOrders(t *testing.T) {
	repo := newFakeRepo()
	idgen, clock := fixedDeps()
	svc := NewService(repo, idgen, clock)
	ctx := context.Background()

	// Seed two orders directly via the repo for determinism.
	for i := 0; i < 2; i++ {
		o, _ := New("ord-"+string(rune('a'+i)), "c", validItems(), testNow)
		_ = repo.Create(ctx, o)
	}

	res, err := svc.ListOrders(ctx, ListParams{Limit: 0}) // 0 -> clamped to default
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if res.Total != 2 || len(res.Orders) != 2 {
		t.Errorf("total=%d len=%d, want 2/2", res.Total, len(res.Orders))
	}
	if res.Limit != 20 {
		t.Errorf("limit not clamped to default: got %d", res.Limit)
	}

	// Filter by a status that nothing has.
	res, _ = svc.ListOrders(ctx, ListParams{Status: StatusPaid})
	if res.Total != 0 || len(res.Orders) != 0 {
		t.Errorf("filtered total=%d len=%d, want 0/0", res.Total, len(res.Orders))
	}
}

func TestCancelNotFound(t *testing.T) {
	svc := NewService(newFakeRepo(), func() string { return "x" }, func() time.Time { return testNow })
	_, err := svc.CancelOrder(context.Background(), "missing")
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("got %v, want ErrNotFound", err)
	}
}
