// Topic 06: Zero Values & Struct Layout
//
// WHAT: Every Go type has a ZERO VALUE it gets when declared without an
//
//	initializer. Many are immediately usable (no constructor needed). Also,
//	struct fields are laid out in memory in declaration order, and the
//	compiler inserts PADDING to satisfy alignment — so field ORDER affects
//	the struct's size.
//
// WHY:  "Make the zero value useful" is core Go design (sync.Mutex, bytes.Buffer
//
//	work at zero value). And field ordering can shrink hot structs, saving
//	memory and improving cache behavior in large slices of structs.
//
// ANALOGY: Zero value = a brand-new appliance that already works out of the box
//
//	at its default setting. Struct padding = packing a suitcase: items
//	must sit on shelf boundaries; pack big-to-small and you waste less
//	space than small-big-small, which leaves awkward gaps.
//
// JS: JS has no zero value — uninitialized is `undefined`, and you can't "use"
//
//	undefined as a working object. JS also has no struct layout/alignment to
//	reason about; objects are dynamic hash maps.
package main

import (
	"fmt"
	"strings"
	"unsafe"
)

// Zero values are usable here: an empty Inbox has a nil slice (range-able) and
// a "" string. No constructor required.
type Inbox struct {
	Owner    string   // zero: ""
	Messages []string // zero: nil slice (len 0, append works)
	Unread   int      // zero: 0
	Active   bool     // zero: false
}

// BAD layout: alternating small/large fields force padding gaps.
// bool(1) + pad(7) + int64(8) + bool(1) + pad(7) + int64(8) = 32 bytes.
type Bad struct {
	A bool  // 1 byte, then 7 bytes padding to align the int64
	B int64 // 8 bytes
	C bool  // 1 byte, then 7 bytes padding
	D int64 // 8 bytes
}

// GOOD layout: group the 8-byte fields, then the small ones. The two bools pack
// together and only the tail needs padding. Same fields, smaller struct.
type Good struct {
	B int64 // 8
	D int64 // 8
	A bool  // 1
	C bool  // 1, then 6 bytes tail padding -> 24 bytes total
}

func main() {
	fmt.Println("=== Zero Values & Struct Layout ===")

	// --- 1. Zero values are ready to use ---
	var ib Inbox // no initialization at all
	fmt.Printf("zero Inbox: %+v\n", ib)
	// nil Messages slice is safe to range and append:
	for range ib.Messages {
		fmt.Println("  (no messages — loop body never runs)")
	}
	ib.Messages = append(ib.Messages, "hello") // appending to nil works
	fmt.Printf("after append to nil slice: %+v\n", ib)

	// Standard-library examples of "useful zero value":
	var sb strings.Builder // ready to use, no make/new needed
	sb.WriteString("zero-value Builder works")
	fmt.Printf("strings.Builder at zero value: %q\n", sb.String())

	// --- 2. Struct field ordering changes size ---
	fmt.Println("\n--- field ordering & alignment ---")
	fmt.Printf("sizeof(Bad)  = %d bytes  (alternating small/large -> padding gaps)\n", unsafe.Sizeof(Bad{}))
	fmt.Printf("sizeof(Good) = %d bytes  (grouped large-then-small -> tighter)\n", unsafe.Sizeof(Good{}))
	fmt.Println("Same 4 fields, fewer bytes — multiply across a million-element slice and it matters.")

	// --- 3. Field offsets make the padding visible ---
	fmt.Println("\n--- offsets reveal the gaps ---")
	var b Bad
	fmt.Printf("Bad.A offset=%d  Bad.B offset=%d (jumped past 7 padding bytes)\n",
		unsafe.Offsetof(b.A), unsafe.Offsetof(b.B))
	var g Good
	fmt.Printf("Good.A offset=%d Good.C offset=%d (bools packed adjacent)\n",
		unsafe.Offsetof(g.A), unsafe.Offsetof(g.C))

	fmt.Println("\nRules: lean on zero values (skip needless constructors);")
	fmt.Println("for hot/large structs, order fields big-to-small to cut padding.")
}
