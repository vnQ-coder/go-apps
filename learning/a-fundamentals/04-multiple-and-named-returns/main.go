// Topic 04: Multiple & Named Returns
//
// WHAT: Go functions can return more than one value, and those returns can be
// given names that act as pre-declared variables inside the function.
//
// WHY IT EXISTS: The dominant Go idiom is `value, err := doThing()`. Multiple
// returns make error handling explicit without exceptions, tuples, or wrapper
// objects.
//
// ANALOGY: A function is a delivery that can hand you BOTH the package AND a
// receipt (the error) in one trip — you check the receipt before using it.
//
// JS: To return multiple things you'd return an array `[v, err]` or object
// `{value, error}` and destructure. Go has this built in.
package main

import (
	"errors"
	"fmt"
)

// Multiple returns: the classic (result, error) pair.
func divide(a, b int) (int, float64) {
	// returns quotient and remainder-as-ratio (toy example)
	return a / b, float64(a%b) / float64(b)
}

// The (value, error) idiom: return a real value OR a non-nil error, never both.
func safeDivide(a, b int) (int, error) {
	if b == 0 {
		return 0, errors.New("division by zero")
	}
	return a / b, nil
}

// NAMED returns: `q` and `r` are declared by the signature. A bare `return`
// returns their current values ("naked return").
func divmod(a, b int) (q, r int) {
	q = a / b
	r = a % b
	return // naked return: returns q, r — readable for SHORT functions only
}

func main() {
	q, ratio := divide(17, 5)
	fmt.Printf("divide(17,5) -> quotient=%d ratio=%.2f\n", q, ratio)

	// Idiomatic error handling: check err FIRST, before using the value.
	if res, err := safeDivide(10, 2); err != nil {
		fmt.Println("error:", err)
	} else {
		fmt.Println("safeDivide(10,2) =", res)
	}

	if _, err := safeDivide(10, 0); err != nil {
		fmt.Println("safeDivide(10,0) error:", err) // -> division by zero
	}

	a, b := divmod(17, 5)
	fmt.Printf("divmod(17,5) -> q=%d r=%d\n", a, b)

	// The blank identifier `_` discards a return you don't care about.
	// JS: like `const [, err] = fn()`.
	_, onlyRatio := divide(9, 4)
	fmt.Printf("ignored quotient, ratio=%.2f\n", onlyRatio)

	// COMMON MISTAKE: using the value before checking err. If safeDivide
	// returned (0, err) you'd silently use 0 as if it were a real answer.
	// ALWAYS branch on err != nil first. There is no exception to "catch".
}
