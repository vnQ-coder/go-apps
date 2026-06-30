package main

// ============================================================================
// TOPIC: Circuit Breaker (closed / open / half-open)
// ----------------------------------------------------------------------------
// WHAT: A circuit breaker wraps calls to a flaky dependency and tracks failures.
//       When failures pass a threshold it "trips OPEN" and FAILS FAST — it stops
//       calling the dependency at all for a cooldown period. After cooldown it
//       goes HALF-OPEN and lets ONE trial call through to test the waters. If
//       that succeeds it CLOSES (back to normal); if it fails it re-OPENS.
//
// WHY:  When a dependency is down, continuing to call it (a) wastes resources on
//       calls that will fail, (b) ties up goroutines/threads waiting on
//       timeouts, and (c) can make the struggling service worse. Failing fast
//       protects YOUR system and gives THEIRS time to recover. It's the
//       electrical breaker idea: trip the switch before the house burns down.
//
// THE THREE STATES:
//   CLOSED    — normal. Calls pass through. Count consecutive failures.
//   OPEN      — tripped. Reject calls instantly (fail fast) until cooldown ends.
//   HALF-OPEN — probationary. Allow ONE trial call; success -> CLOSED,
//               failure -> OPEN again.
//
// ANALOGY: A fuse box. Too much current (failures) and the breaker flips off
//          (OPEN). You wait, then flip it back to test (HALF-OPEN). If it holds,
//          you leave it on (CLOSED); if it sparks again, off it goes.
//
// JS: Libraries like `opossum` implement this for Node. Same state machine.
// ============================================================================

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

type state int

const (
	closedState state = iota
	openState
	halfOpenState
)

func (s state) String() string {
	switch s {
	case closedState:
		return "CLOSED"
	case openState:
		return "OPEN"
	default:
		return "HALF-OPEN"
	}
}

// ErrOpen is returned WITHOUT calling the dependency when the breaker is open.
var ErrOpen = errors.New("circuit breaker is OPEN: failing fast")

// Breaker is a minimal circuit breaker. `now` is injectable so we can use a fake
// clock and avoid real sleeping in the demo.
type Breaker struct {
	mu        sync.Mutex
	st        state
	failures  int           // consecutive failures while CLOSED
	threshold int           // trip to OPEN after this many in a row
	cooldown  time.Duration // how long to stay OPEN before HALF-OPEN
	openedAt  time.Time     // when we tripped OPEN
	now       func() time.Time
}

func NewBreaker(threshold int, cooldown time.Duration, now func() time.Time) *Breaker {
	return &Breaker{st: closedState, threshold: threshold, cooldown: cooldown, now: now}
}

// Call runs `op` subject to the breaker's state.
func (b *Breaker) Call(op func() error) error {
	b.mu.Lock()
	// If OPEN, check whether the cooldown has elapsed -> move to HALF-OPEN.
	if b.st == openState {
		if b.now().Sub(b.openedAt) >= b.cooldown {
			b.st = halfOpenState // allow a single trial call
			fmt.Println("  [breaker] cooldown elapsed -> HALF-OPEN (trial call allowed)")
		} else {
			b.mu.Unlock()
			return ErrOpen // fail fast, don't touch the dependency
		}
	}
	b.mu.Unlock()

	// Actually attempt the call (outside the lock so it doesn't block others).
	err := op()

	b.mu.Lock()
	defer b.mu.Unlock()
	if err != nil {
		b.onFailure()
		return err
	}
	b.onSuccess()
	return nil
}

func (b *Breaker) onSuccess() {
	// Any success in HALF-OPEN (or CLOSED) resets us to healthy CLOSED.
	if b.st == halfOpenState {
		fmt.Println("  [breaker] trial succeeded -> CLOSED")
	}
	b.st = closedState
	b.failures = 0
}

func (b *Breaker) onFailure() {
	if b.st == halfOpenState {
		// Trial failed; re-open and restart the cooldown.
		b.st = openState
		b.openedAt = b.now()
		fmt.Println("  [breaker] trial failed -> OPEN again")
		return
	}
	b.failures++
	if b.failures >= b.threshold {
		b.st = openState
		b.openedAt = b.now()
		fmt.Printf("  [breaker] %d consecutive failures -> tripped OPEN\n", b.failures)
	}
}

func main() {
	fmt.Println("== Circuit Breaker demo ==")

	// Fake clock we control, so the demo is fast and deterministic.
	clock := time.Unix(0, 0)
	now := func() time.Time { return clock }

	b := NewBreaker(3, 5*time.Second, now)

	// A dependency that's down, then recovers after we "wait out" the cooldown.
	down := true
	dependency := func() error {
		if down {
			return errors.New("dependency unavailable")
		}
		return nil
	}

	fmt.Println("Phase 1: dependency is DOWN — drive failures until it trips")
	for i := 1; i <= 5; i++ {
		err := b.Call(dependency)
		fmt.Printf("call %d: state=%s err=%v\n", i, b.st, err)
	}

	fmt.Println("\nPhase 2: while OPEN, calls fail fast WITHOUT hitting the dependency")
	for i := 1; i <= 2; i++ {
		err := b.Call(dependency)
		fmt.Printf("fast-fail %d: err=%v\n", i, err)
	}

	fmt.Println("\nPhase 3: advance the clock past cooldown; dependency has recovered")
	clock = clock.Add(6 * time.Second) // cooldown (5s) elapsed
	down = false                       // dependency healthy now
	err := b.Call(dependency)          // HALF-OPEN trial -> success -> CLOSED
	fmt.Printf("recovery call: state=%s err=%v\n", b.st, err)

	fmt.Println("Done.")
}
