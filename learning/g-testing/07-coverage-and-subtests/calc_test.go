package calc

import (
	"errors"
	"testing"
)

// ===========================================================================
// COVERAGE — how much of your code the tests actually execute.
//
// HOW TO RUN:
//   go test -cover ./g-testing/07-coverage-and-subtests
//       prints e.g.  "coverage: 100.0% of statements"
//   go test -coverprofile=cover.out ./g-testing/07-coverage-and-subtests
//   go tool cover -html=cover.out
//       opens a browser view: GREEN = executed, RED = never run. Red lines are
//       your "we never tested this path" hot-spots (e.g. the divide-by-zero
//       branch if you forgot a case).
//
// WHAT IT MEANS: coverage measures which STATEMENTS ran, not whether your
// assertions are meaningful. 100% coverage with weak assertions still misses
// bugs. Treat it as a "what did I forget to exercise" radar, not a quality score.
//
// JS: mirrors `jest --coverage` / `vitest --coverage` (Istanbul) — same caveat
//     there: a coverage % is a floor on thoroughness, not a proof of correctness.
//
// The cases below intentionally hit BOTH branches of Div and Abs so this package
// reports 100% — flip a case off and watch the % drop.
// ===========================================================================

func TestDiv(t *testing.T) {
	tests := []struct {
		name    string
		a, b    int
		want    int
		wantErr error
	}{
		{name: "exact", a: 6, b: 2, want: 3},
		{name: "truncates", a: 7, b: 2, want: 3}, // integer division
		{name: "divide by zero", a: 1, b: 0, wantErr: ErrDivideByZero},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Div(tt.a, tt.b)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("Div(%d,%d) err = %v, want %v", tt.a, tt.b, err, tt.wantErr)
			}
			if tt.wantErr == nil && got != tt.want {
				t.Errorf("Div(%d,%d) = %d, want %d", tt.a, tt.b, got, tt.want)
			}
		})
	}
}

// ===========================================================================
// PARALLEL SUBTESTS — t.Parallel().
//
// WHAT: calling t.Parallel() inside a subtest signals "this one can run
// concurrently with other parallel subtests." The runner pauses such subtests,
// launches the whole batch together, and waits for all to finish.
//
// WHY: independent, slowish cases (network mocks, sleeps, CPU work) finish in
// wall-clock max(time) instead of sum(time).
//
// THE FAMOUS GOTCHA (Go <=1.21): the loop-variable capture trap. Each parallel
// closure must bind its OWN copy of the row, or all goroutines race on the same
// `tt`. In Go 1.22+ each loop iteration gets a fresh `tt` automatically, so the
// classic `tt := tt` shadow line is no longer required — but it's harmless and
// you'll still see it in older code. (This module is Go 1.26, so it's safe.)
//
// REQUIREMENT: a parallel test must NOT use t.Setenv (mutating global env while
// running concurrently is unsafe — the framework will reject that combination).
//
// JS: Vitest runs test FILES in parallel by default and offers `test.concurrent`
//     for concurrent cases within a file — t.Parallel() is the per-case opt-in
//     analogue.
// ===========================================================================

func TestAbs_Parallel(t *testing.T) {
	tests := []struct {
		name string
		in   int
		want int
	}{
		{name: "negative", in: -5, want: 5},
		{name: "zero", in: 0, want: 0},
		{name: "positive", in: 9, want: 9},
	}
	for _, tt := range tests {
		// In Go 1.22+ this re-binding is unnecessary, but shown to teach the
		// historical pitfall. It's a no-op for correctness here.
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel() // mark this subtest to run alongside its siblings
			if got := Abs(tt.in); got != tt.want {
				t.Errorf("Abs(%d) = %d, want %d", tt.in, got, tt.want)
			}
		})
	}
}
