// Topic 13: Maps
//
// WHAT: A map is an unordered collection of key->value pairs with fast lookup,
// declared `map[KeyType]ValueType`.
//
// WHY IT EXISTS: The go-to structure for associative data (lookups, counting,
// sets). O(1)-ish access by key.
//
// ANALOGY: A coat check: you hand over a ticket (key) and get back your coat
// (value). Tickets are unique; the order coats hang in is irrelevant.
//
// JS: like a plain object used as a dictionary, or better, the Map class.
// Keys are strongly typed in Go, and reading a missing key returns the value
// type's ZERO value (not undefined).
package main

import (
	"fmt"
	"sort"
)

func main() {
	// Create with make (or a literal). Writing to a NIL map panics, so init it.
	ages := make(map[string]int)
	ages["Ada"] = 36
	ages["Grace"] = 45
	fmt.Println("ages:", ages)

	// Map literal.
	colors := map[string]string{
		"red":   "#ff0000",
		"green": "#00ff00",
	}
	fmt.Println("red hex:", colors["red"])

	// MISSING KEY returns the value type's zero value — NOT an error/undefined.
	fmt.Println("missing key 'blue':", colors["blue"]) // "" (empty string)

	// COMMA-OK idiom: distinguish "present but zero" from "absent".
	if v, ok := ages["Bob"]; ok {
		fmt.Println("Bob is", v)
	} else {
		fmt.Println("Bob not found (ok =", ok, ")")
	}
	ages["Newborn"] = 0
	v, ok := ages["Newborn"]
	fmt.Printf("Newborn -> value=%d ok=%t (zero but present)\n", v, ok)

	// delete removes a key (no-op if absent).
	delete(ages, "Grace")
	fmt.Println("after delete Grace:", ages)

	// Counting words: a classic map use. Missing keys start at zero, so ++
	// just works on first sight.
	words := []string{"go", "js", "go", "go", "js"}
	counts := map[string]int{}
	for _, w := range words {
		counts[w]++
	}
	fmt.Println("counts:", counts)

	// ITERATION ORDER IS RANDOM by design. To print deterministically,
	// collect keys and sort them.
	keys := make([]string, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Printf("%s -> %d\n", k, counts[k])
	}

	// A map as a SET: use map[T]bool or map[T]struct{} (zero-byte value).
	seen := map[int]struct{}{}
	for _, n := range []int{1, 2, 2, 3, 3, 3} {
		seen[n] = struct{}{}
	}
	fmt.Println("unique count:", len(seen)) // 3

	// COMMON MISTAKE: writing to a nil map.
	// var m map[string]int
	// m["x"] = 1 // PANIC: assignment to entry in nil map. Use make first.
}
