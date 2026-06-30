package main

// TOPIC: sync.Mutex and sync.RWMutex — protect shared mutable state.
//
// WHAT: A Mutex (mutual exclusion lock) guarantees only ONE goroutine at a time
// runs the code between Lock() and Unlock(). An RWMutex adds a distinction:
//   RLock()/RUnlock() -> many readers may hold it simultaneously
//   Lock()/Unlock()   -> a writer holds it exclusively (blocks all readers)
//
// WHY: When multiple goroutines read AND write the same variable, the access is a
// DATA RACE: results become corrupt and undefined. A mutex serializes access to
// the "critical section" so updates are atomic with respect to each other.
//
// ANALOGY: A bathroom with one key (Mutex). Whoever holds the key is alone inside;
// everyone else waits. RWMutex is like a library reading room: many people can
// READ at once, but when a librarian needs to RESHELVE (write), they clear the
// room and work alone.
//
// JS: JS rarely needs this — its single thread means two pieces of JS never run
// truly simultaneously, so `count++` is atomic by default. Go runs goroutines in
// PARALLEL on multiple cores, so `count++` (read-modify-write) can interleave and
// lose updates. The mutex is the price of real parallelism. (SharedArrayBuffer +
// Atomics in JS Workers is the rare case where JS faces the same problem.)

import (
	"fmt"
	"sync"
)

func main() {
	const goroutines, incrPer = 100, 1000
	const want = goroutines * incrPer // 100_000

	// ---- THE RACE (described, then demonstrated as a fix) ----
	// If we did `counter++` from 100 goroutines with NO lock, the read-modify-write
	// would interleave and we'd get a number LESS than 100000, varying each run.
	// Running that buggy version under `go run -race` would print a DATA RACE
	// report. We show the FIXED version below so the program is correct.

	// ---- FIX 1: Mutex around the critical section ----
	var (
		mu      sync.Mutex
		counter int
		wg      sync.WaitGroup
	)
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < incrPer; j++ {
				mu.Lock()   // enter critical section: nobody else can touch counter
				counter++   // safe: read-modify-write is now serialized
				mu.Unlock() // leave; another goroutine may enter
			}
		}()
	}
	wg.Wait()
	fmt.Printf("Mutex result: %d (want %d) -> correct=%v\n", counter, want, counter == want)

	// ---- FIX 2: RWMutex for read-heavy shared state ----
	// Many goroutines READ a config concurrently; occasionally one WRITES it.
	// RLock lets readers proceed in parallel; Lock blocks them only during writes.
	cfg := &config{values: map[string]int{"limit": 10}}
	var rwg sync.WaitGroup

	for i := 0; i < 50; i++ { // 50 concurrent readers
		rwg.Add(1)
		go func() { defer rwg.Done(); _ = cfg.get("limit") }()
	}
	rwg.Add(1)
	go func() { defer rwg.Done(); cfg.set("limit", 42) }() // one writer

	rwg.Wait()
	fmt.Printf("RWMutex result: limit=%d (read by 50 goroutines, written by 1)\n",
		cfg.get("limit"))
	fmt.Println("done")
}

type config struct {
	mu     sync.RWMutex
	values map[string]int
}

func (c *config) get(k string) int {
	c.mu.RLock()         // shared read lock — concurrent reads allowed
	defer c.mu.RUnlock() // defer guarantees unlock even on early return/panic
	return c.values[k]
}

func (c *config) set(k string, v int) {
	c.mu.Lock() // exclusive write lock — all readers/writers blocked
	defer c.mu.Unlock()
	c.values[k] = v
}
