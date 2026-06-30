package main

// TOPIC: sync.Once and sync/atomic.
//
// PART 1 — sync.Once
// WHAT: once.Do(f) runs f EXACTLY ONCE, no matter how many goroutines call it or
// how many times. All callers block until that single run completes.
// WHY: Lazy, thread-safe, one-time initialization (singletons, config load,
// connection setup) without writing your own locking.
// ANALOGY: A motion-sensor light in a hallway: the first person to walk in turns
// it on; everyone after just benefits from the already-on light. It's only ever
// switched on once.
// JS: Modules are evaluated once and cached, giving singleton-ish behavior for
// free; for lazy init you'd memoize a Promise. Once is the explicit, concurrent
// version with a built-in barrier so racing callers all see the finished result.
//
// PART 2 — sync/atomic
// WHAT: atomic operations read-modify-write a value as a SINGLE indivisible step,
// with no mutex. atomic.Int64 offers Add, Load, Store, CompareAndSwap, etc.
// WHY: For simple counters/flags shared across goroutines, atomics are faster and
// simpler than a Mutex, and — unlike a plain `x++` — they cannot lose updates.
// ANALOGY: A turnstile with a built-in tamper-proof counter: each push increments
// by exactly one, and two people can't corrupt the count by pushing at once.
// JS: Atomics.add on a SharedArrayBuffer between Workers is the direct analog.
// In single-threaded JS you'd never need this — `count++` is already atomic there.

import (
	"fmt"
	"sync"
	"sync/atomic"
)

type service struct{ name string }

var (
	instance *service
	initOnce sync.Once
	initRuns atomic.Int64 // count how many times the init body ACTUALLY executes
)

// getService lazily builds the singleton. Even with many concurrent callers, the
// construction body runs once; initRuns proves it.
func getService() *service {
	initOnce.Do(func() {
		initRuns.Add(1)
		instance = &service{name: "db-connection"}
	})
	return instance
}

func main() {
	// ---- sync.Once: hammer getService from many goroutines ----
	var wg sync.WaitGroup
	ptrs := make([]*service, 20)
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			ptrs[idx] = getService()
		}(i)
	}
	wg.Wait()

	allSame := true
	for _, p := range ptrs {
		if p != instance {
			allSame = false
		}
	}
	fmt.Printf("Once: init body ran %d time(s); all 20 callers share one instance=%v\n",
		initRuns.Load(), allSame)

	// ---- sync/atomic: lock-free counter under heavy contention ----
	var counter atomic.Int64
	const goroutines, per = 50, 1000
	var wg2 sync.WaitGroup
	for i := 0; i < goroutines; i++ {
		wg2.Add(1)
		go func() {
			defer wg2.Done()
			for j := 0; j < per; j++ {
				counter.Add(1) // atomic increment: no lost updates, no mutex
			}
		}()
	}
	wg2.Wait()
	want := int64(goroutines * per)
	fmt.Printf("Atomic: counter=%d (want %d) correct=%v\n",
		counter.Load(), want, counter.Load() == want)

	// ---- CompareAndSwap: set a flag exactly once, lock-free ----
	// Useful for "did anyone already claim this?" without a mutex. Only the first
	// CAS from 0->1 succeeds; the rest fail because the value is no longer 0.
	var claimed atomic.Int32
	winners := 0
	var wg3 sync.WaitGroup
	var mu sync.Mutex
	for i := 0; i < 10; i++ {
		wg3.Add(1)
		go func() {
			defer wg3.Done()
			if claimed.CompareAndSwap(0, 1) { // succeeds for exactly one goroutine
				mu.Lock()
				winners++
				mu.Unlock()
			}
		}()
	}
	wg3.Wait()
	fmt.Printf("CompareAndSwap: exactly %d goroutine claimed the flag\n", winners)
	fmt.Println("done")
}
