package main

// TOPIC: context — cancellation and timeouts.
//
// WHAT: A context.Context carries a cancellation signal (and deadline) across
// goroutine boundaries.
//   ctx, cancel := context.WithCancel(parent)        // cancel() stops it manually
//   ctx, cancel := context.WithTimeout(parent, d)    // auto-cancels after d
//   <-ctx.Done()                                      // closed when cancelled
//   ctx.Err()                                         // why: Canceled / DeadlineExceeded
//
// WHY: You need a uniform way to tell a tree of goroutines "stop now" — because a
// timeout fired, the user disconnected, or a sibling failed. Without it, workers
// keep running and LEAK. Every blocking worker should select on ctx.Done().
//
// ANALOGY: A "fire drill" alarm wired into every room. When someone pulls it
// (cancel) or a timer trips it (timeout), the SAME signal reaches all rooms and
// everyone evacuates. ctx.Done() is the speaker in each room; closing it is the
// alarm sounding. cancel() is the lever; the timeout is an automatic trigger.
//
// JS: The analog is AbortController/AbortSignal: `controller.abort()` fires
// `signal.aborted` / an 'abort' event, and fetch(url, {signal}) bails out.
// context.Context is Go's standardized, composable version, threaded as the
// first argument of nearly every blocking/IO function in idiomatic Go.

import (
	"context"
	"fmt"
	"time"
)

// worker loops "forever", but on each tick it checks ctx.Done(). The moment the
// context is cancelled (manually or by timeout), it returns cleanly instead of
// leaking. Returning the reason via ctx.Err() makes the cause observable.
func worker(ctx context.Context, name string, done chan<- string) {
	ticks := 0
	for {
		select {
		case <-ctx.Done():
			// CRITICAL pattern: always have this branch in a long-running worker.
			done <- fmt.Sprintf("%s stopped after %d ticks: %v", name, ticks, ctx.Err())
			return
		case <-time.After(10 * time.Millisecond):
			ticks++ // simulate doing a unit of work each tick
		}
	}
}

func main() {
	// ---- 1) Manual cancellation with WithCancel ----
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan string)
	go worker(ctx, "manual-worker", done)

	time.Sleep(35 * time.Millisecond) // let it tick a few times
	cancel()                          // pull the alarm: signal the worker to stop
	fmt.Println(<-done)               // worker reports it observed the cancellation

	// ---- 2) Automatic cancellation with WithTimeout ----
	// The context cancels itself after 30ms even if we never call cancel.
	// We STILL defer cancel() to release the timer's resources promptly — calling
	// cancel after the deadline is harmless and idiomatic ("always cancel").
	tctx, tcancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer tcancel()
	done2 := make(chan string)
	go worker(tctx, "timeout-worker", done2)
	fmt.Println(<-done2) // reports "...: context deadline exceeded"

	// ---- 3) Racing an operation against a deadline at the call site ----
	slow := make(chan string)
	go func() { time.Sleep(100 * time.Millisecond); slow <- "slow op result" }()

	rctx, rcancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
	defer rcancel()
	select {
	case v := <-slow:
		fmt.Println("got result:", v)
	case <-rctx.Done():
		fmt.Println("gave up waiting:", rctx.Err())
	}

	fmt.Println("done")
}
