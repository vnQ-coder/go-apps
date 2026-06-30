package notification

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"
)

// fakeStore is an in-memory Store for unit tests — no database. Because Store is
// defined in THIS package, a tiny map-backed fake satisfies it.
//
// CONCURRENCY IS THE WHOLE POINT HERE. The dispatcher's worker pool calls
// FetchPending/MarkSent/MarkFailed from MANY goroutines concurrently, so EVERY
// field access is guarded by a mutex. If we forgot the lock, `go test -race`
// would (correctly) fail on a map write race. A racy fake is a broken fake.
type fakeStore struct {
	mu      sync.Mutex
	rows    map[string]*Notification // current state of every outbox row
	claimed map[string]bool          // ids already handed out by FetchPending
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		rows:    map[string]*Notification{},
		claimed: map[string]bool{},
	}
}

// seed inserts a pending row directly (test setup helper).
func (f *fakeStore) seed(n Notification) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n.Status = StatusPending
	cp := n
	f.rows[n.ID] = &cp
}

func (f *fakeStore) Enqueue(_ context.Context, n Notification) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if n.Status == "" {
		n.Status = StatusPending
	}
	cp := n
	f.rows[n.ID] = &cp
	return nil
}

// FetchPending models FOR UPDATE SKIP LOCKED: it claims pending, not-yet-claimed
// rows, marks them processing, and never returns the same row twice. This is the
// fake's contract that lets the dispatcher's at-least-once logic be tested
// deterministically.
func (f *fakeStore) FetchPending(_ context.Context, limit int) ([]Notification, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []Notification
	for id, r := range f.rows {
		if len(out) >= limit {
			break
		}
		if r.Status == StatusPending && !f.claimed[id] {
			f.claimed[id] = true
			r.Status = Status("processing")
			out = append(out, *r)
		}
	}
	return out, nil
}

func (f *fakeStore) MarkSent(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	r, ok := f.rows[id]
	if !ok {
		return ErrNotFound
	}
	r.Status = StatusSent
	return nil
}

func (f *fakeStore) MarkFailed(_ context.Context, id string, attempts int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	r, ok := f.rows[id]
	if !ok {
		return ErrNotFound
	}
	r.Status = StatusFailed
	r.Attempts = attempts
	return nil
}

// countByStatus is a test assertion helper, locked so it's safe to call while
// workers might still be touching rows.
func (f *fakeStore) countByStatus(s Status) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := 0
	for _, r := range f.rows {
		if r.Status == s {
			c++
		}
	}
	return c
}

func (f *fakeStore) status(id string) Status {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r, ok := f.rows[id]; ok {
		return r.Status
	}
	return ""
}

// quietLogger discards log output so test runs stay clean.
func quietLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func mkEvent(id string) Notification {
	return Notification{
		ID:        id,
		Kind:      KindOrderConfirmation,
		Recipient: "user@example.com",
		Payload:   json.RawMessage(`{"order_id":"` + id + `"}`),
		CreatedAt: time.Unix(0, 0).UTC(),
		UpdatedAt: time.Unix(0, 0).UTC(),
	}
}

// waitFor polls cond until true or the deadline; returns false on timeout. We
// poll instead of sleeping a fixed time so the tests are fast AND not flaky.
func waitFor(cond func() bool, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return true
		}
		time.Sleep(time.Millisecond)
	}
	return cond()
}

// TestDispatchesAllPending: N seeded events all get delivered and marked sent by
// the worker pool. We run Run in a goroutine, wait until all are sent, then
// cancel ctx and confirm Run returns.
func TestDispatchesAllPending(t *testing.T) {
	store := newFakeStore()
	sender := NewStubSender()
	const n = 50
	for i := 0; i < n; i++ {
		store.seed(mkEvent(idFor(i)))
	}

	d := NewDispatcher(store, sender, quietLogger(), Config{
		WorkerCount:  8,
		PollInterval: time.Millisecond, // poll fast in tests
		MaxAttempts:  3,
	})

	ctx, cancel := context.WithCancel(context.Background())
	runErr := make(chan error, 1)
	go func() { runErr <- d.Run(ctx) }()

	if !waitFor(func() bool { return store.countByStatus(StatusSent) == n }, 2*time.Second) {
		t.Fatalf("only %d/%d marked sent", store.countByStatus(StatusSent), n)
	}
	if got := len(sender.Sent()); got != n {
		t.Errorf("sender recorded %d sends, want %d", got, n)
	}

	cancel()
	if !runReturned(runErr, time.Second) {
		t.Fatal("Run did not return after cancel")
	}
}

