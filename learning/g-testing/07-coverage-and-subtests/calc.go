// Package calc demonstrates two final ideas: measuring COVERAGE, and running
// SUBTESTS IN PARALLEL with t.Parallel().
//
// The code under test has a couple of branches on purpose so coverage has
// something to measure (the "untested branch" lights up red without a case).
package calc

import "errors"

var ErrDivideByZero = errors.New("divide by zero")

// Div returns a/b, or an error on division by zero. Two branches => coverage
// meaningfully distinguishes "tested both paths" from "only tested the happy one".
func Div(a, b int) (int, error) {
	if b == 0 {
		return 0, ErrDivideByZero
	}
	return a / b, nil
}

// Abs has two branches too — a handy second function to show coverage summing
// across a package.
func Abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
