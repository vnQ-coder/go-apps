// Topic 15: Errors (values, %w wrapping, sentinels, errors.Is / errors.As)
//
// WHAT: In Go an error is just a VALUE implementing the `error` interface
// (one method: Error() string). You return errors, you don't throw them.
//
// WHY IT EXISTS: Treating errors as ordinary values makes failure paths
// explicit and composable — you can wrap, inspect, and compare them like any
// data, with no hidden control flow.
//
// ANALOGY: An error is a receipt handed back alongside (or instead of) your
// result. Wrapping with %w staples a new note onto the receipt while keeping
// the original attached, so you can still read what really went wrong.
//
// JS: instead of try/catch + Error objects, Go returns `(value, error)`. %w +
// errors.Is/As are like checking `err.cause` / `instanceof`, but built-in.
package main

import (
	"errors"
	"fmt"
)

// SENTINEL error: a predeclared value callers can compare against.
// JS: like exporting a known Error constant to compare by identity.
var ErrNotFound = errors.New("not found")

// A CUSTOM error type carries structured data, not just a message.
type ValidationError struct {
	Field string
	Msg   string
}

// Implementing Error() makes *ValidationError satisfy the error interface.
func (e *ValidationError) Error() string {
	return fmt.Sprintf("validation failed on %q: %s", e.Field, e.Msg)
}

// lookup returns the sentinel ErrNotFound for missing ids.
func lookup(id int) (string, error) {
	data := map[int]string{1: "Ada", 2: "Grace"}
	name, ok := data[id]
	if !ok {
		return "", ErrNotFound
	}
	return name, nil
}

// fetchUser WRAPS lower-level errors with %w, adding context while preserving
// the original so errors.Is/As can still find it deeper in the chain.
func fetchUser(id int) (string, error) {
	name, err := lookup(id)
	if err != nil {
		return "", fmt.Errorf("fetchUser(%d): %w", id, err) // %w = wrap
	}
	return name, nil
}

func validate(age int) error {
	if age < 0 {
		return &ValidationError{Field: "age", Msg: "must be non-negative"}
	}
	return nil
}

func main() {
	// Happy path.
	if name, err := fetchUser(1); err == nil {
		fmt.Println("found:", name)
	}

	// Wrapped error path.
	_, err := fetchUser(99)
	fmt.Println("raw error:", err) // includes both context and original

	// errors.Is walks the %w chain to test for a specific sentinel.
	// JS: like checking err.cause === ErrNotFound, but recursively.
	if errors.Is(err, ErrNotFound) {
		fmt.Println("errors.Is: yes, it's ErrNotFound (even though wrapped)")
	}

	// Plain `err == ErrNotFound` would be FALSE here, because err is the
	// WRAPPER, not the sentinel itself. Always use errors.Is for wrapped errors.
	fmt.Println("direct == comparison:", err == ErrNotFound) // false

	// errors.As extracts a specific error TYPE from the chain into a variable.
	verr := validate(-3)
	wrapped := fmt.Errorf("creating user: %w", verr)
	var ve *ValidationError
	if errors.As(wrapped, &ve) {
		fmt.Printf("errors.As: got *ValidationError field=%q\n", ve.Field)
	}

	// COMMON MISTAKE: using %v instead of %w when wrapping.
	// fmt.Errorf("...: %v", err) FLATTENS to text — errors.Is/As can no longer
	// see the original. Use %w whenever the cause should remain inspectable.
}
