package table_driven

import "testing"

// TestClassify is the canonical table-driven test.
//
// The test lives in the SAME package (table_driven) so it can see unexported
// helpers if needed. (Using `package table_driven_test` instead would make it a
// "black-box" test that only sees exported names — both are valid; same-package
// is fine here.)
func TestClassify(t *testing.T) {
	// STEP 1: declare the table. The anonymous struct has three fields:
	//   name — human label for the subtest (shows up in `go test -v` output)
	//   in   — the input we feed to Classify
	//   want — the output we expect back
	// Naming the fields name/in/want is a near-universal Go convention; readers
	// recognise it instantly.
	tests := []struct {
		name string
		in   int
		want string
	}{
		{name: "negative number", in: -5, want: "negative"},
		{name: "zero", in: 0, want: "zero"},
		{name: "positive even", in: 4, want: "positive-even"},
		{name: "positive odd", in: 7, want: "positive-odd"},
		{name: "one is odd", in: 1, want: "positive-odd"},
	}

	// STEP 2: loop over the rows. `tt` is the conventional name for "the current
	// table row" (think "table test").
	for _, tt := range tests {
		// STEP 3: t.Run starts a SUBTEST named after the row. Benefits:
		//   - Failures report "TestClassify/zero" so you know the exact case.
		//   - You can run one case with -run 'TestClassify/zero'.
		//   - A failing row doesn't stop the others (each subtest is isolated).
		// JS: t.Run(tt.name, ...) is the direct analogue of describe()/it() —
		//     it nests a named scope inside the parent test.
		t.Run(tt.name, func(t *testing.T) {
			got := Classify(tt.in)
			if got != tt.want {
				// GOOD failure message: shows the input, what we got, and what we
				// expected — enough to debug without re-reading the test.
				// JS: like expect(got).toBe(tt.want) — but Go has no assertion
				//     library in stdlib, so YOU write the comparison + message.
				t.Errorf("Classify(%d) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

// BAD vs GOOD design note:
//
// BAD: one giant test with no subtests and a vague message —
//   func TestClassifyBad(t *testing.T) {
//       if Classify(0) != "zero" { t.Error("failed") } // which case? why?
//       if Classify(4) != "positive-even" { t.Error("failed") }
//   }
// The first failing line aborts nothing useful and "failed" tells you nothing.
//
// GOOD: the table version above — named cases, precise messages, easy to extend.
