// Package bench demonstrates Go's built-in BENCHMARKS — measuring how fast (and
// how allocation-heavy) code is, with the same `go test` toolchain.
//
// We compare two ways to concatenate strings so the benchmark tells a real
// story: naive `+=` (quadratic, allocates a new string every iteration) vs
// strings.Builder (amortised, reuses a growing buffer).
package bench

import "strings"

// JoinPlus builds a string by repeated += concatenation.
//
// WHY IT'S SLOW: strings are immutable in Go. Each `out += parts[i]` allocates a
// brand-new string and copies everything so far. For n parts that's O(n^2) bytes
// copied. Looks innocent, scales badly.
func JoinPlus(parts []string) string {
	out := ""
	for _, p := range parts {
		out += p
	}
	return out
}

// JoinBuilder uses strings.Builder, which writes into one growing byte buffer
// and only materialises the final string once. O(n) copying, far fewer allocs.
// This is the idiomatic Go answer and the benchmark will prove why.
func JoinBuilder(parts []string) string {
	var b strings.Builder
	for _, p := range parts {
		b.WriteString(p)
	}
	return b.String()
}
