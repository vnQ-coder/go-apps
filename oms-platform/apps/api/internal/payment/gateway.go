package payment

import (
	"context"
	"errors"
	"fmt"
	"sync"
)

// Gateway abstracts the EXTERNAL payment provider (Stripe, Adyen, a bank API...).
// We define this small interface so the service never imports a provider SDK
// directly. That gives us two big wins:
//   - tests use a deterministic in-memory stub (no network, no flakiness),
//   - swapping providers is a new implementation, not a service rewrite.
//
// ctx is first (carries cancellation/deadline from the inbound request all the
// way to the provider call). ref is an idempotency/correlation reference we pass
// to the provider (here, the payment ID). It returns the provider's transaction
// ID on success.
type Gateway interface {
	Charge(ctx context.Context, amountCents int64, ref string) (providerTxnID string, err error)
}

// ErrTransient marks a RETRYABLE failure: a timeout, a 503, a brief network
// blip — something that might succeed if we try again. The service retries only
// errors whose chain contains ErrTransient. Anything else is treated as
// PERMANENT (declined card, invalid amount) and must NOT be retried, because
// retrying a hard decline just wastes time and can annoy the provider.
var ErrTransient = errors.New("transient gateway error")

// ErrDeclined is an example PERMANENT failure: the charge was refused and
// retrying will not help. We keep it distinct from ErrTransient so the retry
// logic can tell "try again" from "give up".
var ErrDeclined = errors.New("payment declined")

// StubGateway is a deterministic, configurable Gateway used both as the DEFAULT
// implementation in this learning project and inside unit tests. It is NOT a
// mock that records calls for assertions — it's a real fake that behaves like a
// provider, so tests exercise the actual retry/backoff logic.
//
// Behavior is driven by FailTimes and PermanentErr:
//   - If PermanentErr is set, every Charge returns it (a non-transient error).
//   - Otherwise the FIRST FailTimes calls return ErrTransient, and every call
//     after that succeeds. This lets a test say "fail twice then succeed" to
//     prove the service retries and eventually wins.
//
// It is safe for concurrent use because Charge may be called from multiple
// goroutines in some tests; the mutex guards the call counter.
type StubGateway struct {
	mu sync.Mutex

	// FailTimes is how many leading calls should fail transiently before the
	// stub starts succeeding. 0 => succeed immediately.
	FailTimes int
	// PermanentErr, if non-nil, is returned on every call as a permanent (non
	// retryable) failure, overriding the FailTimes behavior.
	PermanentErr error

	// calls counts how many times Charge was invoked. Tests assert on this to
	// prove idempotency (gateway called exactly once) and retries (called N
	// times). Read it via Calls().
	calls int
}

// Charge implements Gateway. See StubGateway's doc for the behavior matrix.
func (g *StubGateway) Charge(ctx context.Context, amountCents int64, ref string) (string, error) {
	// Respect cancellation even in the stub, mirroring a real client that would
	// abort an in-flight request when ctx is done.
	if err := ctx.Err(); err != nil {
		return "", err
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	g.calls++

	if g.PermanentErr != nil {
		return "", g.PermanentErr
	}
	if g.calls <= g.FailTimes {
		// Wrap so callers can add context while errors.Is(err, ErrTransient)
		// still matches up the chain.
		return "", fmt.Errorf("attempt %d failed: %w", g.calls, ErrTransient)
	}
	// Deterministic fake transaction id derived from the ref, so tests can
	// assert on it without randomness.
	return "txn_" + ref, nil
}

// Calls returns how many times Charge has been invoked. Tests use this to prove
// the gateway was hit exactly once (idempotency) or exactly N times (retries).
func (g *StubGateway) Calls() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.calls
}
