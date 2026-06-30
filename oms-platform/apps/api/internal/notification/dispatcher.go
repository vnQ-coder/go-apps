package notification

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

// Store is the persistence contract the dispatcher depends on. As with the
// order package, the interface is declared HERE, next to its consumer, so the
// dispatcher owns the abstraction and the postgresrepo conforms to it
// implicitly. Tests substitute an in-memory fake with zero changes here.
//
// The methods map directly onto the outbox work-queue lifecycle:
//   - Enqueue:      producer adds a pending event (atomically, in their own tx).
//   - FetchPending: dispatcher CLAIMS up to `limit` pending rows (marks them
//     'processing' so a second dispatcher won't grab the same ones).
//   - MarkSent:     delivery succeeded -> terminal 'sent'.
//   - MarkFailed:   gave up (permanent error or attempts exhausted) -> 'failed',
//     recording the attempt count for observability.
type Store interface {
	FetchPending(ctx context.Context, limit int) ([]Notification, error)
	MarkSent(ctx context.Context, id string) error
	MarkFailed(ctx context.Context, id string, attempts int) error
	Enqueue(ctx context.Context, n Notification) error
}

// Dispatcher is the concurrent engine. One Dispatcher runs a single polling loop
// (the "producer") and a fixed pool of worker goroutines (the "consumers")
// connected by a buffered channel. This is the classic worker-pool / fan-out
// pattern:
//
//	FetchPending(limit) ──> jobs (buffered chan) ──┬─> worker 1 ─> Sender.Send
//	        (poll loop)                            ├─> worker 2 ─> Sender.Send
//	                                               └─> worker N ─> Sender.Send
//
// WHY a pool instead of "one goroutine per row"? A pool bounds concurrency: at
// most workerCount sends hit the provider at once, no matter how many rows are
// pending. That protects the downstream (and our own memory) from a sudden
// backlog. The buffered channel gives BACKPRESSURE: when all workers are busy
// and the buffer is full, the poll loop blocks on send, which naturally throttles
// fetching instead of loading the whole table into RAM.
type Dispatcher struct {
	store  Store
	sender Sender
	log    *slog.Logger

	workerCount  int
	pollInterval time.Duration
	maxAttempts  int
	now          func() time.Time // injected clock, matching the order.Service style
}

// Config groups the tunables so the constructor signature stays readable and new
// knobs can be added without breaking callers.
type Config struct {
	WorkerCount  int
	PollInterval time.Duration
	MaxAttempts  int
	Now          func() time.Time
}

// NewDispatcher wires dependencies and applies sane defaults. Injecting the
// clock (Now) keeps the dispatcher unit-testable without sleeping on a real
// wall clock.
func NewDispatcher(store Store, sender Sender, log *slog.Logger, cfg Config) *Dispatcher {
	if cfg.WorkerCount <= 0 {
		cfg.WorkerCount = 4
	}
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = time.Second
	}
	if cfg.MaxAttempts <= 0 {
		cfg.MaxAttempts = 3
	}
	if cfg.Now == nil {
		cfg.Now = func() time.Time { return time.Now().UTC() }
	}
	if log == nil {
		log = slog.Default()
	}
	return &Dispatcher{
		store:        store,
		sender:       sender,
		log:          log,
		workerCount:  cfg.WorkerCount,
		pollInterval: cfg.PollInterval,
		maxAttempts:  cfg.MaxAttempts,
		now:          cfg.Now,
	}
}

// Enqueue lets producers add an event to the outbox. In production, producers
// usually enqueue inside the SAME transaction as their business write (that is
// the whole point of the outbox); this method is the simple, standalone path
// and the one the integration test drives. We validate before writing so a
// malformed event never becomes a row the dispatcher retries forever.
func (d *Dispatcher) Enqueue(ctx context.Context, n Notification) error {
	if err := n.Validate(); err != nil {
		return err
	}
	if err := d.store.Enqueue(ctx, n); err != nil {
		return fmt.Errorf("enqueue notification: %w", err)
	}
	return nil
}

