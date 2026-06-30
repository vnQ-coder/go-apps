// Topic 02: Variables, Constants & Zero Values
//
// WHAT: How to declare values that can change (variables) and values that
// can't (constants), and what an uninitialized variable holds (its zero value).
//
// WHY IT EXISTS: Go is statically typed, so every value has a known type at
// compile time. Zero values mean a declared variable is ALWAYS usable — never
// `undefined`. This kills a whole class of bugs.
//
// ANALOGY: Declaring a variable is like reserving a labeled box. In Go the box
// is never empty/garbage: a fresh int box already contains 0, a string box "".
//
// JS: `let`/`const` + `undefined`. Go has no `undefined` and no `null` for
// value types — the "empty" state is a typed zero value.
package main

import "fmt"

// Package-level constants. `const` values are fixed at compile time.
const Pi = 3.14159             // untyped constant: adapts to context where used
const AppName string = "learn" // typed constant

func main() {
	// 1) Full declaration with explicit type.
	var count int = 5
	// 2) Type inferred from the value.
	var name = "Ada"
	// 3) Short declaration `:=` (only usable INSIDE functions).
	// JS: like `let x = ...` but the type is locked in forever.
	city := "Lahore"
	fmt.Println(count, name, city)

	// ZERO VALUES: declare without assigning -> you get the type's zero value.
	var (
		i int     // 0
		f float64 // 0
		b bool    // false
		s string  // "" (empty, NOT nil/undefined)
		p *int    // nil (pointers, slices, maps, funcs, chans, interfaces)
	)
	fmt.Printf("zero values -> int:%d float:%g bool:%t string:%q ptr:%v\n", i, f, b, s, p)

	// Constants are great for things that must never change.
	fmt.Printf("%s uses Pi=%g\n", AppName, Pi)

	// COMMON MISTAKE #1: `:=` re-declaring in the SAME scope is an error.
	// city := "Karachi" // ERROR: no new variables on left side of :=
	// Use plain `=` to reassign:
	city = "Karachi"
	fmt.Println("reassigned city:", city)

	// COMMON MISTAKE #2: declaring a variable you never use.
	// var unused int // ERROR: declared and not used
	// JS would only lint-warn; Go refuses to compile. (Constants are exempt.)

	// Type safety: you cannot mix types implicitly.
	var apples int = 3
	var ratio float64 = 1.5
	// total := apples + ratio // ERROR: mismatched types int and float64
	total := float64(apples) + ratio // explicit conversion required
	fmt.Printf("explicit conversion total = %g\n", total)
	// JS: `3 + 1.5` just works (all numbers are float64). Go makes you convert.
}
