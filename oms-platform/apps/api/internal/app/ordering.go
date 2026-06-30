// Package app is the ORCHESTRATION layer: it coordinates multiple domain
// modules (order, inventory, notification) to fulfill a complete use case. The
// individual modules stay independent and unaware of each other; app is the one
// place that knows the workflow ("place an order means: create it, reserve
// stock, send a confirmation"). This keeps the modules decoupled while still
// letting us compose them — the core benefit of the modular monolith.
//
// PlaceOrder here is a small SAGA: a sequence of steps where, if a later step
// fails, we run COMPENSATING actions to undo earlier ones (mark the order
// failed if stock can't be reserved). True distributed sagas are more involved;
// this teaches the shape.
package app

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/muhammadjamil/oms/internal/inventory"
	"github.com/muhammadjamil/oms/internal/notification"
	"github.com/muhammadjamil/oms/internal/order"
)

// Each dependency is a NARROW interface declared here at the consumer, so app
// depends on behavior, not concrete types — and tests can fake each one.

type orderService interface {
	PlaceOrder(ctx context.Context, in order.PlaceOrderInput) (*order.Order, error)
	GetOrder(ctx context.Context, id string) (*order.Order, error)
	CancelOrder(ctx context.Context, id string) (*order.Order, error)
	FailOrder(ctx context.Context, id string) (*order.Order, error)
	ListOrders(ctx context.Context, p order.ListParams) (order.ListResult, error)
}

type inventoryService interface {
	Reserve(ctx context.Context, orderID string, lines []inventory.Line) error
	Release(ctx context.Context, orderID string) error
}

type notifier interface {
	Enqueue(ctx context.Context, n notification.Notification) error
}

// Ordering orchestrates the order lifecycle across modules. It satisfies the
// httpapi.OrderService interface, so the HTTP layer talks only to this.
type Ordering struct {
	orders    orderService
	inventory inventoryService
	notifier  notifier
	logger    *slog.Logger
	idgen     func() string
	now       func() time.Time
}

func NewOrdering(o orderService, inv inventoryService, n notifier, logger *slog.Logger, idgen func() string, now func() time.Time) *Ordering {
	return &Ordering{orders: o, inventory: inv, notifier: n, logger: logger, idgen: idgen, now: now}
}

// PlaceOrder runs the saga: create order -> reserve stock -> enqueue
// confirmation. If reservation fails, compensate by failing the order so we
// never leave a paid-for-but-unstocked order, nor a stuck pending one.
func (a *Ordering) PlaceOrder(ctx context.Context, in order.PlaceOrderInput) (*order.Order, error) {
	o, err := a.orders.PlaceOrder(ctx, in)
	if err != nil {
		return nil, err // domain validation failed; nothing to compensate
	}

	if err := a.inventory.Reserve(ctx, o.ID, toLines(o.Items)); err != nil {
		// COMPENSATE: undo the order creation by marking it failed.
		if _, ferr := a.orders.FailOrder(ctx, o.ID); ferr != nil {
			a.logger.Error("compensation failed: order left pending after reserve failure",
				"order_id", o.ID, "reserve_err", err, "fail_err", ferr)
		}
		return nil, err // bubble up the real cause (e.g. ErrInsufficientStock)
	}

	// Best-effort notification: enqueue to the outbox. Even if this fails we do
	// NOT roll back a successful order — the outbox is at-least-once and a
	// missed enqueue is logged, not fatal to the customer's order.
	if err := a.enqueueConfirmation(ctx, o); err != nil {
		a.logger.Warn("failed to enqueue order confirmation", "order_id", o.ID, "err", err)
	}

	return o, nil
}

// CancelOrder cancels the order and releases its reserved stock. Release is
// idempotent, so calling it for an order that never reserved is harmless.
func (a *Ordering) CancelOrder(ctx context.Context, id string) (*order.Order, error) {
	o, err := a.orders.CancelOrder(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := a.inventory.Release(ctx, id); err != nil {
		a.logger.Error("order cancelled but stock release failed", "order_id", id, "err", err)
	}
	return o, nil
}

// GetOrder simply delegates — no orchestration needed for a read.
func (a *Ordering) GetOrder(ctx context.Context, id string) (*order.Order, error) {
	return a.orders.GetOrder(ctx, id)
}

// ListOrders delegates to the order service — a pure read, no cross-module work.
func (a *Ordering) ListOrders(ctx context.Context, p order.ListParams) (order.ListResult, error) {
	return a.orders.ListOrders(ctx, p)
}

func (a *Ordering) enqueueConfirmation(ctx context.Context, o *order.Order) error {
	payload, err := json.Marshal(map[string]any{"order_id": o.ID, "total_cents": o.TotalCents})
	if err != nil {
		return err
	}
	now := a.now()
	return a.notifier.Enqueue(ctx, notification.Notification{
		ID:        a.idgen(),
		Kind:      notification.KindOrderConfirmation,
		Recipient: o.CustomerID, // a real system resolves customer -> email
		Payload:   payload,
		Status:    notification.StatusPending,
		CreatedAt: now,
		UpdatedAt: now,
	})
}

// toLines maps order items to inventory reservation lines. Keeping this mapping
// in app (not in either module) preserves their independence.
func toLines(items []order.Item) []inventory.Line {
	lines := make([]inventory.Line, len(items))
	for i, it := range items {
		lines[i] = inventory.Line{SKU: it.SKU, Quantity: it.Quantity}
	}
	return lines
}
