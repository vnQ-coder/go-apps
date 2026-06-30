package inventory

import (
	"context"
	"fmt"
	"sort"
	"time"
)

// Repository is the storage contract the Service depends on. As with package
// order, the interface is defined HERE, in the CONSUMER, not in the postgres
// package. The high-level policy owns the abstraction; the low-level detail
// conforms to it structurally. That gives us a trivial in-memory fake for unit
// tests and keeps the service ignorant of pgx.
//
// Notice the boundary we chose: the repo exposes HIGH-LEVEL transactional
// operations (Reserve / Release), NOT low-level primitives like Begin/Commit or
// a generic WithinTx. Why? Because the atomicity guarantee — "lock the rows,
// check stock, decrement, insert the reservation, all in ONE transaction, or
// roll the whole thing back" — is inseparable from the SQL. Only the layer that
// owns the pgx.Tx can hold a row lock (SELECT ... FOR UPDATE) for the duration
// of the transaction. If we exposed WithinTx and ran the logic in the service,
// the service would need pgx types, defeating the whole point. So: the repo
// owns the transaction and the locking; the service owns INPUT VALIDATION and
// orchestration. Each layer does what only it can do.
type Repository interface {
	// Reserve atomically holds the given lines for orderID. Implementations MUST
	// lock the involved SKU rows, verify stock, decrement available / increment
	// reserved, and record the reservation — all in a single transaction. It
	// must be idempotent on orderID (a repeat is a no-op success) and return
	// ErrInsufficientStock / ErrSKUNotFound on the respective failures, rolling
	// the whole transaction back. now is passed in (not read from the clock
	// inside the repo) so the timestamp is the service's injected time.
	Reserve(ctx context.Context, orderID string, lines []Line, now time.Time) error

	// Release reverses a reservation: increment available / decrement reserved
	// for the held lines and delete the reservation row, in one transaction.
	// Idempotent — releasing an unknown order_id is a no-op success.
	Release(ctx context.Context, orderID string) error

	// List returns all stock rows ordered by SKU. Read-only; for ops views.
	List(ctx context.Context) ([]Stock, error)
}

// Service is the application layer for inventory. It validates requests and
// orchestrates the repository. It holds NO SQL or HTTP knowledge. The clock is
// injected (func() time.Time) so tests control time deterministically, exactly
// as the order service does.
type Service struct {
	repo Repository
	now  func() time.Time // injected clock for testability
}

// NewService wires dependencies. Injecting now (instead of calling time.Now
// inside methods) is what makes the service unit-testable without a real clock.
func NewService(repo Repository, now func() time.Time) *Service {
	return &Service{repo: repo, now: now}
}

// Reserve runs the "hold stock for an order" use case.
//
// The service's job is the cheap, DB-free work: validate the request and
// normalize it BEFORE we open a transaction. Two things happen here:
//
//  1. Validation. Every line must have a positive quantity; an empty request is
//     rejected. Catching this here means a bad call never acquires a row lock.
//
//  2. Ordering by SKU. This is a deadlock-avoidance technique, and it's subtle
//     enough to be worth doing in the service so it's guaranteed regardless of
//     repo implementation. If transaction A locks SKU "A" then "B", while
//     transaction B locks "B" then "A", they can deadlock waiting on each other.
//     If EVERY transaction always locks SKUs in the SAME global order (sorted),
//     that cycle is impossible. (The repo also orders in SQL, but enforcing a
//     canonical order at the boundary makes the intent explicit and robust.)
//
// The actual atomic lock-check-decrement-record happens inside the repo's
// transaction. The service never sees a pgx.Tx.
func (s *Service) Reserve(ctx context.Context, orderID string, lines []Line) error {
	if len(lines) == 0 {
		// No items to reserve is a caller error: there's nothing to hold.
		return fmt.Errorf("reserve %s: %w", orderID, ErrInvalidQuantity)
	}

	// Validate quantities and copy into a slice we can safely sort without
	// mutating the caller's argument (sort.Slice reorders in place; we don't
	// want surprising side effects on the caller's data).
	ordered := make([]Line, len(lines))
	copy(ordered, lines)
	for _, l := range ordered {
		if l.Quantity <= 0 {
			return fmt.Errorf("reserve %s (%s): %w", orderID, l.SKU, ErrInvalidQuantity)
		}
	}
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].SKU < ordered[j].SKU })

	if err := s.repo.Reserve(ctx, orderID, ordered, s.now()); err != nil {
		// We pass the repo's error through unwrapped-at-the-top: it already
		// carries the domain sentinel (ErrInsufficientStock / ErrSKUNotFound)
		// in its chain, so errors.Is keeps working for callers. We add context
		// for logs without hiding the sentinel.
		return fmt.Errorf("reserve %s: %w", orderID, err)
	}
	return nil
}

// Release runs the "give the held stock back" use case. There's no per-line
// input to validate here — the repo looks up what was held for orderID and
// reverses exactly that. Idempotency (unknown order_id => nil) lives in the repo
// because it depends on the transactional read of the reservation row.
func (s *Service) Release(ctx context.Context, orderID string) error {
	if err := s.repo.Release(ctx, orderID); err != nil {
		return fmt.Errorf("release %s: %w", orderID, err)
	}
	return nil
}

// List returns current stock levels for every SKU. A pure read — no validation
// or orchestration needed, so it delegates straight to the repo.
func (s *Service) List(ctx context.Context) ([]Stock, error) {
	return s.repo.List(ctx)
}
