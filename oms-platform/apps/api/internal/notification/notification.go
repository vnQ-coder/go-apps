// Package notification is the domain for reliable async notifications built on
// the OUTBOX pattern plus a concurrent worker pool.
//
// Layering mirrors the order package:
//   - notification.go : pure domain types + sentinel errors (NO pgx, NO sql)
//   - sender.go        : the Sender abstraction (email/SMS) + a test stub
//   - dispatcher.go    : the concurrent engine (poll outbox -> worker pool -> Sender)
//   - postgresrepo/    : the Store implementation backed by pgxpool
//
// Keeping this file pgx-free is deliberate: the domain must not depend on a
// specific database driver. The high-level policy owns the types; the low-level
// detail (postgresrepo) conforms to interfaces declared next to their consumer.
package notification

import (
	"encoding/json"
	"errors"
	"time"
)

// Kind is a string-typed enum for the category of notification.
//
// WHY a custom string type instead of a bare string? It documents intent in
// signatures (func(...Kind) reads better than func(...string)), and it lets us
// attach methods and constrain values to the named constants below. This is the
// idiomatic Go "enum": a defined type + a set of typed constants. Unlike a Go
// `iota` int enum, a STRING enum survives a round-trip through JSONB/columns
// human-readably, which matters for an auditable outbox you might eyeball in SQL.
type Kind string

const (
	KindOrderConfirmation Kind = "order_confirmation"
	KindOrderCancelled    Kind = "order_cancelled"
	KindPaymentReceipt    Kind = "payment_receipt"
)

// Status is the lifecycle state of an outbox row. It is also a string enum so
// the value in the `status` column is self-describing.
//
// Lifecycle: pending --(claimed by dispatcher)--> processing --(delivered)--> sent
//
//	\--(attempts exhausted / permanent error)--> failed
//
// We expose pending/sent/failed as the domain-meaningful states. "processing"
// is a transient claim marker owned by the repo (FOR UPDATE SKIP LOCKED), so it
// lives as a constant near the repo rather than the domain surface.
type Status string

const (
	StatusPending Status = "pending"
	StatusSent    Status = "sent"
	StatusFailed  Status = "failed"
)

// Notification is one outbox event: who to notify, what kind, and the payload
// the Sender will render into an actual email/SMS body. It is the unit the
// dispatcher pushes through the worker pool.
//
// Payload is json.RawMessage (raw, already-encoded JSON bytes). WHY not a
// map[string]any? RawMessage means the dispatcher just shuttles opaque bytes
// from the DB to the Sender without re-parsing/re-encoding on every hop — the
// Sender decides how to interpret them per Kind. It also maps cleanly to JSONB.
type Notification struct {
	ID        string
	Kind      Kind
	Recipient string
	Payload   json.RawMessage
	Status    Status
	Attempts  int
	CreatedAt time.Time
	UpdatedAt time.Time
}

// OutboxEvent is a convenience alias so producer-side code can speak in terms of
// "the event I want to enqueue" while the dispatcher/store speak in terms of
// "the Notification row". Same underlying type — an alias adds vocabulary
// without a conversion cost.
type OutboxEvent = Notification

// Sentinel errors. Callers compare with errors.Is, never by string, so wrapping
// (fmt.Errorf("...: %w", err)) preserves identity across layers.
var (
	// ErrNotFound is the domain "no such outbox row".
	ErrNotFound = errors.New("notification not found")

	// ErrInvalidKind / ErrEmptyRecipient guard Enqueue inputs so we never write
	// a garbage row that the dispatcher would just keep failing to deliver.
	ErrInvalidKind    = errors.New("invalid notification kind")
	ErrEmptyRecipient = errors.New("notification recipient is empty")
	ErrEmptyPayload   = errors.New("notification payload is empty")
)

// Valid reports whether k is one of the known kinds. Used by Enqueue validation.
func (k Kind) Valid() bool {
	switch k {
	case KindOrderConfirmation, KindOrderCancelled, KindPaymentReceipt:
		return true
	default:
		return false
	}
}

// Validate enforces the minimum invariants of an outbox event at the point of
// enqueue. Validating at the edge (before the row is written) means the
// dispatcher can assume every row it pulls is structurally sane.
func (n Notification) Validate() error {
	if !n.Kind.Valid() {
		return ErrInvalidKind
	}
	if n.Recipient == "" {
		return ErrEmptyRecipient
	}
	if len(n.Payload) == 0 {
		return ErrEmptyPayload
	}
	return nil
}
