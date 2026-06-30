package main

// ============================================================================
// TOPIC: Retries with Exponential Backoff + Jitter
// ----------------------------------------------------------------------------
// WHAT: When a call to a flaky dependency fails TRANSIENTLY (timeout, 503), you
//       retry — but you WAIT longer between each attempt. "Exponential backoff"
//       means the wait doubles each time: 100ms, 200ms, 400ms, ... "Jitter"
//       adds a small random amount so many clients don't retry in lockstep.
//
// WHY:  - Backoff gives a struggling service room to recover instead of being
//         hammered by instant retries (which can cause a "retry storm").
//       - Jitter prevents the "thundering herd": if 1000 clients all back off
//         exactly 200ms, they all hit again at the same instant. Randomizing
//         spreads the load out.
//       - Cap attempts so you fail fast eventually instead of retrying forever.
//       - Respect context: if the caller's deadline/cancel fires, STOP now.
//
// ANALOGY: Calling a busy friend. You don't redial instantly forever — you wait
//          a bit, then longer, and you give up after a few tries. Jitter is you
//          and your sibling not redialing at the exact same second.
//
// JS: Like a retry wrapper using `await new Promise(r => setTimeout(r, delay))`
//     with `delay = base * 2**attempt + Math.random()*jitter`, and an
//     AbortController standing in for Go's context.
//
// NOTE on retrying: only retry TRANSIENT errors. A 400 "bad request" will never
//   succeed on retry — retrying it just wastes time. We model that distinction.
// ============================================================================

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"time"
)

// errTransient signals a failure that MIGHT succeed if retried.
var errTransient = errors.New("transient failure (try again)")

// flakyDependency fails the first `failTimes` calls, then succeeds. This models
// a service that's briefly unhealthy then recovers.
type flakyDependency struct {
	calls     int
	failTimes int
}

func (d *flakyDependency) Call() (string, error) {
	d.calls++
	if d.calls <= d.failTimes {
		return "", errTransient
	}
	return fmt.Sprintf("OK (succeeded on call #%d)", d.calls), nil
}

// rng is a local random source for jitter. NOTE: since Go 1.20 the global
// rand is auto-seeded and the old `rand.Seed` is deprecated; we use a local
// *rand.Rand with a fixed seed so this demo's output is reproducible.
var rng = rand.New(rand.NewSource(1))

// retry runs `op` with exponential backoff + jitter, capped at maxAttempts, and
// aborts early if ctx is cancelled. It returns the first success or the last
// error after exhausting attempts.
func retry(ctx context.Context, maxAttempts int, base time.Duration, op func() (string, error)) (string, error) {
	var lastErr error
	for attempt := 0; attempt < maxAttempts; attempt++ {
		res, err := op()
		if err == nil {
			return res, nil // success — stop retrying
		}
		// Only retry transient errors. A permanent error returns immediately.
		if !errors.Is(err, errTransient) {
			return "", fmt.Errorf("permanent error, not retrying: %w", err)
		}
		lastErr = err

		// If this was the last allowed attempt, don't sleep — just fail out.
		if attempt == maxAttempts-1 {
			break
		}

		// Exponential delay: base * 2^attempt.  attempt=0 ->1x, 1 ->2x, 2 ->4x
		backoff := base * (1 << attempt)
		// Full jitter: pick a random duration in [0, backoff]. This is the
		// "thundering herd" fix. (AWS's recommended "full jitter" strategy.)
		jittered := time.Duration(rng.Int63n(int64(backoff) + 1))

		fmt.Printf("  attempt %d failed (%v); backing off ~%v (base %v)\n", attempt+1, err, jittered.Round(time.Millisecond), backoff)

		// Sleep, but wake immediately if the context is cancelled/expired.
		// COMMON MISTAKE: a bare time.Sleep(jittered) ignores cancellation and
		// keeps the caller waiting past their deadline. CORRECT: race the timer
		// against ctx.Done() with select.
		select {
		case <-time.After(jittered):
			// slept, loop and retry
		case <-ctx.Done():
			return "", fmt.Errorf("aborted by context: %w", ctx.Err())
		}
	}
	return "", fmt.Errorf("gave up after %d attempts: %w", maxAttempts, lastErr)
}

func main() {
	fmt.Println("== Retries with Backoff + Jitter demo ==")

	ctx := context.Background()

	// CASE 1: recovers after a couple transient failures.
	fmt.Println("Scenario A: dependency fails twice, then recovers")
	dep := &flakyDependency{failTimes: 2}
	res, err := retry(ctx, 5, 50*time.Millisecond, dep.Call)
	fmt.Printf("  result: res=%q err=%v\n\n", res, err)

	// CASE 2: never recovers within the attempt cap -> we give up.
	fmt.Println("Scenario B: dependency stays down; we cap attempts and give up")
	dead := &flakyDependency{failTimes: 100}
	_, err = retry(ctx, 3, 30*time.Millisecond, dead.Call)
	fmt.Printf("  result: err=%v\n\n", err)

	// CASE 3: context deadline aborts mid-backoff.
	fmt.Println("Scenario C: caller's deadline fires during backoff")
	cctx, cancel := context.WithTimeout(ctx, 60*time.Millisecond)
	defer cancel()
	slow := &flakyDependency{failTimes: 100}
	_, err = retry(cctx, 10, 40*time.Millisecond, slow.Call)
	fmt.Printf("  result: err=%v\n", err)

	fmt.Println("Done.")
}
