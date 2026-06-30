// Package payment is the DOMAIN for charging money: the core concepts and rules
// for a payment, with zero knowledge of HTTP, SQL, or the external provider's
// SDK. Like package order, it depends on nothing in our system; handlers,
// repositories, and the gateway all depend on IT. Keeping the domain
// dependency-free is what lets us unit-test the business logic with no database
// and no network.
//
// Payment is intentionally independent of package order: it references the order
// only by ID string. That loose coupling means the two domains can evolve (and
// be built by separate people) without dragging each other along.
package payment

import (
	"errors"
	"time"
)

// Status is the lifecycle state of a payment.
//
// As in package order, we model it as a string-typed enum (a custom type over
// string) rather than iota ints. The value is persisted to Postgres and may be
// echoed in webhooks/JSON, so a stable human-readable token ("succeeded") is far
// safer than an integer whose meaning shifts if someone reorders consts.
type Status string

const (
	// StatusPending: payment row created, gateway call not yet resolved. This is
	// the state we persist BEFORE talking to the provider, so that even if we
	// crash mid-charge there is a durable record we can reconcile later.
	StatusPending Status = "pending"
	// StatusSucceeded: the provider confirmed the charge captured.
	StatusSucceeded Status = "succeeded"
	// StatusFailed: the charge permanently failed (or exhausted retries).
	StatusFailed Status = "failed"
)

// Domain sentinel errors. Exported so callers can react to a specific failure
// via errors.Is, instead of fragile string matching.
var (
	// ErrInvalidAmount: amount is negative. Zero is allowed (some flows
	// authorize $0), but negative money is never valid.
	ErrInvalidAmount = errors.New("payment amount must be non-negative")
	// ErrEmptyOrderID: a payment must be tied to an order.
	ErrEmptyOrderID = errors.New("payment requires an order id")
)

// Payment is the aggregate root for a charge. All state changes go through its
// methods so invariants live in one place rather than being mutated raw by
// handlers or repos.
type Payment struct {
	ID          string    `json:"id"`
	OrderID     string    `json:"order_id"`
	AmountCents int64     `json:"amount_cents"`
	Status      Status    `json:"status"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// New constructs a valid pending Payment or returns an error. Like order.New,
// id and now are INJECTED rather than generated inside, which keeps the function
// pure and trivially testable: the caller owns ID generation and the clock.
func New(id, orderID string, amountCents int64, now time.Time) (*Payment, error) {
	if orderID == "" {
		return nil, ErrEmptyOrderID
	}
	if amountCents < 0 {
		return nil, ErrInvalidAmount
	}
	return &Payment{
		ID:          id,
		OrderID:     orderID,
		AmountCents: amountCents,
		// Always born pending: the actual provider result flips it later. This
		// is the durable "we intend to charge" record.
		Status:    StatusPending,
		CreatedAt: now,
		UpdatedAt: now,
	}, nil
}

// markSucceeded / markFailed are tiny mutators (pointer receiver, they change
// the struct) that also bump UpdatedAt. Centralizing the timestamp update here
// means no caller can forget it.
func (p *Payment) markSucceeded(now time.Time) {
	p.Status = StatusSucceeded
	p.UpdatedAt = now
}

func (p *Payment) markFailed(now time.Time) {
	p.Status = StatusFailed
	p.UpdatedAt = now
}
