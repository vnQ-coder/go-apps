// Topic 16: panic & recover
//
// WHAT: `panic` aborts normal flow and starts unwinding the stack, running
// deferred calls as it goes. `recover` (only useful inside a deferred func)
// stops that unwinding and lets the program continue.
//
// WHY IT EXISTS: panic is for TRULY exceptional, programmer-level failures
// (impossible states, bugs) — not for ordinary errors. recover lets a boundary
// (like a server request handler) survive an unexpected panic.
//
// ANALOGY: panic is pulling the fire alarm — everyone evacuates (defers run).
// recover is a fire warden at the door who can catch you and say "false alarm,
// carry on" before you actually leave the building.
//
// JS: panic ~ throw, recover ~ catch. BUT in Go this is reserved for bugs;
// expected failures use returned error values (see topic 15), not panics.
package main

import "fmt"

func main() {
	fmt.Println("=== expected errors use values, NOT panic ===")
	if _, err := safeDivide(10, 0); err != nil {
		fmt.Println("handled cleanly:", err)
	}

	fmt.Println("\n=== recover turns a panic into an error ===")
	err := guarded(func() {
		panic("something impossible happened")
	})
	fmt.Println("guarded returned err:", err)
	fmt.Println("program continues normally after recover")

	fmt.Println("\n=== runtime panics can be recovered too ===")
	err = guarded(func() {
		var s []int
		_ = s[5] // index out of range -> runtime panic
	})
	fmt.Println("recovered runtime panic:", err)
}

// PREFERRED: ordinary, expected failure returns an error value.
func safeDivide(a, b int) (int, error) {
	if b == 0 {
		return 0, fmt.Errorf("cannot divide %d by zero", a)
	}
	return a / b, nil
}

// guarded runs fn and converts any panic into a returned error.
// This is the standard "recovery boundary" pattern. recover() only works
// when called DIRECTLY inside a deferred function.
func guarded(fn func()) (err error) { // named return so defer can set it
	defer func() {
		if r := recover(); r != nil {
			// r is whatever was passed to panic() (an `any`).
			err = fmt.Errorf("recovered from panic: %v", r)
		}
	}()
	fn()
	return nil // reached only if fn did not panic
}

// COMMON MISTAKE: calling recover() outside a deferred function does nothing.
//   func bad() { recover() /* returns nil, catches nothing */ }
// recover must run during stack unwinding, i.e. inside a defer.
