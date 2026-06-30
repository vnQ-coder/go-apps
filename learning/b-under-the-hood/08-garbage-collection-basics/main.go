// Topic 08: Garbage Collection Basics
//
// WHAT: Go automatically frees heap memory you no longer reference, using a
//
//	concurrent garbage collector (GC). You never call free(). But every
//	heap ALLOCATION creates future work for the GC.
//
// WHY:  Fewer allocations => less GC work => less CPU spent collecting and
//
//	fewer pauses. You can't eliminate the GC, but you can feed it less.
//	This topic shows how to MEASURE allocations so optimization is data-
//	driven, not guesswork.
//
// ANALOGY: The heap is a workshop floor. Every `new`/`make`/boxing drops a tool
//
//	on the floor. The GC is a janitor who periodically sweeps up tools
//	nobody is holding. Drop fewer tools and the janitor interrupts your
//	work less often.
//
// JS: V8 also has a GC you don't control directly. The difference: Go gives you
//
//	runtime.ReadMemStats and `go test -benchmem` to actually COUNT allocations,
//	so "reduce allocations" becomes a measurable engineering task.
package main

import (
	"fmt"
	"runtime"
)

// allocPerCall returns a fresh pointer each call -> each call escapes to the heap
// -> each call is one allocation the GC must later track and reclaim.
func allocPerCall(i int) *int {
	x := i * 2
	return &x // escapes -> heap allocation
}

// sumNoAlloc does the same arithmetic but keeps everything on the stack: zero
// heap allocations, so zero extra GC pressure.
func sumNoAlloc(n int) int {
	total := 0
	for i := 0; i < n; i++ {
		total += i * 2 // pure stack math, nothing escapes
	}
	return total
}

// readAllocs snapshots the cumulative number of heap allocations so far.
func readAllocs() uint64 {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	return ms.Mallocs // total heap objects allocated since program start
}

func main() {
	fmt.Println("=== Garbage Collection Basics ===")

	const N = 100_000

	// --- 1. A loop that allocates every iteration ---
	before := readAllocs()
	var sink *int
	for i := 0; i < N; i++ {
		sink = allocPerCall(i) // forces a heap allocation each time
	}
	allocyHeap := readAllocs() - before
	fmt.Printf("alloc-per-call loop: ~%d heap allocations for %d iterations\n", allocyHeap, N)
	_ = sink // keep last result reachable so the compiler can't optimize it away

	// --- 2. The same work with zero per-iteration allocations ---
	before = readAllocs()
	result := sumNoAlloc(N)
	leanHeap := readAllocs() - before
	fmt.Printf("stack-only loop:     ~%d heap allocations, result=%d\n", leanHeap, result)
	fmt.Println("Same arithmetic, but one version hands the GC ~100k objects and the other hands it ~0.")

	// --- 3. Force a GC and inspect the numbers ---
	fmt.Println("\n--- inspecting the GC ---")
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	fmt.Printf("GC cycles so far: %d\n", ms.NumGC)
	fmt.Printf("live heap right now: %d KB\n", ms.HeapAlloc/1024)

	runtime.GC() // explicitly run a collection (normally automatic; don't do this in prod)
	runtime.ReadMemStats(&ms)
	fmt.Printf("GC cycles after manual runtime.GC(): %d\n", ms.NumGC)

	// MENTAL MODEL:
	// - Stack data: freed instantly when the function returns. Free to the GC.
	// - Heap data: tracked by the GC; reclaimed only when unreachable AND a GC
	//   cycle runs. Costs CPU now (allocation) and later (collection).
	// - You rarely call runtime.GC() yourself — the runtime triggers it based on
	//   heap growth (tuned via GOGC). It's used here only to demonstrate.
	fmt.Println("\nTakeaway: fewer heap allocations -> less GC work. Measure with runtime.MemStats / -benchmem.")
}
