// Topic 05: Control Flow (if / for / switch — there is NO `while`)
//
// WHAT: How Go branches and loops. Go deliberately has ONE loop keyword `for`
// (it covers while, do-while, infinite, and range loops) plus `if` and a very
// flexible `switch`.
//
// WHY IT EXISTS: Fewer keywords = fewer ways to do the same thing = simpler,
// more uniform code. `for` is general enough to need no `while`.
//
// ANALOGY: `for` is a Swiss-army loop — one tool, several blades.
//
// JS: `for`, `while`, `do-while`, `switch` all exist separately. In Go they
// collapse into `for` + `switch`.
package main

import "fmt"

func main() {
	// ---- if ----
	// Parens are NOT used around the condition; braces are REQUIRED.
	x := 7
	if x%2 == 0 {
		fmt.Println(x, "is even")
	} else {
		fmt.Println(x, "is odd")
	}

	// `if` with an init statement: `y` is scoped to the if/else only.
	// JS: no direct equivalent; this keeps scratch variables local.
	if y := x * x; y > 40 {
		fmt.Println("x squared", y, "exceeds 40")
	}

	// ---- for as a classic counter loop ----
	for i := 0; i < 3; i++ {
		fmt.Println("count:", i)
	}

	// ---- for as a "while" loop (no `while` keyword exists) ----
	n := 1
	for n < 100 { // condition-only for == while
		n *= 2
	}
	fmt.Println("first power of 2 >= 100:", n)

	// ---- for as an infinite loop with break ----
	sum := 0
	for { // no condition == infinite loop
		sum++
		if sum >= 5 {
			break // exit the loop
		}
	}
	fmt.Println("broke at sum:", sum)

	// `continue` skips to the next iteration.
	for i := 0; i < 5; i++ {
		if i%2 == 0 {
			continue // skip evens
		}
		fmt.Println("odd:", i)
	}

	// ---- for ... range over a slice (index, value) ----
	for idx, letter := range []string{"a", "b", "c"} {
		fmt.Printf("idx=%d letter=%s\n", idx, letter)
	}

	// ---- switch ----
	// Go's switch does NOT fall through by default (no `break` needed).
	// JS: every case needs `break` or it falls through. Go is the opposite.
	grade := 85
	switch {
	case grade >= 90:
		fmt.Println("A")
	case grade >= 80:
		fmt.Println("B") // matches; stops here automatically
	default:
		fmt.Println("C or below")
	}

	// switch on a value, with multiple values per case.
	switch day := "Sat"; day {
	case "Sat", "Sun":
		fmt.Println("weekend")
	default:
		fmt.Println("weekday")
		// Use explicit `fallthrough` if you WANT JS-style fall-through.
	}
}
