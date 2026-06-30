// Package worker contains the concurrency centerpiece of the service: a bounded
// pool of goroutines that claim due jobs from the Store, run their handlers, and
// apply retry/backoff — draining cleanly on shutdown.
//
// THE BIG PICTURE (read this once and the rest is easy):
//
//	                  ┌─────────────────────────────────────────────┐
//	                  │                  Pool.Run                    │
//	                  │                                              │
//	ClaimDue (DB)  ◀──┤  dispatcher goroutine:                       │
//	FOR UPDATE        │    every PollInterval, ClaimDue(batch),      │
//	SKIP LOCKED       │    push each job onto `jobs` channel         │
//	                  │                    │                         │
//	                  │                    ▼                         │
//	                  │            jobs chan Job  (buffered)         │
//	                  │             │     │     │                    │
//	                  │             ▼     ▼     ▼                    │
//	                  │          worker worker worker  (N goroutines)│
//	                  │           run handler, MarkDone /            │
//	                  │           Reschedule / MarkFailed            │
//	                  └─────────────────────────────────────────────┘
//
// CONCURRENCY MODEL:
//   - ONE dispatcher goroutine polls the DB and feeds a buffered channel.
//   - N worker goroutines read from that channel — this is the bounded pool.
//   - The buffered channel provides BACKPRESSURE: if all workers are busy, the
//     dispatcher blocks on send and naturally stops claiming more than the pool
//     can chew. We never load the whole queue into memory.
//   - SKIP LOCKED in the DB guarantees no two workers (even across processes)
//     claim the same row, so this design scales horizontally for free.
//
// GRACEFUL DRAIN:
//   - On ctx cancel, the dispatcher stops claiming and closes `jobs`.
//   - Workers finish the job in hand, see the closed channel, and exit.
//   - Run waits (via sync.WaitGroup) for every goroutine before returning.
//   - Result: no half-done work abandoned, no goroutine leak.
//
// JS: this is BullMQ's `new Worker(queue, processor, { concurrency: N })`. The
// channel is BullMQ's internal job stream; the WaitGroup is `worker.close()`
// awaiting in-flight jobs.
package worker

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/muhammadjamil/job-queue/internal/job"
)

// Config tunes the pool.
type Config struct {
	WorkerCount  int           // Number of worker goroutines (bounded concurrency).
	PollInterval time.Duration // How often the dispatcher asks the DB for work.
	BatchSize    int           // Max jobs claimed per poll (defaults to WorkerCount).
	Backoff      Backoff       // Retry backoff policy.
}

// Pool is the bounded worker pool. Construct with New, drive with Run.
type Pool struct {
	store    job.Store
	registry *Registry
	logger   *slog.Logger
	cfg      Config

	// now is an injectable clock so tests can compute deterministic backoff
	// times without sleeping.
	now func() time.Time
}

// New constructs a Pool. It clamps obviously-bad config to safe defaults rather
// than erroring, because a misconfigured pool that still runs beats a crash.
func New(store job.Store, registry *Registry, logger *slog.Logger, cfg Config) *Pool {
	if cfg.WorkerCount < 1 {
		cfg.WorkerCount = 1
	}
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = time.Second
	}
	if cfg.BatchSize <= 0 {
		cfg.BatchSize = cfg.WorkerCount
	}
	if cfg.Backoff.Base <= 0 {
		cfg.Backoff = DefaultBackoff
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Pool{
		store:    store,
		registry: registry,
		logger:   logger,
		cfg:      cfg,
		now:      time.Now,
	}
}

// Run starts the dispatcher and N workers and blocks until ctx is cancelled and
// the pool has fully drained. It always returns nil after a clean drain (ctx
// cancellation is expected, not an error), or a non-nil error only for a
// truly unexpected failure.
//
// USAGE: call this in its own goroutine from main; cancel the ctx on shutdown,
// then wait on the returned error (e.g. via errgroup or a done channel).
func (p *Pool) Run(ctx context.Context) error {
	// `jobs` is the hand-off channel from dispatcher -> workers. Buffer it to
	// WorkerCount so a freshly-claimed batch can be parked while workers pick
	// it up, giving us backpressure without starving the workers.
	jobs := make(chan job.Job, p.cfg.WorkerCount)

	// wg tracks the worker goroutines so Run can wait for them to drain.
	var wg sync.WaitGroup

	// Start the workers. Each loops over `jobs` until the channel is closed.
	for i := 0; i < p.cfg.WorkerCount; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			p.worker(ctx, id, jobs)
		}(i)
	}

	p.logger.Info("worker pool started",
		"workers", p.cfg.WorkerCount,
		"poll_interval", p.cfg.PollInterval.String(),
		"batch_size", p.cfg.BatchSize,
	)

	// The dispatcher runs on THIS goroutine. When it returns (ctx cancelled),
	// it has already closed `jobs`, so we then wait for workers to drain.
	p.dispatch(ctx, jobs)

	// Block until every in-flight job finishes. THIS is the graceful drain.
	wg.Wait()
	p.logger.Info("worker pool drained")
	return nil
}