// TestTransientRetryThenSuccess: a row that fails transiently twice then
// succeeds must end up 'sent', and Send must have been called 3 times for it.
func TestTransientRetryThenSuccess(t *testing.T) {
	store := newFakeStore()
	sender := NewStubSender()
	store.seed(mkEvent("retry-1"))
	sender.FailTransiently("retry-1", 2) // fail twice, succeed on 3rd

	d := NewDispatcher(store, sender, quietLogger(), Config{
		WorkerCount:  2,
		PollInterval: time.Millisecond,
		MaxAttempts:  5,
	})

	ctx, cancel := context.WithCancel(context.Background())
	runErr := make(chan error, 1)
	go func() { runErr <- d.Run(ctx) }()

	if !waitFor(func() bool { return store.status("retry-1") == StatusSent }, 2*time.Second) {
		t.Fatalf("retry-1 status = %s, want sent", store.status("retry-1"))
	}
	if c := sender.Calls(); c != 3 {
		t.Errorf("Send called %d times, want 3 (2 fail + 1 success)", c)
	}

	cancel()
	runReturned(runErr, time.Second)
}

// TestPermanentFailureMarksFailed: a permanently-failing row is marked failed
// without exhausting retries (one attempt), since permanent errors aren't retried.
func TestPermanentFailureMarksFailed(t *testing.T) {
	store := newFakeStore()
	sender := NewStubSender()
	store.seed(mkEvent("perm-1"))
	sender.FailPermanently("perm-1")

	d := NewDispatcher(store, sender, quietLogger(), Config{
		WorkerCount:  2,
		PollInterval: time.Millisecond,
		MaxAttempts:  3,
	})

	ctx, cancel := context.WithCancel(context.Background())
	runErr := make(chan error, 1)
	go func() { runErr <- d.Run(ctx) }()

	if !waitFor(func() bool { return store.status("perm-1") == StatusFailed }, 2*time.Second) {
		t.Fatalf("perm-1 status = %s, want failed", store.status("perm-1"))
	}
	if c := sender.Calls(); c != 1 {
		t.Errorf("Send called %d times, want 1 (permanent, no retry)", c)
	}

	cancel()
	runReturned(runErr, time.Second)
}

// TestExhaustsAttemptsThenFailed: a row that ALWAYS fails transiently must be
// marked failed after exactly maxAttempts tries.
func TestExhaustsAttemptsThenFailed(t *testing.T) {
	store := newFakeStore()
	sender := NewStubSender()
	store.seed(mkEvent("flaky-1"))
	sender.FailTransiently("flaky-1", 1000) // never recovers within maxAttempts

	const maxAttempts = 4
	d := NewDispatcher(store, sender, quietLogger(), Config{
		WorkerCount:  1,
		PollInterval: time.Millisecond,
		MaxAttempts:  maxAttempts,
	})

	ctx, cancel := context.WithCancel(context.Background())
	runErr := make(chan error, 1)
	go func() { runErr <- d.Run(ctx) }()

	if !waitFor(func() bool { return store.status("flaky-1") == StatusFailed }, 2*time.Second) {
		t.Fatalf("flaky-1 status = %s, want failed", store.status("flaky-1"))
	}
	if c := sender.Calls(); c != maxAttempts {
		t.Errorf("Send called %d times, want %d (maxAttempts)", c, maxAttempts)
	}

	cancel()
	runReturned(runErr, time.Second)
}

// TestGracefulShutdownReturnsPromptly: cancelling ctx must drain in-flight work
// and make Run return quickly with context.Canceled.
func TestGracefulShutdownReturnsPromptly(t *testing.T) {
	store := newFakeStore()
	sender := NewStubSender()
	store.seed(mkEvent("g-1"))

	d := NewDispatcher(store, sender, quietLogger(), Config{
		WorkerCount:  4,
		PollInterval: 10 * time.Millisecond,
		MaxAttempts:  3,
	})

	ctx, cancel := context.WithCancel(context.Background())
	runErr := make(chan error, 1)
	go func() { runErr <- d.Run(ctx) }()

	// Let it process the one event, then shut down.
	waitFor(func() bool { return store.status("g-1") == StatusSent }, time.Second)

	start := time.Now()
	cancel()
	err := <-runErr
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Errorf("Run took %v to return after cancel, want prompt", elapsed)
	}
	if err == nil {
		t.Error("Run returned nil, want context.Canceled")
	}
}

// runReturned waits up to timeout for Run to send on its result channel.
func runReturned(ch <-chan error, timeout time.Duration) bool {
	select {
	case <-ch:
		return true
	case <-time.After(timeout):
		return false
	}
}

func idFor(i int) string {
	return "evt-" + string(rune('a'+i%26)) + "-" + itoa(i)
}

// itoa avoids importing strconv just for tiny ids.
func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var b []byte
	for i > 0 {
		b = append([]byte{byte('0' + i%10)}, b...)
		i /= 10
	}
	return string(b)
}
