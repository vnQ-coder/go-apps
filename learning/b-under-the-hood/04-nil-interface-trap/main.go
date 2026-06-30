// Topic 04: The Nil Interface Trap (typed-nil != nil)
//
// WHAT: An interface value is internally a PAIR: (type, value). It equals nil
//
//	ONLY when BOTH halves are nil. A non-nil type with a nil value is a
//	"typed nil" — and it is NOT equal to nil.
//
// WHY:  This causes the single most surprising bug in Go: a function returns a
//
//	nil *error pointer wrapped in the error interface, the caller checks
//	`if err != nil`, and it is unexpectedly TRUE even though "nothing went
//	wrong". Production outages have been traced to exactly this.
//
// ANALOGY: An interface is an addressed envelope. `nil` means a blank envelope —
//
//	no recipient name AND no letter inside. A typed nil is an envelope
//	stamped "From: *MyError" but with no letter inside. It's not blank —
//	it has a sender label — so `envelope == blank` is false.
//
// JS: JS has only one `null`/`undefined`; there's no "type tag" riding along, so
//
//	this trap simply cannot happen. Go's interfaces carry type info, which is
//	powerful but introduces this edge case.
package main

import "fmt"

// A custom error type. Pointer-to-it implements error.
type MyError struct{ msg string }

func (e *MyError) Error() string { return e.msg }

// BUGGY: declares a CONCRETE pointer type, returns it as an interface.
// When p is nil, the returned `error` is (type=*MyError, value=nil) — a typed
// nil — which is NOT equal to the untyped nil.
func doWorkBuggy(fail bool) error {
	var p *MyError // p == nil here, but its TYPE is *MyError
	if fail {
		p = &MyError{msg: "real failure"}
	}
	return p // <-- THE BUG: returns a typed nil when !fail
}

// CORRECT: return the untyped nil literal explicitly on the happy path, so the
// interface gets (type=nil, value=nil) == true nil.
func doWorkCorrect(fail bool) error {
	if fail {
		return &MyError{msg: "real failure"}
	}
	return nil // <-- untyped nil -> a truly-nil interface
}

func main() {
	fmt.Println("=== The Nil Interface Trap ===")

	// --- Demonstrate the bug ---
	errBuggy := doWorkBuggy(false) // we expect "no error"
	fmt.Printf("doWorkBuggy(false): errBuggy == nil ? %v  (we WANTED true)\n", errBuggy == nil)
	fmt.Printf("   underlying: type=%T value=%v\n", errBuggy, errBuggy)
	if errBuggy != nil {
		fmt.Println("   BUG: code thinks an error occurred even though it didn't!")
	}

	// --- Demonstrate the fix ---
	errOK := doWorkCorrect(false)
	fmt.Printf("doWorkCorrect(false): errOK == nil ? %v  (correct)\n", errOK == nil)

	// --- Show the pair model directly ---
	fmt.Println("\n--- the (type, value) pair, made visible ---")
	var rawNil *MyError = nil
	var asInterface error = rawNil
	fmt.Printf("rawNil == nil ?           %v  (concrete pointer compared to nil)\n", rawNil == nil)
	fmt.Printf("asInterface == nil ?      %v  (SAME nil pointer, now boxed in error)\n", asInterface == nil)
	fmt.Println("Same nil pointer: TRUE when compared as *MyError, FALSE when boxed in an interface.")

	// --- The general rule for avoiding it ---
	fmt.Println("\nRules to avoid the trap:")
	fmt.Println(" 1. Never declare a concrete-pointer error var and return it on success.")
	fmt.Println(" 2. On the happy path, `return nil` directly (untyped nil literal).")
	fmt.Println(" 3. If a func's signature returns `error`, don't hand it a typed-nil pointer.")
}