// dispatch is the single producer: it polls the Store on a ticker, claims due
// jobs, and feeds them to workers. It closes `jobs` on exit so workers know to
// stop. It owns the channel's lifetime — the sole closer, which is the Go rule
// for safe channel closing.
func (p *Pool) dispatch(ctx context.Context, jobs chan<- job.Job) {
	// Close exactly once, here, when the dispatcher exits.
	defer close(jobs)

	ticker := time.NewTicker(p.cfg.PollInterval)
	defer ticker.Stop()

	// Claim once immediately so we don't idle for a full interval at startup.
	p.claimAndFeed(ctx, jobs)

	for {
		select {
		case <-ctx.Done():
			// Shutdown requested: stop claiming. Deferred close(jobs) signals
			// workers; Run's wg.Wait then lets in-flight jobs finish.
			p.logger.Info("dispatcher stopping (context cancelled)")
			return
		case <-ticker.C:
			p.claimAndFeed(ctx, jobs)
		}
	}
}

// claimAndFeed claims one batch of due jobs and pushes them to workers.
//
// The push uses a select on ctx so a cancellation mid-feed doesn't block
// forever on a send to a channel whose workers are also shutting down.
func (p *Pool) claimAndFeed(ctx context.Context, jobs chan<- job.Job) {
	claimed, err := p.store.ClaimDue(ctx, p.cfg.BatchSize)
	if err != nil {
		// On a transient DB error we log and wait for the next tick. We do NOT
		// kill the pool — the DB may recover.
		if ctx.Err() == nil { // Don't log noise when we're already shutting down.
			p.logger.Error("claim due failed", "error", err)
		}
		return
	}
	for _, j := range claimed {
		select {
		case <-ctx.Done():
			// We were cancelled while feeding. The jobs we already claimed are
			// in status 'running' in the DB; a reaper or the next startup would
			// reclaim stale 'running' rows in a fuller system. For this project
			// we simply stop — the deferred close handles the rest.
			return
		case jobs <- j:
			// Handed off to a worker (or buffered).
		}
	}
}

// worker is one consumer goroutine. It pulls jobs off the channel and processes
// each until the channel is closed (drain) — at which point the range loop ends
// and the goroutine returns, decrementing the WaitGroup.
func (p *Pool) worker(ctx context.Context, id int, jobs <-chan job.Job) {
	log := p.logger.With("worker_id", id)
	// `range` over a channel reads until it's closed AND drained. This is the
	// idiomatic Go way to consume a stream and exit cleanly on close.
	for j := range jobs {
		p.process(ctx, log, j)
	}
	log.Debug("worker exiting")
}

// process runs one job's handler and records the outcome. It NEVER lets a
// handler panic take down the worker goroutine — a panic is converted to an
// error and the job is retried/dead-lettered like any failure.
func (p *Pool) process(ctx context.Context, log *slog.Logger, j job.Job) {
	log = log.With("job_id", j.ID, "job_type", j.Type, "attempt", j.Attempts+1)

	handler, err := p.registry.Get(j.Type)
	if err != nil {
		// No handler exists. Retrying is pointless, so dead-letter immediately.
		log.Error("no handler; dead-lettering", "error", err)
		p.fail(ctx, log, j, err.Error())
		return
	}

	// Run the handler, recovering from panics so one bad job can't crash a
	// worker (and, by extension, reduce pool concurrency permanently).
	runErr := p.safeHandle(ctx, handler, j)

	// This is the attempt number that just completed (1-based).
	attempt := j.Attempts + 1

	if runErr == nil {
		if err := p.store.MarkDone(ctx, j.ID); err != nil {
			log.Error("mark done failed", "error", err)
			return
		}
		log.Info("job done")
		return
	}

	// Handler failed. Decide: retry or dead-letter?
	if attempt >= j.MaxAttempts {
		log.Warn("job exhausted retries; dead-lettering", "error", runErr, "max_attempts", j.MaxAttempts)
		p.fail(ctx, log, j, runErr.Error())
		return
	}

	// Retry: schedule the next run after a backoff delay.
	delay := p.cfg.Backoff.Delay(attempt)
	nextRunAt := p.now().UTC().Add(delay)
	if err := p.store.Reschedule(ctx, j.ID, attempt, nextRunAt, runErr.Error()); err != nil {
		log.Error("reschedule failed", "error", err)
		return
	}
	log.Info("job rescheduled", "error", runErr, "retry_in", delay.String(), "next_run_at", nextRunAt)
}

// fail marks a job terminally failed, logging if even that fails.
func (p *Pool) fail(ctx context.Context, log *slog.Logger, j job.Job, msg string) {
	if err := p.store.MarkFailed(ctx, j.ID, j.Attempts+1, msg); err != nil {
		log.Error("mark failed failed", "error", err)
	}
}

// safeHandle invokes a handler and converts a panic into an error so it flows
// through the normal retry path.
//
// WHY recover here and not let it crash: in a worker pool a panic in one job
// handler would otherwise kill a worker goroutine, permanently shrinking the
// pool. We treat a panic as just another failed attempt.
func (p *Pool) safeHandle(ctx context.Context, h Handler, j job.Job) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = errors.New("worker: handler panicked: " + sprint(r))
		}
	}()
	return h.Handle(ctx, j)
}

// sprint renders a recovered panic value as a string without importing fmt at
// the call site every time.
func sprint(v any) string {
	if e, ok := v.(error); ok {
		return e.Error()
	}
	if s, ok := v.(string); ok {
		return s
	}
	return "non-error panic value"
}
