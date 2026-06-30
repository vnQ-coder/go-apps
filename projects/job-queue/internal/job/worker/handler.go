package worker

import (
	"context"
	"fmt"
	"sync"

	"github.com/muhammadjamil/job-queue/internal/job"
)

// Handler processes a single job of a particular type.
//
// CONTRACT:
//   - Return nil on success -> the pool marks the job done.
//   - Return a non-nil error -> the pool retries (with backoff) or dead-letters.
//   - Respect ctx: when ctx is cancelled (shutdown), bail out promptly. A
//     handler that ignores ctx blocks graceful drain.
//
// JS: this is your BullMQ processor function `async (job) => { ... }`. Throwing
// === returning an error here.
type Handler interface {
	Handle(ctx context.Context, j job.Job) error
}

// HandlerFunc adapts a plain function to the Handler interface — the classic Go
// "func as interface" trick (cf. http.HandlerFunc).
type HandlerFunc func(ctx context.Context, j job.Job) error

// Handle calls f.
func (f HandlerFunc) Handle(ctx context.Context, j job.Job) error { return f(ctx, j) }

// ErrNoHandler is returned by Registry.Get when a job type has no registered
// handler. The pool treats this as a non-retryable failure (retrying won't
// conjure a handler), so such jobs are dead-lettered immediately.
var ErrNoHandler = fmt.Errorf("worker: no handler registered for job type")

// Registry maps a job type string to its Handler.
//
// WHY a registry: the pool is generic — it doesn't know about "email" or
// "report" jobs. Handlers are registered at startup; the pool routes by
// j.Type. This is the open/closed principle: add new job types without
// touching the pool.
//
// Thread-safety: Register is expected at startup (single goroutine), but Get is
// called from many worker goroutines concurrently. An RWMutex makes reads cheap
// and writes safe.
type Registry struct {
	mu       sync.RWMutex
	handlers map[string]Handler
}

// NewRegistry returns an empty Registry.
func NewRegistry() *Registry {
	return &Registry{handlers: make(map[string]Handler)}
}

// Register associates a handler with a job type. A later registration for the
// same type overwrites the earlier one.
func (r *Registry) Register(jobType string, h Handler) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.handlers[jobType] = h
}

// RegisterFunc is sugar for Register with a HandlerFunc.
func (r *Registry) RegisterFunc(jobType string, f func(ctx context.Context, j job.Job) error) {
	r.Register(jobType, HandlerFunc(f))
}

// Get returns the handler for a job type, or ErrNoHandler.
func (r *Registry) Get(jobType string) (Handler, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	h, ok := r.handlers[jobType]
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrNoHandler, jobType)
	}
	return h, nil
}