// Run starts the worker pool and the polling loop and BLOCKS until ctx is
// cancelled. It is designed to be launched as a background goroutine alongside
// the HTTP server (see the wiring snippet in the final report).
//
// Shutdown sequence (graceful drain):
//  1. ctx is cancelled (SIGINT/SIGTERM via signal.NotifyContext in main).
//  2. The poll loop stops fetching and CLOSES the jobs channel.
//  3. Workers finish whatever is already in the channel/in-flight, then exit
//     because a closed channel makes `range` terminate.
//  4. We Wait() for all workers, then return.
//
// Returning ctx.Err() lets the caller distinguish "stopped because asked to"
// (context.Canceled — the normal case) from a real failure.
func (d *Dispatcher) Run(ctx context.Context) error {
	// Buffer the jobs channel so the poll loop can hand off a batch without
	// blocking on every single row. Sizing it to workerCount is a reasonable
	// default: enough slack to keep workers fed, small enough to apply
	// backpressure (the poll loop blocks once it's full).
	jobs := make(chan Notification, d.workerCount)

	// Start the pool ONCE. WaitGroup tracks the workers so we can wait for a
	// clean drain on shutdown. We use sync.WaitGroup (not errgroup) deliberately:
	// per-job send errors are NOT fatal to the dispatcher — they are recorded as
	// failed rows and the loop keeps going. The only thing that stops Run is ctx.
	var wg sync.WaitGroup
	wg.Add(d.workerCount)
	for i := 0; i < d.workerCount; i++ {
		workerID := i
		go func() {
			defer wg.Done()
			d.worker(ctx, workerID, jobs)
		}()
	}

	// The poll loop is the producer. A ticker fires every pollInterval; on each
	// tick we fetch a batch and feed it to the workers. We also do one immediate
	// fetch before the first tick so startup latency isn't a full interval.
	ticker := time.NewTicker(d.pollInterval)
	defer ticker.Stop()

	d.pollOnce(ctx, jobs) // fetch immediately on startup

	for {
		select {
		case <-ctx.Done():
			// Graceful drain: stop producing, close the channel so workers'
			// `range jobs` loops end after they finish in-flight work, then wait.
			close(jobs)
			wg.Wait()
			d.log.Info("notification dispatcher stopped", "reason", ctx.Err())
			return ctx.Err()
		case <-ticker.C:
			d.pollOnce(ctx, jobs)
		}
	}
}

// pollOnce fetches one batch of pending rows and pushes them onto the jobs
// channel. It is careful to remain cancellable: the channel send is wrapped in a
// select on ctx.Done() so a shutdown can't get stuck blocking on a full buffer.
func (d *Dispatcher) pollOnce(ctx context.Context, jobs chan<- Notification) {
	// Claim at most one buffer's worth per poll. Fetching more than the workers
	// can hold just risks blocking the loop and starving the ctx.Done() check.
	batch, err := d.store.FetchPending(ctx, d.workerCount)
	if err != nil {
		// A failed poll is non-fatal: log and try again next tick. The DB might
		// be momentarily unavailable; the rows are still safely 'pending'/'processing'.
		if !errors.Is(err, context.Canceled) {
			d.log.Error("fetch pending notifications failed", "err", err)
		}
		return
	}

	for _, n := range batch {
		select {
		case <-ctx.Done():
			return // shutting down; drop the rest, they stay claimed and retry later
		case jobs <- n:
			// handed to a worker (or buffered)
		}
	}
}

// worker is one consumer goroutine. It ranges over the jobs channel until the
// channel is CLOSED (which only happens on shutdown), so the goroutine lifetime
// is tied to the channel, not to a flag we'd have to poll. For each job it runs
// the retry policy and records the terminal outcome.
func (d *Dispatcher) worker(ctx context.Context, id int, jobs <-chan Notification) {
	for n := range jobs {
		d.process(ctx, n)
	}
	d.log.Debug("notification worker exited", "worker", id)
}

// process delivers a single notification with bounded retries, then records the
// outcome. This is where the at-least-once semantics live: if the worker
// crashes mid-send, the row is still 'processing' in the DB and a later run will
// pick it up again — so a downstream MIGHT receive the same notification twice,
// which is why receivers must be idempotent.
func (d *Dispatcher) process(ctx context.Context, n Notification) {
	// attempts already made are recorded on the row; this delivery adds more.
	attempts := n.Attempts

	for {
		// Stop early if we're shutting down — don't start a fresh send during
		// drain. The row stays claimed and will be retried on next startup.
		if err := ctx.Err(); err != nil {
			return
		}

		attempts++
		err := d.sender.Send(ctx, n)
		if err == nil {
			if mErr := d.store.MarkSent(ctx, n.ID); mErr != nil {
				// We delivered but couldn't record it. The row stays 'processing';
				// a future run may resend (at-least-once). Log loudly.
				d.log.Error("delivered but mark sent failed",
					"id", n.ID, "err", mErr)
			}
			return
		}

		// Cancellation during a send is not a delivery failure — just bail and
		// leave the row claimed for the next run.
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return
		}

		// Decide retry vs give up. We retry only TRANSIENT errors, and only while
		// we have attempts left. A permanent error fails immediately.
		permanent := !errors.Is(err, ErrTransient)
		if permanent || attempts >= d.maxAttempts {
			d.log.Warn("notification permanently failed",
				"id", n.ID, "kind", string(n.Kind),
				"attempts", attempts, "permanent", permanent, "err", err)
			if mErr := d.store.MarkFailed(ctx, n.ID, attempts); mErr != nil {
				d.log.Error("mark failed errored", "id", n.ID, "err", mErr)
			}
			return
		}

		// Transient and attempts remain: retry. In production you'd add
		// exponential backoff with jitter here; we keep it a tight loop for the
		// learning artifact and rely on maxAttempts to bound it.
		d.log.Debug("retrying notification",
			"id", n.ID, "attempt", attempts, "err", err)
	}
}
