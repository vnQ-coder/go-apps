package main

// TOPIC: errgroup PATTERN — run a group of goroutines, capture the FIRST error,
// and wait for all of them, using only the standard library.
//
// WHAT: The popular helper golang.org/x/sync/errgroup gives you:
//   g.Go(func() error { ... })  // launch a task that may fail
//   err := g.Wait()             // wait for all; return the first non-nil error
// We are restricted to stdlib, so we BUILD the same behavior from:
//   sync.WaitGroup -> wait for all tasks
//   sync.Once      -> record only the FIRST error (ignore later ones)
//   a shared error -> the captured failure
// (In real projects, just import golang.org/x/sync/errgroup — it also offers a
// context that cancels siblings on the first error. We mimic the essentials.)
//
// WHY: Promise.all-style semantics: launch N concurrent tasks, and if ANY fails,
// surface that one error while still cleanly waiting for the rest to finish.
//
// ANALOGY: A team on a group project where each member submits a part. The leader
// collects everyone's work (WaitGroup), but only writes down the FIRST complaint
// that comes in (sync.Once) so the report isn't spammed with duplicate failures.
//
// JS: This is essentially `Promise.all` — it rejects with the first rejection.
// Our sync.Once is what makes "first error wins" deterministic. errgroup's
// context-cancellation variant is closer to Promise.all combined with an
// AbortController that aborts the others on the first failure.

import (
	"fmt"
	"sync"
	"time"
)

// group is a minimal stdlib reimplementation of errgroup.Group.
type group struct {
	wg   sync.WaitGroup
	once sync.Once // ensures we capture only the FIRST error
	err  error     // the captured first error
}

// Go launches fn in a goroutine; the first non-nil error it returns is recorded.
func (g *group) Go(fn func() error) {
	g.wg.Add(1)
	go func() {
		defer g.wg.Done()
		if e := fn(); e != nil {
			// sync.Once guarantees this body runs at most ONCE across all
			// goroutines, so only the first failing task sets g.err. No mutex
			// needed: Once provides the synchronization.
			g.once.Do(func() { g.err = e })
		}
	}()
}

// Wait blocks until all tasks finish, then returns the first error (or nil).
func (g *group) Wait() error {
	g.wg.Wait()
	return g.err
}

func fetch(name string, d time.Duration, fail bool) func() error {
	return func() error {
		time.Sleep(d)
		if fail {
			return fmt.Errorf("task %q failed", name)
		}
		fmt.Printf("task %q succeeded\n", name)
		return nil
	}
}

func main() {
	// ---- Case A: all tasks succeed -> Wait returns nil ----
	var ok group
	ok.Go(fetch("A", 10*time.Millisecond, false))
	ok.Go(fetch("B", 20*time.Millisecond, false))
	ok.Go(fetch("C", 15*time.Millisecond, false))
	if err := ok.Wait(); err != nil {
		fmt.Println("unexpected:", err)
	} else {
		fmt.Println("group 1: all tasks succeeded, no error")
	}

	// ---- Case B: one task fails -> Wait returns that first error, after all
	// goroutines have finished (no leaks). Other failures are ignored. ----
	var bad group
	bad.Go(fetch("D", 10*time.Millisecond, true))  // fails
	bad.Go(fetch("E", 30*time.Millisecond, true))  // also fails (ignored: not first)
	bad.Go(fetch("F", 20*time.Millisecond, false)) // succeeds
	err := bad.Wait()
	fmt.Println("group 2: Wait returned ->", err)
	fmt.Println("got a non-nil error from the group?", err != nil)

	fmt.Println("done")
}
