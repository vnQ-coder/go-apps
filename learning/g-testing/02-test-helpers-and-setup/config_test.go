package helpers

import (
	"os"
	"path/filepath"
	"testing"
)

// ---------------------------------------------------------------------------
// t.Helper(): mark a function as a TEST HELPER.
//
// WHAT: Calling t.Helper() inside a function tells the testing framework "I am
// plumbing, not the test itself." When an assertion in here fails, the reported
// line number points at the CALLER, not at the line inside the helper.
//
// WHY: Without it, every failure says "config_test.go:42" (inside the helper)
// no matter which call failed — useless. With it, the failure points at the
// actual test line that triggered it.
//
// ANALOGY: A "you are here" map marker that skips the elevator (the helper) and
// drops you on the floor you actually walked to (the call site).
//
// JS: Jest/Vitest have no exact equivalent — frameworks unwind helper frames
//     differently. The closest idea is a custom `expect` extension; here we
//     hand-write the helper and opt into frame-skipping with t.Helper().
// ---------------------------------------------------------------------------

// mustLoad is a helper: it loads the timeout and FAILS the test if there's an
// error, returning the value on success. This keeps each test body to one line.
func mustLoad(t *testing.T) int {
	t.Helper() // <-- the magic line. Remove it and failures point HERE, not below.
	n, err := LoadTimeoutSeconds()
	if err != nil {
		t.Fatalf("LoadTimeoutSeconds() unexpected error: %v", err)
	}
	return n
}

// ---------------------------------------------------------------------------
// t.Setenv(): set an env var FOR THE DURATION OF THE TEST, auto-restored.
//
// WHAT: Sets APP_TIMEOUT and registers automatic restoration of the previous
// value when the test ends — even if the test fails or panics.
//
// WHY: No manual `defer os.Setenv(... old value ...)` dance. No leakage into
// other tests. (Bonus: a test that calls t.Setenv cannot also be t.Parallel —
// the framework enforces this, because mutating global env + parallelism race.)
//
// JS: like setting process.env.X inside a test and restoring it in afterEach —
//
//	except Go does the afterEach for you.
//
// ---------------------------------------------------------------------------
func TestLoadTimeout_Valid(t *testing.T) {
	t.Setenv("APP_TIMEOUT", "30") // auto-unset after this test

	got := mustLoad(t)
	if got != 30 {
		t.Errorf("timeout = %d, want 30", got)
	}
}

func TestLoadTimeout_Missing(t *testing.T) {
	// We do NOT set APP_TIMEOUT here. Thanks to t.Setenv in the other test
	// auto-restoring, we can trust the var isn't leaking in from there.
	// (To be fully safe against the real shell environment, clear it explicitly.)
	t.Setenv("APP_TIMEOUT", "")
	if _, err := LoadTimeoutSeconds(); err == nil {
		t.Fatal("expected error when APP_TIMEOUT is unset, got nil")
	}
}

// ---------------------------------------------------------------------------
// t.Cleanup(): register teardown that runs when the test (or subtest) finishes.
//
// WHAT: t.Cleanup(fn) schedules fn to run at the end of the test, LIFO order,
// regardless of pass/fail/panic.
//
// WHY vs plain `defer`: Cleanups registered inside a HELPER still run at the end
// of the TEST, not when the helper returns. So a helper can both set up a
// resource AND register its teardown — the caller doesn't have to remember to
// clean up. That composes beautifully.
//
// ANALOGY: Telling the restaurant "clear my table when I leave" the moment you
// sit down, instead of remembering to bus it yourself on the way out.
//
// JS: this is beforeEach's partner afterEach — but co-located with setup, so
//     "create resource" and "destroy resource" sit on adjacent lines.
// ---------------------------------------------------------------------------

// makeTempFile is a setup helper that creates a temp file AND registers its own
// cleanup. The caller gets a ready-to-use path and never thinks about removal.
func makeTempFile(t *testing.T, contents string) string {
	t.Helper()
	dir := t.TempDir() // t.TempDir() is itself auto-cleaned — no Cleanup needed.
	path := filepath.Join(dir, "data.txt")
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatalf("writing temp file: %v", err)
	}
	// Register teardown next to setup. (t.TempDir already removes the dir; this
	// extra Cleanup is here purely to DEMONSTRATE the mechanism.)
	t.Cleanup(func() {
		_ = os.Remove(path)
	})
	return path
}

func TestReadTempFile(t *testing.T) {
	path := makeTempFile(t, "hello")
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading temp file: %v", err)
	}
	if string(got) != "hello" {
		t.Errorf("file contents = %q, want %q", got, "hello")
	}
	// No teardown here — makeTempFile already registered it via t.Cleanup.
}
