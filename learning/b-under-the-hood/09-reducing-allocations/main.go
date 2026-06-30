// Topic 09: Reducing Allocations
//
// WHAT: Concrete techniques to cut heap allocations: use strings.Builder
//
//	instead of `+=` for building strings in a loop, and preallocate slices
//	with make(T, 0, capacity) so append doesn't repeatedly grow + copy.
//
// WHY:  Strings are IMMUTABLE in Go, so `s += x` builds a brand-new string each
//
//	iteration — O(N^2) copying AND N allocations. A slice that grows from
//	cap 0 reallocates its backing array ~log2(N) times. Both are avoidable.
//
// ANALOGY: Building a string with `+=` is like rewriting an entire letter from
//
//	scratch every time you add a word. strings.Builder is a notepad you
//	keep appending to, then read once at the end. Preallocating a slice
//	is renting a big-enough box up front instead of repeatedly moving to
//	a bigger box as your stuff grows.
//
// JS: JS strings are also immutable; the JS habit is `arr.push(x)` then
//
//	`arr.join('')`, which mirrors strings.Builder. Go's make([]T,0,n) preallocation
//	is like `new Array(n)` to hint capacity.
package main

import (
	"fmt"
	"runtime"
	"strings"
)

func readAllocs() uint64 {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	return ms.Mallocs
}

// SLOW: `+=` reallocates and copies the whole string every iteration.
func concatPlus(n int) string {
	s := ""
	for i := 0; i < n; i++ {
		s += "x" // new string allocated each time; old one becomes garbage
	}
	return s
}

// FAST: strings.Builder writes into a growable internal buffer, one final string.
func concatBuilder(n int) string {
	var b strings.Builder
	b.Grow(n) // optional: preallocate the buffer to its final size -> ~1 alloc
	for i := 0; i < n; i++ {
		b.WriteByte('x') // appends into the buffer, no per-iteration string copy
	}
	return b.String()
}

// SLOW-ISH: slice starts at cap 0 and regrows several times as it fills.
func buildSliceNoPrealloc(n int) []int {
	var out []int // nil, cap 0
	for i := 0; i < n; i++ {
		out = append(out, i) // periodically allocates a bigger backing array + copies
	}
	return out
}

// FAST: reserve capacity once; append never needs to grow the backing array.
func buildSlicePrealloc(n int) []int {
	out := make([]int, 0, n) // len 0, cap n -> exactly one allocation
	for i := 0; i < n; i++ {
		out = append(out, i) // fits in existing cap; no regrow, no copy
	}
	return out
}

func main() {
	fmt.Println("=== Reducing Allocations ===")
	const N = 50_000

	// --- 1. string += vs strings.Builder ---
	fmt.Println("--- string building ---")
	before := readAllocs()
	s1 := concatPlus(N)
	plusAllocs := readAllocs() - before

	before = readAllocs()
	s2 := concatBuilder(N)
	builderAllocs := readAllocs() - before

	fmt.Printf("concatPlus    : ~%d allocations (len=%d)\n", plusAllocs, len(s1))
	fmt.Printf("concatBuilder : ~%d allocations (len=%d)\n", builderAllocs, len(s2))
	fmt.Printf("same result? %v — Builder did the same work with a fraction of the allocations\n",
		s1 == s2)

	// --- 2. slice without vs with preallocation ---
	fmt.Println("\n--- slice building ---")
	before = readAllocs()
	a := buildSliceNoPrealloc(N)
	noPreAllocs := readAllocs() - before

	before = readAllocs()
	b := buildSlicePrealloc(N)
	preAllocs := readAllocs() - before

	fmt.Printf("no prealloc : ~%d allocations (len=%d cap=%d)\n", noPreAllocs, len(a), cap(a))
	fmt.Printf("prealloc    : ~%d allocations (len=%d cap=%d)\n", preAllocs, len(b), cap(b))
	fmt.Println("Preallocating to the known final size collapses many regrowths into one allocation.")

	// HOW TO MEASURE PROPERLY:
	//   Write a Benchmark and run: go test -bench=. -benchmem
	//   The "allocs/op" column is the number you're driving down here.
	//
	// RULES OF THUMB:
	// - Building strings in a loop?  -> strings.Builder (or bytes.Buffer).
	// - Know (or can estimate) the final length? -> make([]T, 0, n) up front.
	// - Don't pre-optimize blindly: profile/benchmark first, then cut the allocs
	//   that actually show up hot.
	fmt.Println("\nTakeaway: Builder for strings, make+cap for slices; verify with -benchmem.")
}
