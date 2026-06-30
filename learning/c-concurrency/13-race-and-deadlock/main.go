package main

// TOPIC: Data races and deadlocks — how to recognize, detect, and fix them.
//
// This program is itself RACE-FREE and deadlock-FREE (it runs and exits 0). The
// buggy versions live in comments so you can study them without hanging the run.
//
// ============================ PART 1: DATA RACE ============================
//
// WHAT: A data race occurs when two+ goroutines access the SAME memory location
// concurrently, at least one access is a WRITE, and there is no synchronization
// ordering the accesses. The result is undefined: lost updates, torn reads, even
// crashes.
//
// THE BUG (do NOT uncomment — shown for study):
//
//   var count int
//   var wg sync.WaitGroup
//   for i := 0; i < 1000; i++ {
//       wg.Add(1)
//       go func() { defer wg.Done(); count++ }() // RACE: unsynchronized read+write
//   }
//   wg.Wait()
//   fmt.Println(count) // usually < 1000, varies every run
//
// `count++` is really: load count, add 1, store count. Two goroutines can both
// load the same value, both add 1, both store — two increments collapse into one.
//
// HOW TO CATCH IT: build/run with the race detector:
//   go run -race ./c-concurrency/13-race-and-deadlock
// The detector instruments memory accesses and prints a "WARNING: DATA RACE"
// report naming the two goroutines and the exact read/write lines. It finds races
// that actually occur during the run — so exercise your concurrent paths.
//
// JS: Single-threaded JS cannot have this classic race on a normal variable —
// only one piece of JS runs at a time. (SharedArrayBuffer across Workers is the
// exception.) Go's true parallelism makes the race real, hence the -race tool.
//
// THE FIX: synchronize. Below we use sync/atomic; a Mutex (file 06) also works.

import (
	"fmt"
	"sync"
	"sync/atomic"
)

func raceFreeCount() int64 {
	var count atomic.Int64 // atomic makes increments indivisible -> no race
	var wg sync.WaitGroup
	for i := 0; i < 1000; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			count.Add(1) // synchronized; -race reports nothing
		}()
	}
	wg.Wait()
	return count.Load()
}

// ============================ PART 2: DEADLOCK ============================
//
// WHAT: A deadlock is when every goroutine is blocked waiting for something that
// can never happen, so nothing can proceed. Go's runtime detects the case where
// ALL goroutines are asleep and panics: "fatal error: all goroutines are asleep
// - deadlock!". (It cannot detect partial deadlocks among a subset.)
//
// CLASSIC DEADLOCK #1 — send with no receiver (do NOT uncomment):
//
//   ch := make(chan int) // unbuffered
//   ch <- 1              // blocks forever: nobody is receiving -> deadlock
//   fmt.Println(<-ch)
//
// FIX: receive in a separate goroutine, or use a buffered channel with room.
//
// CLASSIC DEADLOCK #2 — lock ordering (AB vs BA) (do NOT uncomment):
//
//   var a, b sync.Mutex
//   go func() { a.Lock(); b.Lock(); /*...*/ b.Unlock(); a.Unlock() }()
//   go func() { b.Lock(); a.Lock(); /*...*/ a.Unlock(); b.Unlock() }()
//   // G1 holds a waits for b; G2 holds b waits for a -> circular wait -> stuck.
//
// FIX: always acquire multiple locks in the SAME global order (always a before b).
//
// JS: No mutex/channel deadlocks (single thread), but you can still hang on a
// Promise that never resolves (e.g. `await new Promise(()=>{})`) — a logical
// deadlock the runtime won't flag for you. Go's runtime at least panics on a
// full-program deadlock.

// demoSafeChannel shows the FIX for deadlock #1: a receiver runs concurrently.
func demoSafeChannel() int {
	ch := make(chan int)
	go func() { ch <- 42 }() // a receiver (main) exists, so this send completes
	return <-ch
}

// demoOrderedLocks shows the FIX for deadlock #2: both goroutines lock a then b.
func demoOrderedLocks() {
	var a, b sync.Mutex
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			a.Lock() // CONSISTENT order: a first...
			b.Lock() // ...then b. No circular wait possible -> no deadlock.
			b.Unlock()
			a.Unlock()
		}()
	}
	wg.Wait()
}

func main() {
	fmt.Printf("race-free count = %d (always 1000)\n", raceFreeCount())
	fmt.Printf("safe channel hand-off = %d\n", demoSafeChannel())
	demoOrderedLocks()
	fmt.Println("ordered locking: both goroutines finished, no deadlock")
	fmt.Println("done — run with `go run -race` to confirm zero data races")
}
