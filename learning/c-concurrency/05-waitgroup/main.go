package main

// TOPIC: sync.WaitGroup — wait for a SET of goroutines to finish.
//
// WHAT: A WaitGroup is a concurrent counter.
//   wg.Add(n)  -> add n to the counter (do this BEFORE launching goroutines)
//   wg.Done()  -> subtract 1 (each goroutine calls it when finished)
//   wg.Wait()  -> block until the counter reaches 0
//
// WHY: When you fan work out to several goroutines, you need a way to know they
// have ALL completed before you read their results or exit. WaitGroup is the
// canonical "join" primitive for that.
//
// ANALOGY: A teacher handing out N worksheets and waiting at the door. Add(N) =
// "I gave out N sheets." Each student calls Done() as they leave. The teacher's
// Wait() at the door unblocks only when all N have gone.
//
// JS: The direct analog is `await Promise.all([...])` — wait for an array of
// async tasks to all settle. WaitGroup is the imperative, counter-based version,
// and unlike Promise.all it does not collect return values (you gather those
// yourself, e.g. into a pre-sized slice or via a channel).

import (
	"fmt"
	"sort"
	"sync"
	"time"
)

func main() {
	var wg sync.WaitGroup

	urls := []string{"api/a", "api/b", "api/c", "api/d"}
	durations := make([]string, len(urls)) // one slot per task -> no shared write conflict

	for i, u := range urls {
		wg.Add(1) // RULE: call Add BEFORE `go`, never inside the goroutine.
		// If Add ran inside the goroutine, Wait() could observe a zero counter
		// and return before the goroutine even started -> missed work.

		go func(idx int, url string) {
			defer wg.Done() // RULE: defer Done so it runs on every return path.

			// Simulate variable-latency work. Sleep durations are staggered so the
			// goroutines genuinely overlap in time.
			work := time.Duration(10*(idx+1)) * time.Millisecond
			time.Sleep(work)
			durations[idx] = fmt.Sprintf("%s took %v", url, work)
		}(i, u)
	}

	fmt.Println("launched", len(urls), "fetches; waiting for all...")
	wg.Wait() // join point: returns once all four Done() calls have happened
	fmt.Println("all fetches complete")

	// Results gathered into a pre-sized slice. We sort only to make the printed
	// output deterministic and easy to read (the completion ORDER is nondeterministic).
	sort.Strings(durations)
	for _, d := range durations {
		fmt.Println(" -", d)
	}

	// COMMON MISTAKE (don't do this): passing the WaitGroup BY VALUE to a function.
	// A WaitGroup must not be copied after first use — copying it breaks the shared
	// counter. Always pass *sync.WaitGroup (a pointer), or use it via closure as above.
	fmt.Println("done")
}
