package bench

import (
	"testing"
)

// First, a normal correctness test. A benchmark only measures speed — it does
// NOT check the answer is right. Always keep a correctness test alongside, or a
// blazing-fast wrong implementation will "win".
func TestJoinersAgree(t *testing.T) {
	in := []string{"a", "b", "c", "d"}
	if JoinPlus(in) != "abcd" || JoinBuilder(in) != "abcd" {
		t.Fatal("joiners produced wrong output")
	}
}

// ===========================================================================
// BENCHMARKS: func BenchmarkXxx(b *testing.B).
//
// WHAT: The framework calls your loop b.N times, AUTOMATICALLY choosing N until
// the run lasts long enough to time reliably. You must loop exactly b.N times —
// you do NOT pick N yourself.
//
// REPORTED: ns/op (nanoseconds per operation). Add b.ReportAllocs() (or run with
// -benchmem) to also see B/op (bytes allocated) and allocs/op. Allocations are
// often the real story — JoinPlus allocates a new string every iteration.
//
// HOW TO RUN:  go test -bench=. ./g-testing/05-benchmarks
//   -bench=.            run all benchmarks (regex; '.' matches everything)
//   -benchmem          include memory stats
//   -benchtime=10x     run each benchmark exactly 10 iterations (deterministic)
//   -benchtime=2s      or run each for ~2 seconds
//
// JS: there's no benchmarking in Jest/Vitest core. The analogue is a separate
//     tool like benchmark.js / tinybench. Go folds it into the test runner.
// ===========================================================================

// setup builds the input ONCE, outside the timed loop, so we measure joining,
// not slice construction.
func benchInput() []string {
	parts := make([]string, 1000)
	for i := range parts {
		parts[i] = "x"
	}
	return parts
}

func BenchmarkJoinPlus(b *testing.B) {
	parts := benchInput()

	// CRUCIAL: reset the timer AFTER setup so the input-building time above is
	// not charged against this benchmark. Without ResetTimer, slow setup would
	// pollute the ns/op number.
	b.ResetTimer()
	b.ReportAllocs() // show B/op and allocs/op without needing -benchmem

	for i := 0; i < b.N; i++ {
		// The result is assigned to a package-private sink to stop the compiler
		// from optimising the whole call away as "dead code" (it has no other
		// observable effect). This is the standard benchmark guard.
		sink = JoinPlus(parts)
	}
}

func BenchmarkJoinBuilder(b *testing.B) {
	parts := benchInput()
	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		sink = JoinBuilder(parts)
	}
}

// sink prevents dead-code elimination of the benchmarked calls. Package-level so
// the compiler can't prove it's unused.
var sink string
