package fuzzparse

import "testing"

// A normal table test first — concrete examples document expected behaviour and
// catch obvious breakage. Fuzzing complements, never replaces, example tests.
func TestEncodeDecode_Examples(t *testing.T) {
	cases := []string{"", "plain", "a,b", `back\slash`, `mix,\,end`}
	for _, s := range cases {
		t.Run(s, func(t *testing.T) {
			if got := Decode(Encode(s)); got != s {
				t.Errorf("round-trip failed: Decode(Encode(%q)) = %q", s, got)
			}
		})
	}
}

// ===========================================================================
// FUZZING: func FuzzXxx(f *testing.F).
//
// WHAT: You SEED the corpus with f.Add(...) example inputs, then f.Fuzz runs a
// property function against (a) every seed and (b), under `go test -fuzz`,
// against millions of mutated/generated inputs the engine invents.
//
// KEY BEHAVIOUR — and why this PASSES a normal `go test`:
//   - Plain `go test` (no -fuzz flag) runs the fuzz target ONLY against the
//     SEED corpus (the f.Add values + any files in testdata/fuzz). It's
//     deterministic and fast — effectively a table test whose rows are seeds.
//   - `go test -fuzz=FuzzEncodeDecode` switches into generative mode, running
//     forever and writing any crashing input to testdata/fuzz for replay.
//     So: we get a guaranteed-passing test in CI AND an opt-in deep fuzzer.
//
// ANALOGY: seeds are a few sample keys you hand the locksmith; -fuzz mode is the
// locksmith then trying every key shape imaginable to find one that breaks the
// lock (a crash or a violated invariant).
//
// JS: Jest/Vitest have no built-in fuzzing. The analogue is property-based
//
//	testing with fast-check: fc.assert(fc.property(fc.string(), s => ...)).
//	Go's f.Fuzz is the stdlib equivalent of that property runner.
//
// ===========================================================================
func FuzzEncodeDecode(f *testing.F) {
	// SEED CORPUS: cover the tricky bytes (escape char, separator, unicode,
	// empties). These exact inputs run on every `go test`, keeping it green and
	// deterministic.
	seeds := []string{"", "hello", "a,b,c", `\`, `\,`, `\\`, "héllo, 世界"}
	for _, s := range seeds {
		f.Add(s) // each f.Add arg-set must match the f.Fuzz signature below
	}

	// The PROPERTY function. The fuzzing engine supplies `in string` (matching
	// the f.Add type). We assert the invariant holds for whatever it throws at us.
	f.Fuzz(func(t *testing.T, in string) {
		round := Decode(Encode(in))
		if round != in {
			// On -fuzz mode, a failure here is auto-minimised and saved to
			// testdata/fuzz/FuzzEncodeDecode/ so you can replay the exact input.
			t.Errorf("round-trip broke: Decode(Encode(%q)) = %q", in, round)
		}
	})
}
