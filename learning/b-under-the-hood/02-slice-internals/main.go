// Topic 02: Slice Internals (len/cap, append growth, shared-backing-array bug)
//
// WHAT: A slice is a tiny 3-word header: {pointer to a backing array, len, cap}.
//
//	It is NOT the data — it's a window onto a contiguous array somewhere.
//
// WHY:  append() may or may not allocate a new array. When it doesn't, two
//
//	slices can secretly share storage and writes through one corrupt the
//	other. This is the most famous Go footgun.
//
// ANALOGY: A backing array is a long shelf. A slice is a "from box 2 to box 5"
//
//	sticky note pointing at that shelf. Copy the sticky note and both
//	notes point at the SAME shelf — rearrange boxes via one note and the
//	other note sees the change.
//
// JS: JS arrays auto-grow and Array.slice() always returns a fresh copy, so
//
//	this aliasing bug doesn't exist there. In Go, slicing shares memory.
package main

import "fmt"

func main() {
	fmt.Println("=== Slice Internals ===")

	// --- 1. len vs cap, and append growth ---
	// len = how many elements you can index; cap = room before a new array is needed.
	s := make([]int, 0, 2) // len 0, cap 2
	fmt.Printf("start:        len=%d cap=%d\n", len(s), cap(s))

	prevCap := cap(s)
	for i := 0; i < 6; i++ {
		s = append(s, i)
		if cap(s) != prevCap {
			fmt.Printf("after append %d: len=%d cap=%d  <- GREW (new backing array)\n",
				i, len(s), cap(s))
			prevCap = cap(s)
		} else {
			fmt.Printf("after append %d: len=%d cap=%d\n", i, len(s), cap(s))
		}
	}
	// Growth is amortized (often roughly doubling for small slices), so N appends
	// cost O(N) total, not O(N^2). The exact factor is an implementation detail.

	// --- 2. THE ALIASING BUG: sub-slices share the backing array ---
	fmt.Println("\n--- shared backing array gotcha ---")
	base := []int{10, 20, 30, 40, 50}
	view := base[1:3] // view = [20 30], len=2, but cap reaches to end of base!
	fmt.Printf("base=%v  view=%v  (len=%d cap=%d)\n", base, view, len(view), cap(view))

	// Writing into view writes into base — same shelf.
	view[0] = 999
	fmt.Printf("after view[0]=999 -> base=%v  view=%v  (base[1] changed!)\n", base, view)

	// Even nastier: append into view that has spare cap OVERWRITES base[3].
	view = append(view, 7777) // len 2 -> 3, still within cap, no new array
	fmt.Printf("after append into view -> base=%v  view=%v  (base[3] clobbered!)\n", base, view)

	// --- 3. THE FIX: force a copy so writes are independent ---
	fmt.Println("\n--- the fix: copy / 3-index slice ---")
	base2 := []int{10, 20, 30, 40, 50}

	// Option A: explicit copy into a fresh slice.
	safe := make([]int, 2)
	copy(safe, base2[1:3])
	safe[0] = 999
	fmt.Printf("explicit copy -> base2=%v  safe=%v  (base2 untouched)\n", base2, safe)

	// Option B: full (3-index) slice expression caps len==cap, so the next append
	// is FORCED to allocate a new array instead of writing into base2.
	limited := base2[1:3:3] // low:high:max -> cap = max-low = 2
	fmt.Printf("3-index slice -> len=%d cap=%d\n", len(limited), cap(limited))
	limited = append(limited, 7777) // cap full -> new array, base2 safe
	fmt.Printf("after append -> base2=%v  limited=%v  (base2 safe)\n", base2, limited)

	// --- 4. nil slice is a valid, usable zero value ---
	var z []int      // nil, len 0, cap 0
	z = append(z, 1) // appending to nil is fine
	fmt.Printf("\nnil-slice append works: %v (zero value is ready to use)\n", z)

	fmt.Println("\nRule: if you slice then write/append, assume aliasing —")
	fmt.Println("copy() or use s[a:b:b] when you need independence.")
}
