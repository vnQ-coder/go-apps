// Package table_driven demonstrates the single most idiomatic testing pattern
// in Go: the TABLE-DRIVEN TEST.
//
// WHAT: Instead of writing one test function per case, you build a SLICE of
// little structs — each row holds an input and the expected output — then loop
// over them, running one subtest per row.
//
// WHY: Adding a new case is a one-line change (add a row), not a new function.
// The cases line up visually so the "what changes between rows" is obvious, and
// every row gets its own named subtest so failures point at the exact case.
//
// ANALOGY: A spreadsheet. Each row is one scenario; the columns are
// "input" and "expected". You read down the column to compare scenarios at a
// glance instead of hunting through scattered functions.
//
// JS: In Jest/Vitest you'd reach for `it.each` / `test.each`:
//
//	it.each([
//	  ['negative', -5, 'negative'],
//	  ['zero',      0, 'zero'],
//	])('%s', (name, in, want) => expect(classify(in)).toBe(want));
//
// Go's table-driven test is the hand-rolled, type-safe equivalent of `it.each`.
package table_driven

// Classify is our "code under test" — a tiny pure function. Pure functions
// (output depends only on input, no side effects) are the easiest things to
// table-test because each row is fully described by (in, want).
func Classify(n int) string {
	switch {
	case n < 0:
		return "negative"
	case n == 0:
		return "zero"
	case n%2 == 0:
		return "positive-even"
	default:
		return "positive-odd"
	}
}
