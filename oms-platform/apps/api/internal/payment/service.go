package payment

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// Repository is the storage contract the service depends on. Following the
// idiomatic Go direction, the interface is defined HERE in the consumer, not in
// the postgresrepo package. The high-level policy (service) owns the
// abstraction; the low-level detail (Postgres) conforms to it structurally. This
// lets the unit tests swap in a tiny in-memory fake with zero changes here.
//
// One method intentionally bundles two writes: CreateWithIdempotencyKey inserts
// the payment AND the key in a SINGLE transaction. That atomicity is what makes
// the idempotency guarantee airtight — you can never end up with a payment but
// no key (or vice versa).
type Repository interface {
	// GetPaymentByIdempotencyKey returns the payment a key already maps to, or
	// ErrNotFound if the key is unseen. This is the fast path that makes a
	// repeated Charge a no-op.
	GetPaymentByIdempotencyKey(ctx context.Context, key string) (*Payment, error)

	// CreateWithIdempotencyKey atomically inserts the pending payment and the
	// key->payment mapping. If the key already exists (a race: two requests with
	// the same key at once), it must return a unique-violation error that wraps
	// ErrIdempotencyKeyExists so the service can recover the winner.
	CreateWithIdempotencyKey(ctx context.Context, p *Payment, key string) error

	// UpdatePaymentStatus persists the resolved status (succeeded/failed).
	UpdatePaymentStatus(ctx context.Context, id string, status Status, updatedAt time.Time) error

	// GetPaymentByID loads a payment; used by the webhook processor.
	GetPaymentByID(ctx context.Context, id string) (*Payment, error)

	// MarkWebhookProcessed records an event_id as handled. It must return a
	// unique-violation wrapping ErrEventAlreadyProcessed if the id was already
	// recorded, so the webhook processor can dedup replays.
	MarkWebhookProcessed(ctx context.Context, eventID string, receivedAt time.Time) error
}

// Service-level sentinel errors.
var (
	// ErrNotFound: no such payment / key. The repo returns this so callers
	// depend only on our package, not on pgx.
	ErrNotFound = errors.New("payment not found")

	// ErrIdempotencyKeyExists signals a UNIQUE violation on the idempotency key.
	// The repo wraps the pg 23505 error with this so the service can detect the
	// race and fall back to returning the already-created payment.
	ErrIdempotencyKeyExists = errors.New("idempotency key already exists")

	// ErrEventAlreadyProcessed signals a UNIQUE violation on a webhook event id,
	// i.e. a replayed event. The webhook processor treats it as a successful
	// no-op (dedup).
	ErrEventAlreadyProcessed = errors.New("webhook event already processed")
)

// Service is the application layer for payments: it orchestrates the domain, the
// gateway, and the repository to run the "charge" use case. It holds no HTTP or
// SQL knowledge.
type Service struct {
	repo    Repository
	gateway Gateway
	idgen   func() string    // injected so tests get deterministic IDs
	now     func() time.Time // injected clock, so tests control time

	// backoff is the schedule of sleeps BETWEEN gateway attempts. len(backoff)+1
	// is the maximum number of attempts (the first try plus one retry per entry).
	// Injecting it as data (not a hardcoded constant) lets tests pass zero-length
	// sleeps for instant runs while production uses real exponential delays.
	backoff []time.Duration
}

// NewService wires dependencies. Injecting idgen, now, and the backoff schedule
// (rather than calling uuid/time.Now/time.Sleep directly inside methods) is what
// makes the service fully unit-testable without a database, a real clock, or
// real wall-clock delays.
//
// If backoff is nil we fall back to a sane default exponential-ish schedule.
func NewService(repo Repository, gateway Gateway, idgen func() string, now func() time.Time, backoff []time.Duration) *Service {
	if backoff == nil {
		// Default: up to 3 attempts total (initial + 2 retries) with growing
		// delays. Exponential backoff spreads out retries so we don't hammer a
		// struggling provider (which would make an outage worse).
		backoff = []time.Duration{100 * time.Millisecond, 400 * time.Millisecond}
	}
	return &Service{repo: repo, gateway: gateway, idgen: idgen, now: now, backoff: backoff}
}

// ChargeInput is the validated-at-the-edge request shape. IdempotencyKey is
// caller-supplied (e.g. an HTTP header) and is the linchpin of "charge exactly
// once": the SAME key must always resolve to the SAME payment.
type ChargeInput struct {
	OrderID        string
	AmountCents    int64
	IdempotencyKey string
}

