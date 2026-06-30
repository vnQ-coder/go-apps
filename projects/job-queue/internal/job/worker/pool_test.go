package worker

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/muhammadjamil/job-queue/internal/job"
)

// recordingStore is a fake job.Store that records which terminal method the
// worker called for each job. We only need the methods process() touches; the
// rest satisfy the interface as no-ops. This lets us assert the retry/fail
// DECISIONS without a database.
type recordingStore struct {
	done       int
	reschedule int
	failed     int
	lastErr    string
}

func (s *recordingStore) Enqueue(context.Context, job.Job) error           { return nil }
func (s *recordingStore) GetByID(context.Context, string) (job.Job, error) { return job.Job{}, nil }
func (s *recordingStore) List(context.Context, job.Status, int) ([]job.Job, error) {
	return nil, nil
}
func (s *recordingStore) ClaimDue(context.Context, int) ([]job.Job, error) { return nil, nil }
func (s *recordingStore) MarkDone(_ context.Context, _ string) error       { s.done++; return nil }
func (s *recordingStore) Reschedule(_ context.Context, _ string, _ int, _ time.Time, lastErr string) error {
	s.reschedule++
	s.lastErr = lastErr
	return nil
}
func (s *recordingStore) MarkFailed(_ context.Context, _ string, _ int, lastErr string) error {
	s.failed++
	s.lastErr = lastErr
	return nil
}

func newTestPool(reg *Registry) (*Pool, *recordingStore) {
	store := &recordingStore{}
	p := New(store, reg, slog.New(slog.NewTextHandler(io.Discard, nil)), Config{WorkerCount: 1})
	return p, store
}

func TestProcess_Success_MarksDone(t *testing.T) {
	reg := NewRegistry()
	reg.RegisterFunc("ok", func(context.Context, job.Job) error { return nil })
	p, store := newTestPool(reg)

	p.process(context.Background(), p.logger, job.Job{ID: "j1", Type: "ok", MaxAttempts: 3})

	if store.done != 1 || store.reschedule != 0 || store.failed != 0 {
		t.Errorf("success: done=%d reschedule=%d failed=%d, want 1/0/0", store.done, store.reschedule, store.failed)
	}
}

func TestProcess_TransientFailure_Reschedules(t *testing.T) {
	reg := NewRegistry()
	reg.RegisterFunc("flaky", func(context.Context, job.Job) error { return errors.New("boom") })
	p, store := newTestPool(reg)

	// Attempts=0 → this is attempt 1 of 3 → should retry (reschedule), not fail.
	p.process(context.Background(), p.logger, job.Job{ID: "j2", Type: "flaky", Attempts: 0, MaxAttempts: 3})

	if store.reschedule != 1 || store.failed != 0 || store.done != 0 {
		t.Errorf("transient: done=%d reschedule=%d failed=%d, want 0/1/0", store.done, store.reschedule, store.failed)
	}
}

func TestProcess_ExhaustedRetries_DeadLetters(t *testing.T) {
	reg := NewRegistry()
	reg.RegisterFunc("flaky", func(context.Context, job.Job) error { return errors.New("boom") })
	p, store := newTestPool(reg)

	// Attempts=2 → this is attempt 3 of 3 → exhausted → dead-letter (MarkFailed).
	p.process(context.Background(), p.logger, job.Job{ID: "j3", Type: "flaky", Attempts: 2, MaxAttempts: 3})

	if store.failed != 1 || store.reschedule != 0 || store.done != 0 {
		t.Errorf("exhausted: done=%d reschedule=%d failed=%d, want 0/0/1", store.done, store.reschedule, store.failed)
	}
}

func TestProcess_UnknownHandler_DeadLettersImmediately(t *testing.T) {
	p, store := newTestPool(NewRegistry()) // no handlers registered

	p.process(context.Background(), p.logger, job.Job{ID: "j4", Type: "no-such-type", MaxAttempts: 3})

	if store.failed != 1 || store.reschedule != 0 {
		t.Errorf("unknown handler should dead-letter immediately (no retry): failed=%d reschedule=%d", store.failed, store.reschedule)
	}
}

func TestProcess_PanicIsRecoveredAndRetried(t *testing.T) {
	reg := NewRegistry()
	reg.RegisterFunc("panicky", func(context.Context, job.Job) error { panic("kaboom") })
	p, store := newTestPool(reg)

	// A panic must NOT crash the worker; it's treated as a failed attempt.
	p.process(context.Background(), p.logger, job.Job{ID: "j5", Type: "panicky", Attempts: 0, MaxAttempts: 3})

	if store.reschedule != 1 {
		t.Errorf("panic should be recovered and retried (reschedule=1), got reschedule=%d failed=%d", store.reschedule, store.failed)
	}
}

func TestBackoff_Exponential_WithCap(t *testing.T) {
	b := Backoff{Base: time.Second, Max: 10 * time.Second}
	cases := []struct {
		attempt int
		want    time.Duration
	}{
		{1, 1 * time.Second},   // base
		{2, 2 * time.Second},   // 2x
		{3, 4 * time.Second},   // 4x
		{4, 8 * time.Second},   // 8x
		{5, 10 * time.Second},  // 16s capped at Max=10s
		{50, 10 * time.Second}, // huge attempt → cap, not overflow
	}
	for _, c := range cases {
		if got := b.Delay(c.attempt); got != c.want {
			t.Errorf("Delay(%d) = %v, want %v", c.attempt, got, c.want)
		}
	}
}
