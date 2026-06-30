// Topic 05: Maps Internals and Caveats
//
// WHAT: Go's map is a hash table. Its three teaching-critical behaviors:
//
//	(1) iteration order is RANDOMIZED on purpose, (2) reads use the
//	"comma-ok" idiom to distinguish "missing" from "zero", and (3) you
//	CANNOT take the address of a map element.
//
// WHY:  These rules trip up people coming from languages where map order is
//
//	insertion-stable (JS) and where any field is addressable. Knowing them
//	prevents flaky tests and confusing compile errors.
//
// ANALOGY: A map is a coat-check room. You hand over a ticket (key) and get your
//
//	coat (value). The room makes no promise about the ORDER it walks the
//	racks when you ask "show me everything" — and it won't let you nail
//	a coat to a fixed peg (no stable address), because it may reshuffle
//	the racks (rehash) as more coats arrive.
//
// JS: JS objects/Maps preserve insertion order; Go maps deliberately do NOT.
//
//	JS `obj.x` returns undefined for missing keys; Go returns the ZERO value,
//	so you need comma-ok to tell "absent" from "present-but-zero".
package main

import (
	"fmt"
	"sort"
)

type Point struct{ X, Y int }

func main() {
	fmt.Println("=== Maps Internals and Caveats ===")

	// --- 1. Iteration order is randomized each run/loop ---
	m := map[string]int{"a": 1, "b": 2, "c": 3, "d": 4}
	fmt.Println("--- iteration order is intentionally random ---")
	for pass := 1; pass <= 2; pass++ {
		order := make([]string, 0, len(m))
		for k := range m {
			order = append(order, k)
		}
		fmt.Printf("pass %d range order: %v\n", pass, order)
	}
	// Why random? To stop code from accidentally depending on a particular order.
	// DETERMINISTIC FIX: collect keys, sort them, iterate the sorted slice.
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	fmt.Printf("sorted (stable) order: %v  <- do this when order matters\n", keys)

	// --- 2. comma-ok: missing key vs zero value ---
	fmt.Println("\n--- comma-ok idiom ---")
	scores := map[string]int{"alice": 0} // alice present but her score IS zero
	v1 := scores["alice"]                // 0
	v2 := scores["bob"]                  // also 0 — but bob isn't in the map!
	fmt.Printf("plain read: scores[alice]=%d scores[bob]=%d  (can't tell them apart)\n", v1, v2)

	if val, ok := scores["alice"]; ok {
		fmt.Printf("comma-ok: alice present, value=%d\n", val)
	}
	if _, ok := scores["bob"]; !ok {
		fmt.Println("comma-ok: bob is ABSENT (ok==false) — now we know the difference")
	}

	// --- 3. You CANNOT take the address of a map element ---
	fmt.Println("\n--- can't address a map element ---")
	pts := map[string]Point{"p": {X: 1, Y: 2}}
	// pts["p"].X = 99      // COMPILE ERROR: cannot assign to struct field of map element
	// addr := &pts["p"]    // COMPILE ERROR: cannot take address of map element
	// WHY: a map may rehash and MOVE elements in memory, so any address could
	//      instantly dangle. Go forbids it at compile time.
	// FIX: read the whole value out, modify the copy, write it back.
	tmp := pts["p"]
	tmp.X = 99
	pts["p"] = tmp
	fmt.Printf("read-modify-write: pts[p] = %+v\n", pts["p"])

	// --- 4. nil map: reads are OK, writes PANIC ---
	fmt.Println("\n--- nil map caveat ---")
	var nm map[string]int                                            // nil map (zero value)
	fmt.Printf("read from nil map is safe: nm[\"x\"]=%d\n", nm["x"]) // 0, no panic
	// nm["x"] = 1          // would PANIC: assignment to entry in nil map
	nm = make(map[string]int) // must make() before writing
	nm["x"] = 1
	fmt.Printf("after make + write: nm[\"x\"]=%d\n", nm["x"])

	fmt.Println("\nRules: don't rely on order; use comma-ok; read-modify-write struct values; make() before writing.")
}
