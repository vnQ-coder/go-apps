package app

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/muhammadjamil/oms/internal/inventory"
	"github.com/muhammadjamil/oms/internal/notification"
	"github.com/muhammadjamil/oms/internal/order"
)

// Fakes for the three collaborators. They record what was called so we can
// assert the SAGA ran the right steps and the right compensation.

type fakeOrders struct {
	placed   *order.Order
	failed   bool
	placeErr error
}

func (f *fakeOrders) PlaceOrder(_ context.Context, in order.PlaceOrderInput) (*order.Order, error) {
	if f.placeErr != nil {
		return nil, f.placeErr
	}
	f.placed = &order.Order{ID: "ord-1", CustomerID: in.CustomerID, Items: in.Items, Status: order.StatusPending}
	return f.placed, nil
}
func (f *fakeOrders) GetOrder(context.Context, string) (*order.Order, error) {
	return f.placed, nil
}
func (f *fakeOrders) CancelOrder(context.Context, string) (*order.Order, error) {
	return f.placed, nil
}
func (f *fakeOrders) FailOrder(context.Context, string) (*order.Order, error) {
	f.failed = true
	return f.placed, nil
}
func (f *fakeOrders) ListOrders(context.Context, order.ListParams) (order.ListResult, error) {
	return order.ListResult{}, nil
}

type fakeInventory struct {
	reserveErr error
	reserved   bool
	released   bool
}

func (f *fakeInventory) Reserve(context.Context, string, []inventory.Line) error {
	if f.reserveErr != nil {
		return f.reserveErr
	}
	f.reserved = true
	return nil
}
func (f *fakeInventory) Release(context.Context, string) error { f.released = true; return nil }

type fakeNotifier struct{ enqueued int }

func (f *fakeNotifier) Enqueue(context.Context, notification.Notification) error {
	f.enqueued++
	return nil
}

func newOrdering(o *fakeOrders, inv *fakeInventory, n *fakeNotifier) *Ordering {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return NewOrdering(o, inv, n, logger, func() string { return "n-1" }, func() time.Time { return time.Unix(0, 0).UTC() })
}

func TestPlaceOrderHappyPath(t *testing.T) {
	o, inv, n := &fakeOrders{}, &fakeInventory{}, &fakeNotifier{}
	got, err := newOrdering(o, inv, n).PlaceOrder(context.Background(), order.PlaceOrderInput{
		CustomerID: "c", Items: []order.Item{{SKU: "BOOK-1", Quantity: 1, UnitPriceCents: 100}},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.ID != "ord-1" || !inv.reserved || n.enqueued != 1 {
		t.Errorf("saga steps missed: reserved=%v enqueued=%d", inv.reserved, n.enqueued)
	}
	if o.failed {
		t.Error("order should NOT have been failed on the happy path")
	}
}

// The key test: if reservation fails, the order is COMPENSATED (failed) and the
// real cause bubbles up. No notification should be enqueued.
func TestPlaceOrderCompensatesOnReserveFailure(t *testing.T) {
	o := &fakeOrders{}
	inv := &fakeInventory{reserveErr: inventory.ErrInsufficientStock}
	n := &fakeNotifier{}

	_, err := newOrdering(o, inv, n).PlaceOrder(context.Background(), order.PlaceOrderInput{
		CustomerID: "c", Items: []order.Item{{SKU: "X", Quantity: 1, UnitPriceCents: 100}},
	})
	if !errors.Is(err, inventory.ErrInsufficientStock) {
		t.Fatalf("got %v, want ErrInsufficientStock", err)
	}
	if !o.failed {
		t.Error("expected compensation: order should be marked failed")
	}
	if n.enqueued != 0 {
		t.Error("no confirmation should be enqueued when reservation failed")
	}
}

func TestCancelReleasesStock(t *testing.T) {
	o, inv, n := &fakeOrders{}, &fakeInventory{}, &fakeNotifier{}
	_, err := newOrdering(o, inv, n).CancelOrder(context.Background(), "ord-1")
	if err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if !inv.released {
		t.Error("cancel should release reserved stock")
	}
}
