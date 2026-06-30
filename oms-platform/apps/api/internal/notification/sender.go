package notification

import (
	"context"
	"errors"
	"sync"
)

// ErrTransient marks a delivery failure that is worth RETRYING (timeout, 5xx
// from the provider, rate limit, temporary network blip). The dispatcher treats
// errors.Is(err, ErrTransient) as "try again later"; any other error is
// PERMANENT (e.g. malformed recipient, 4xx) and is marked failed immediately.
//
// WHY distinguish? Retrying a permanent failure wastes work forever and can
// hammer a downstream that will never accept the message. Classifying errors is
// the core of a sane retry policy: retry the retryable, give up on the rest.
var ErrTransient = errors.New("transient send failure")

// Sender abstracts the actual delivery channel (SMTP, an email API like SES, an
// SMS gateway like Twilio, a push service...). The dispatcher depends only on
// this tiny interface, so we can swap providers — or inject a stub in tests —
// without touching the concurrency engine.
//
// ctx is first so a shutdown/timeout cancels an in-flight send instead of
// blocking a worker goroutine forever.
type Sender interface {
	Send(ctx context.Context, n Notification) error
}

// StubSender is an in-memory Sender for tests. It records what was "sent" and
// can be configured to fail a number of times (to exercise retries) or fail
// permanently (to exercise the failed path).
//
// CONCURRENCY: the worker pool calls Send from MANY goroutines at once, so every
// field touched inside Send is guarded by a mutex. Without this, `go test -race`
// would flag a data race on sent/failCounts — and that race is exactly the bug
// this whole phase is teaching you to avoid. A test double that races is worse
// than no test, because it makes the suite flaky and hides real bugs.
type StubSender struct {
	mu sync.Mutex

	// sent collects IDs successfully delivered. Read it in tests AFTER the
	// dispatcher has finished (Run returned) or under StubSender.Sent().
	sent []string

	// failNTimes[id] > 0 means "fail transiently this many more times for this
	// id, then succeed". Models a flaky downstream that recovers on retry.
	failNTimes map[string]int

	// failPermanently[id] = true means Send always returns a NON-transient error
	// for that id, so the dispatcher should give up and mark it failed.
	failPermanently map[string]bool

	// calls counts total Send invocations (including retries) — handy for
	// asserting "it retried exactly N times".
	calls int
}

// NewStubSender builds an empty stub. Configure failures via the helpers before
// starting the dispatcher.
func NewStubSender() *StubSender {
	return &StubSender{
		failNTimes:      map[string]int{},
		failPermanently: map[string]bool{},
	}
}

// FailTransiently configures id to fail transiently the next n calls, then
// succeed. Call before running the dispatcher.
func (s *StubSender) FailTransiently(id string, n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failNTimes[id] = n
}

// FailPermanently configures id to always fail with a non-transient error.
func (s *StubSender) FailPermanently(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failPermanently[id] = true
}

// Send implements Sender. The entire body runs under the lock because it both
// reads and mutates shared maps/slices; the work here is trivial (no real I/O),
// so holding the lock briefly is fine. A real Sender would do network I/O
// OUTSIDE any lock.
func (s *StubSender) Send(ctx context.Context, n Notification) error {
	// Honour cancellation first: if the dispatcher is shutting down, a real
	// provider call would return ctx.Err(); we mimic that contract.
	if err := ctx.Err(); err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	s.calls++

	if s.failPermanently[n.ID] {
		// Non-transient -> dispatcher marks failed without retrying.
		return errors.New("permanent provider rejection")
	}
	if left := s.failNTimes[n.ID]; left > 0 {
		s.failNTimes[n.ID] = left - 1
		// Wrap ErrTransient so the dispatcher's errors.Is check sees it as
		// retryable, while the message still carries context.
		return errors.Join(ErrTransient, errors.New("temporary provider error"))
	}

	s.sent = append(s.sent, n.ID)
	return nil
}

// Sent returns a COPY of delivered IDs under the lock, so a test can read it
// while (in principle) workers might still be running without racing.
func (s *StubSender) Sent() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, len(s.sent))
	copy(out, s.sent)
	return out
}

// Calls returns the total number of Send invocations (including retries).
func (s *StubSender) Calls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}
