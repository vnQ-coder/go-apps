// Package fuzzparse demonstrates FUZZING — letting the test framework generate
// thousands of random/edge-case inputs to hunt for crashes and property
// violations you'd never think to write by hand.
//
// We fuzz a tiny escaped-field codec and test a ROUND-TRIP PROPERTY:
//
//	Decode(Encode(s)) == s   for ALL strings s.
//
// Round-trip ("encode then decode returns the original") is a classic, powerful
// fuzz target: it doesn't need a precomputed expected output, just an invariant
// that must always hold.
package fuzzparse

import "strings"

// Encode escapes a single field so it can be stored in a comma-separated line
// without its own commas/backslashes being ambiguous.
//
//	'\' -> '\\'   and   ',' -> '\,'
//
// Order matters: escape the escape char FIRST, or you'd double-escape.
func Encode(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case ',':
			b.WriteString(`\,`)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Decode reverses Encode. A backslash means "take the next byte literally".
// A trailing lone backslash is treated as a literal backslash (defensive).
func Decode(s string) string {
	var b strings.Builder
	runes := []rune(s)
	for i := 0; i < len(runes); i++ {
		if runes[i] == '\\' && i+1 < len(runes) {
			i++ // skip the backslash, emit the escaped rune verbatim
			b.WriteRune(runes[i])
			continue
		}
		b.WriteRune(runes[i])
	}
	return b.String()
}
