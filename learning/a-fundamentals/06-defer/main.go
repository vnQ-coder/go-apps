// Topic 06: defer
//
// WHAT: `defer` schedules a function call to run when the SURROUNDING function
// returns — no matter how it returns (normal return or panic).
//
// WHY IT EXISTS: It keeps cleanup code (closing files, unlocking mutexes)
// right next to the acquisition code, so you can't forget it and it runs even
// on error paths.
//
// ANALOGY: defer is a sticky note that says "before you leave the room, turn
// off the lights." You write it the moment you turn the lights ON.
//
// JS: closest is `try { ... } finally { ... }`, but defer attaches to the
// resource at acquisition time instead of wrapping a big block.
package main

import "fmt"

func main() {
	// Deferred calls run in LIFO (last-in, first-out) order — like a stack.
	fmt.Println("start")
	defer fmt.Println("deferred 1 (runs LAST)")
	defer fmt.Println("deferred 2")
	defer fmt.Println("deferred 3 (runs FIRST of the defers)")
	fmt.Println("end of main body")
	// Output order: start, end of main body, deferred 3, 2, 1.

	fmt.Println("---")
	demoCleanup()
	fmt.Println("---")
	fmt.Println("loop-of-defers result:", argEvaluation())
}

// Typical real-world shape: acquire a resource, immediately defer its release.
func demoCleanup() {
	fmt.Println("opening resource")
	defer fmt.Println("closing resource (always runs)") // pairs with the open
	fmt.Println("using resource")
	// Even if we returned early or panicked here, the close still runs.
}

// SUBTLE POINT: deferred ARGUMENTS are evaluated when `defer` is reached,
// but the CALL happens at function exit.
func argEvaluation() int {
	x := 1
	defer fmt.Println("deferred saw x =", x) // captures x==1 NOW, prints later
	x = 99
	// COMMON MISTAKE: expecting the line above to print 99. It prints 1,
	// because the argument was evaluated when defer was scheduled.
	//
	// If you DO want the latest value, defer a closure that reads x at exit:
	defer func() { fmt.Println("closure saw x =", x) }() // prints 99
	return x
}
