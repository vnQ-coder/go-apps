package main

// TOPIC: Goroutines — the `go` keyword.
//
// WHAT: A goroutine is a lightweight thread managed by the Go runtime. You start
// one by writing `go someFunc()`. The call returns IMMEDIATELY; `someFunc` runs
// concurrently with (and possibly in parallel to) the rest of your program.
//
// WHY: Goroutines are cheap (a few KB of stack, grown on demand). You can launch
// thousands. The Go scheduler multiplexes them onto a small pool of OS threads,
// so you get REAL parallelism on multiple CPU cores.
//
// ANALOGY: Think of a head chef (main) who can shout "you, go chop onions!" at an
// assistant. The chef keeps cooking immediately — they do NOT stand and watch the
// assistant. But if the chef finishes and locks up the kitchen, any assistant
// still chopping is thrown out, finished or not. That is exactly what happens when
// main() returns: the whole program exits and surviving goroutines are killed.
//
// JS: In JS there is ONE thread and an event loop. `await fetch()` does not run
// JS code in parallel — it yields the thread until the Promise resolves. Go's
// goroutines genuinely run at the same time on different cores. The closest JS
// equivalent to true parallelism is a Web Worker / worker_thread, which is far
// heavier than a goroutine. Also: JS keeps the process alive while there is
// pending async work; Go does NOT — main() returning ends everything.

import (
	"fmt"
	"sync"
)

func main() {
	// ---- MISTAKE (shown, not run): fire-and-forget without waiting ----
	// go fmt.Println("hello from goroutine")
	// fmt.Println("main done")
	// Here main() likely returns before the goroutine ever prints. The goroutine
	// is scheduled but the program exits first. Output is nondeterministic and
	// usually the goroutine line is simply LOST. Never rely on this.

	// ---- CORRECT: wait for goroutines to finish ----
	// A WaitGroup is a counter. Add(n) before launching, Done() when each finishes,
	// Wait() blocks main until the counter hits zero. (Full topic in 05-waitgroup.)
	var wg sync.WaitGroup

	results := make([]string, 5)
	for i := 0; i < 5; i++ {
		wg.Add(1) // register one pending goroutine

		// We pass `i` as an argument. WHY: in older Go, the loop variable was
		// shared by every iteration, a classic closure bug. Go 1.22+ gives each
		// iteration its own `i`, but passing it explicitly is the clearest,
		// always-correct habit.
		// JS: same trap exists with `var` in a for-loop closure; `let` fixes it,
		// analogous to Go 1.22's per-iteration variable.
		go func(n int) {
			defer wg.Done() // signal completion even if we returned early/panicked
			// Write to a distinct slice index per goroutine. Different indices =>
			// no shared memory conflict => no data race. (Races: see file 13.)
			results[n] = fmt.Sprintf("worker %d did its work", n)
		}(i)
	}

	wg.Wait() // BLOCK here until all 5 goroutines call Done()

	// Now it is safe to read `results`: Wait() established a happens-before edge,
	// so every write above is visible here.
	for _, r := range results {
		fmt.Println(r)
	}
	fmt.Println("main done — all goroutines completed before exit")
}