// Charge runs the idempotent "charge a payment" use case.
//
// The flow, and WHY each step exists:
//  1. Fast path: if the idempotency key is already known, return the existing
//     payment. No second charge — this is the core guarantee.
//  2. Build a domain Payment (validates amount/order) and persist it PENDING
//     together with the key in one transaction. The pending row is a durable
//     "we are about to charge" record that survives a crash.
//  3. If that insert lost a race (another request used the same key first),
//     recover by returning the winner's payment.
//  4. Call the gateway with retries + exponential backoff, retrying only
//     ErrTransient and honoring ctx cancellation between attempts.
//  5. Mark the payment succeeded or failed and persist that terminal status.
func (s *Service) Charge(ctx context.Context, in ChargeInput) (*Payment, error) {
	// (1) Fast idempotency path. A repeated request with a known key never
	// reaches the gateway.
	if in.IdempotencyKey != "" {
		existing, err := s.repo.GetPaymentByIdempotencyKey(ctx, in.IdempotencyKey)
		if err == nil {
			return existing, nil
		}
		if !errors.Is(err, ErrNotFound) {
			return nil, fmt.Errorf("lookup idempotency key: %w", err)
		}
		// ErrNotFound => first time we've seen this key; fall through to create.
	}

	// (2) Build and validate the domain payment, then persist it PENDING + key
	// atomically.
	p, err := New(s.idgen(), in.OrderID, in.AmountCents, s.now())
	if err != nil {
		return nil, err // domain validation error (ErrInvalidAmount, etc.)
	}

	if err := s.repo.CreateWithIdempotencyKey(ctx, p, in.IdempotencyKey); err != nil {
		// (3) Race recovery: a concurrent request inserted the same key first.
		// The atomic insert is the source of truth, so we return THEIR payment.
		if errors.Is(err, ErrIdempotencyKeyExists) {
			existing, getErr := s.repo.GetPaymentByIdempotencyKey(ctx, in.IdempotencyKey)
			if getErr != nil {
				return nil, fmt.Errorf("recover idempotent payment after race: %w", getErr)
			}
			return existing, nil
		}
		return nil, fmt.Errorf("create pending payment: %w", err)
	}

	// (4) Charge the provider with bounded retries.
	_, chargeErr := s.chargeWithRetries(ctx, p)

	// (5) Resolve and persist the terminal status. We update the domain object
	// AND the row so both agree.
	if chargeErr != nil {
		p.markFailed(s.now())
		if err := s.repo.UpdatePaymentStatus(ctx, p.ID, StatusFailed, p.UpdatedAt); err != nil {
			return nil, fmt.Errorf("persist failed status: %w", err)
		}
		// We return the payment (status=failed) AND no error: from the caller's
		// perspective the use case completed and produced a durable result. The
		// caller inspects p.Status to see the outcome. (An alternative is to
		// return chargeErr; we choose the "result object" style so a declined
		// card isn't an exceptional control-flow error.)
		return p, nil
	}

	p.markSucceeded(s.now())
	if err := s.repo.UpdatePaymentStatus(ctx, p.ID, StatusSucceeded, p.UpdatedAt); err != nil {
		return nil, fmt.Errorf("persist succeeded status: %w", err)
	}
	return p, nil
}

// chargeWithRetries calls the gateway, retrying ONLY transient failures with the
// injected backoff schedule. It returns the provider transaction id on success.
//
// Key design points:
//   - Permanent errors (e.g. ErrDeclined) abort immediately — retrying a hard
//     decline is pointless and rude to the provider.
//   - Between attempts we sleep via a select on ctx.Done() so a cancelled
//     request stops waiting instantly instead of burning the full backoff.
func (s *Service) chargeWithRetries(ctx context.Context, p *Payment) (string, error) {
	attempts := len(s.backoff) + 1 // initial try + one per backoff entry
	var lastErr error

	for attempt := 0; attempt < attempts; attempt++ {
		txnID, err := s.gateway.Charge(ctx, p.AmountCents, p.ID)
		if err == nil {
			return txnID, nil
		}
		lastErr = err

		// Only transient errors are worth retrying. Anything else is permanent.
		if !errors.Is(err, ErrTransient) {
			return "", err
		}
		// If this was the last attempt, don't sleep — just return the error.
		if attempt == attempts-1 {
			break
		}
		// Wait for the backoff delay, but bail out early if the request is
		// cancelled. This is the standard "sleep or cancel" select pattern.
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(s.backoff[attempt]):
			// proceed to next attempt
		}
	}
	return "", fmt.Errorf("gateway exhausted %d attempts: %w", attempts, lastErr)
}
