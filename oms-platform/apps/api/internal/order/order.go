// Package order is the DOMAIN: the core business concepts and rules, with no
// knowledge of HTTP, SQL, or JSON. This is the heart of the system. Everything
// else (handlers, repositories) depends on this package; it depends on nothing.
// Keeping the domain dependency-free is the single most important architectural
// decision for long-term maintainability.
package order

import (
	"errors"
	"fmt"
	"time"
)

// Status is the lifecycle state of an order.
//
// We model it as a string-typed enum (a custom type over string), NOT iota
// ints. Why? These values are persisted to Postgres and serialized to JSON, so
// a stable human-readable token ("paid") is far safer than an integer whose
// meaning shifts if someone reorders the consts. (iota is great for in-memory,
// non-persisted enums where the numeric value never leaves the process.)
type Status string

const (
	StatusPending   Status = "pending"   // created, awaiting payment
	StatusPaid      Status = "paid"      // payment captured
	StatusFulfilled Status = "fulfilled" // shipped/delivered
	StatusCancelled Status = "cancelled" // cancelled before fulfillment
	StatusFailed    Status = "failed"    // payment or processing failed
)

// validTransitions encodes the state machine: from a state, which next states
// are legal. Centralizing this means business rules live in ONE place instead
// of being scattered as ad-hoc `if` checks across handlers.
var validTransitions = map[Status][]Status{
	StatusPending:   {StatusPaid, StatusCancelled, StatusFailed},
	StatusPaid:      {StatusFulfilled, StatusCancelled},
	StatusFulfilled: {}, // terminal
	StatusCancelled: {}, // terminal
	StatusFailed:    {}, // terminal
}

// CanTransitionTo reports whether moving from s to next is allowed.
func (s Status) CanTransitionTo(next Status) bool {
	for _, allowed := range validTransitions[s] {
		if allowed == next {
			return true
		}
	}
	return false
}

// Domain errors. Exported sentinel errors let callers (services, handlers)
// react to specific failures via errors.Is, rather than string-matching.
var (
	ErrNoItems           = errors.New("order must contain at least one item")
	ErrEmptyCustomer     = errors.New("order requires a customer id")
	ErrInvalidQuantity   = errors.New("item quantity must be positive")
	ErrInvalidPrice      = errors.New("item unit price must be positive")
	ErrInvalidTransition = errors.New("invalid status transition")

	// ErrConflict signals an optimistic-concurrency conflict: the row exists but
	// was modified between read and write. Distinct from ErrNotFound (row absent)
	// so the HTTP layer returns 409 rather than a misleading 404. UpdateStatus
	// returns this once M3.7 lands; the HTTP mapping already handles it.
	ErrConflict = errors.New("order modified concurrently")
)

// Item is a single line in an order. UnitPriceCents is money in integer CENTS,
// never a float. Floating-point money silently loses precision (0.1+0.2 != 0.3)
// and will eventually produce off-by-a-penny bugs in totals. Rule: store money
// as the smallest integer unit.
type Item struct {
	SKU            string `json:"sku"`
	Quantity       int    `json:"quantity"`
	UnitPriceCents int64  `json:"unit_price_cents"`
}

// LineTotalCents is the cost of this line. A method on the value (not a pointer)
// because it only reads and the struct is tiny — value semantics are fine here.
func (i Item) LineTotalCents() int64 {
	return int64(i.Quantity) * i.UnitPriceCents
}

// Order is the aggregate root: the consistency boundary for an order. All
// invariants (valid items, total matches lines, legal transitions) are enforced
// through this type's methods, never by reaching in and mutating fields raw.
type Order struct {
	ID         string    `json:"id"`
	CustomerID string    `json:"customer_id"`
	Items      []Item    `json:"items"`
	Status     Status    `json:"status"`
	TotalCents int64     `json:"total_cents"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// New constructs a valid Order or returns an error. It is the ONLY blessed way
// to create one, so an Order in the system is valid by construction. id and now
// are injected (not generated inside) to keep this function pure and testable —
// the caller owns ID generation and the clock.
func New(id, customerID string, items []Item, now time.Time) (*Order, error) {
	if customerID == "" {
		return nil, ErrEmptyCustomer
	}
	if len(items) == 0 {
		return nil, ErrNoItems
	}
	var total int64
	for idx, it := range items {
		if it.Quantity <= 0 {
			return nil, fmt.Errorf("item %d (%s): %w", idx, it.SKU, ErrInvalidQuantity)
		}
		if it.UnitPriceCents <= 0 {
			return nil, fmt.Errorf("item %d (%s): %w", idx, it.SKU, ErrInvalidPrice)
		}
		total += it.LineTotalCents()
	}

	return &Order{
		ID:         id,
		CustomerID: customerID,
		Items:      items,
		Status:     StatusPending,
		TotalCents: total,
		CreatedAt:  now,
		UpdatedAt:  now,
	}, nil
}

// TransitionTo moves the order to next if the state machine permits it, updating
// the timestamp. Pointer receiver because it MUTATES the order. Returns a
// wrapped ErrInvalidTransition so callers can both log detail and match via
// errors.Is(err, ErrInvalidTransition).
func (o *Order) TransitionTo(next Status, now time.Time) error {
	if !o.Status.CanTransitionTo(next) {
		return fmt.Errorf("%s -> %s: %w", o.Status, next, ErrInvalidTransition)
	}
	o.Status = next
	o.UpdatedAt = now
	return nil
}
