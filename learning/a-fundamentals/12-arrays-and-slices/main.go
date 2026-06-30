// Topic 12: Arrays & Slices
//
// WHAT: An ARRAY has a fixed length baked into its type ([3]int). A SLICE is a
// flexible, growable view over an underlying array ([]int) — what you use 99%
// of the time.
//
// WHY IT EXISTS: Arrays give fixed-size value semantics; slices give the
// dynamic "list" you actually want, with cheap sub-views and append-growth.
//
// ANALOGY: The underlying array is a long shelf of fixed slots. A slice is a
// labeled window onto a stretch of that shelf: a start, a length, and a
// capacity (how far the window could grow without moving).
//
// JS: a slice behaves like a JS Array (push via append, slice via [a:b]) but
// with sharing/aliasing surprises because slices share backing storage.
package main

import "fmt"

func main() {
	// ARRAY: length is part of the type. [3]int and [4]int are different types.
	var arr [3]int
	arr[0] = 10
	fmt.Println("array:", arr, "len:", len(arr)) // [10 0 0] len: 3
	// Arrays are VALUES: copying copies all elements.
	cp := arr
	cp[0] = 99
	fmt.Println("arr unchanged after copy:", arr[0]) // 10

	// SLICE: no length in the type. Create with a literal or make.
	nums := []int{1, 2, 3}
	fmt.Printf("slice=%v len=%d cap=%d\n", nums, len(nums), cap(nums))

	// append may GROW the slice, reallocating the backing array when needed.
	// JS: like Array.push. Always assign the result back to the slice!
	nums = append(nums, 4, 5)
	fmt.Println("after append:", nums)

	// make([]T, len, cap) pre-allocates. Good when you know the size.
	buf := make([]int, 0, 4)
	for i := 1; i <= 4; i++ {
		buf = append(buf, i*i)
	}
	fmt.Println("squares:", buf)

	// SLICING: s[low:high] -> elements [low, high). Shares backing storage!
	full := []int{0, 1, 2, 3, 4}
	mid := full[1:4] // {1,2,3}
	fmt.Println("mid:", mid)

	// ALIASING GOTCHA: writing through a sub-slice mutates the original,
	// because they share the same backing array.
	mid[0] = 100
	fmt.Println("full after mid[0]=100:", full) // [0 100 2 3 4]  <-- shared!
	// To get an independent copy, use copy() or append to a fresh slice.
	indep := make([]int, len(mid))
	copy(indep, mid)
	indep[0] = -1
	fmt.Println("indep:", indep, "| mid unaffected:", mid)

	// COMMON MISTAKE: ignoring append's return value.
	// append(nums, 9)            // result discarded — nums unchanged
	// nums = append(nums, 9)     // correct

	// Iterate with range. Use _ to ignore the index.
	for i, v := range buf {
		fmt.Printf("buf[%d]=%d\n", i, v)
	}

	// A nil slice is valid: len 0, ready to append. No need to pre-init.
	var empty []int
	fmt.Println("nil slice len:", len(empty), "is nil:", empty == nil)
	empty = append(empty, 1) // works fine
	fmt.Println("after append to nil:", empty)
}
