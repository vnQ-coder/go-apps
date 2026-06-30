// Topic 07: Context Propagation (cancellation, deadlines, values)
//
// WHAT: context.Context is the standard way to carry a CANCELLATION signal, a
//
//	DEADLINE/timeout, and request-scoped VALUES down a call tree. Each
//	derived context wraps its parent; cancelling a parent cancels all
//	descendants.
//
// WHY:  Long-running or networked work must be cancellable (user hung up,
//
//	timeout hit) so goroutines don't leak and resources are released. The
//	context threads that signal through every layer without globals.
//
// ANALOGY: Context is a relay baton passed down a chain of runners (function
//
//	calls). Stamped on the baton: a "stop running" whistle (cancel),
//	a "race ends at 3:00" deadline, and a few sticky notes (values).
//	Blow the whistle at the top and every runner still holding the baton
//	hears it and stops.
//
// JS: Closest analog is AbortController/AbortSignal passed into fetch(). Go's
//
//	context unifies abort + deadline + value-passing into one object you pass
//	as the FIRST argument by convention: func F(ctx context.Context, ...).
package main

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// A custom key type avoids collisions in the context value namespace.
// JS: like using a Symbol as a map key instead of a plain string.
type ctxKey string

const requestIDKey ctxKey = "requestID"

// worker simulates a slow job that RESPECTS cancellation by selecting on
// ctx.Done(). Without this select, the goroutine would ignore the deadline.
func worker(ctx context.Context, name string) error {
	// Pull a request-scoped value that flowed down from main.
	if id, ok := ctx.Value(requestIDKey).(string); ok {
		fmt.Printf("[%s] handling request %s\n", name, id)
	}

	select {
	case <-time.After(200 * time.Millisecond):
		// Pretend the work finished before any deadline.
		fmt.Printf("[%s] finished normally\n", name)
		return nil
	case <-ctx.Done():
		// Parent deadline/cancel fired first. ctx.Err() says why.
		fmt.Printf("[%s] aborted: %v\n", name, ctx.Err())
		return ctx.Err()
	}
}

func main() {
	fmt.Println("=== Context Propagation ===")

	// Root context: the top of every tree. Background() never cancels on its own.
	root := context.Background()

	// Attach a request-scoped value. Derived ctx still carries cancellation too.
	root = context.WithValue(root, requestIDKey, "req-42")

	// --- 1. Work that BEATS the deadline ---
	fmt.Println("\n--- case A: finishes before the 500ms deadline ---")
	ctxA, cancelA := context.WithTimeout(root, 500*time.Millisecond)
	defer cancelA() // ALWAYS cancel to release the timer, even on the happy path
	_ = worker(ctxA, "fast-job")

	// --- 2. Work that MISSES the deadline (gets cancelled) ---
	fmt.Println("\n--- case B: deadline (50ms) fires before the 200ms job ---")
	ctxB, cancelB := context.WithTimeout(root, 50*time.Millisecond)
	defer cancelB()
	errB := worker(ctxB, "slow-job")
	if errors.Is(errB, context.DeadlineExceeded) {
		fmt.Println("main saw context.DeadlineExceeded — handled gracefully")
	}

	// --- 3. Manual cancellation propagating to a child goroutine ---
	fmt.Println("\n--- case C: manual cancel() propagates down ---")
	ctxC, cancelC := context.WithCancel(root)
	done := make(chan error, 1)
	go func() { done <- worker(ctxC, "bg-job") }()
	time.Sleep(20 * time.Millisecond) // let it start
	cancelC()                         // blow the whistle early
	errC := <-done
	if errors.Is(errC, context.Canceled) {
		fmt.Println("main saw context.Canceled — goroutine stopped, no leak")
	}

	// KEY RULES:
	// - Pass ctx as the FIRST parameter; never store it in a struct long-term.
	// - ALWAYS call the cancel func (defer it) to free the context's resources.
	// - Use context.Value ONLY for request-scoped data (IDs, auth), not for
	//   passing optional function parameters.
	fmt.Println("\nRules: ctx is the first arg; always defer cancel(); values are request-scoped only.")
}
