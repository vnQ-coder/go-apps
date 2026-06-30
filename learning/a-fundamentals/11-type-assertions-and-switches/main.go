// Topic 11: Type Assertions & Type Switches
//
// WHAT: When you hold an interface value, a type ASSERTION pulls out the
// concrete type: `v, ok := i.(Concrete)`. A type SWITCH branches on whatever
// concrete type is inside.
//
// WHY IT EXISTS: Interfaces hide the concrete type; sometimes you need it back
// (e.g. handling a value of unknown type, or testing for an optional behavior).
//
// ANALOGY: An interface value is a wrapped gift. A type assertion is asking
// "is this a book?" — the two-result form tells you yes/no without it
// exploding if you're wrong.
//
// JS: like `typeof x === "string"` / `instanceof`, but Go recovers the exact
// static type so you can use it safely afterward.
package main

import "fmt"

func main() {
	var i any = "hello" // an interface holding a string

	// SAFE assertion: comma-ok form. ok is false instead of panicking.
	if s, ok := i.(string); ok {
		fmt.Println("it's a string of length", len(s))
	}

	// Wrong assertion, comma-ok form -> no panic, zero value + ok=false.
	n, ok := i.(int)
	fmt.Printf("i.(int) -> value=%d ok=%t\n", n, ok) // 0 false

	// COMMON MISTAKE: single-result assertion when you're not sure of the type.
	// bad := i.(int) // PANIC: interface conversion: any is string, not int
	// Only use the single-result form when you're CERTAIN of the type.
	sure := i.(string) // safe: we know it's a string
	fmt.Println("certain assertion:", sure)

	// TYPE SWITCH: branch on the dynamic type. `v` is typed within each case.
	describe(42)
	describe("go")
	describe(3.14)
	describe(true)
	describe([]int{1, 2, 3})
}

func describe(i any) {
	switch v := i.(type) { // special `.(type)` only valid in a type switch
	case int:
		fmt.Printf("int: %d doubled is %d\n", v, v*2)
	case string:
		fmt.Printf("string: %q has %d chars\n", v, len(v))
	case float64:
		fmt.Printf("float64: %.2f\n", v)
	case bool:
		fmt.Printf("bool: %t\n", v)
	default:
		// v keeps its interface type here (the original `any`).
		fmt.Printf("unhandled type %T with value %v\n", v, v)
	}
}
