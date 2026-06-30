// Command jobqueued is the composition root of the job queue service.
//
// WHAT it wires together (in order):
//  1. config from the environment
//  2. a pgx pool + run embedded migrations
//  3. the domain Service over the Postgres Store
//  4. the worker Pool (with a couple of demo handlers registered)
//  5. the HTTP server
//
// Then it runs the HTTP server AND the worker pool CONCURRENTLY, and on SIGINT/
// SIGTERM performs a GRACEFUL SHUTDOWN that drains BOTH:
//   - http.Server.Shutdown stops accepting new requests and lets in-flight ones
//     finish.
//   - cancelling the pool's context makes the dispatcher stop claiming; workers
//     finish their current job; Pool.Run returns once drained.
//
// Analogy: closing a restaurant. Lock the front door (stop new HTTP), let
// seated guests finish (in-flight requests + jobs), then turn off the lights
// (exit). You don't shove people out mid-meal.
//
// JS: this file is your `index.js` that `app.listen()`s AND `new Worker()`s,
// plus the `process.on('SIGTERM', ...)` graceful-shutdown handler.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/muhammadjamil/job-queue/internal/config"
	"github.com/muhammadjamil/job-queue/internal/db"
	"github.com/muhammadjamil/job-queue/internal/httpapi"
	"github.com/muhammadjamil/job-queue/internal/job"
	"github.com/muhammadjamil/job-queue/internal/job/postgresrepo"
	"github.com/muhammadjamil/job-queue/internal/job/worker"
)

func main() {
	// JSON structured logging everywhere, as the conventions require.
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	if err := run(logger); err != nil {
		logger.Error("fatal", "error", err)
		os.Exit(1)
	}
}

// run holds the real logic so we can return errors instead of calling os.Exit
// from deep inside — easier to reason about and (in principle) testable.
func run(logger *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	logger.Info("config loaded",
		"port", cfg.Port,
		"workers", cfg.WorkerCount,
		"poll_interval", cfg.PollInterval.String(),
		"max_attempts", cfg.MaxAttempts,
	)

	// signal.NotifyContext gives us a context that is cancelled on SIGINT/
	// SIGTERM. Everything downstream watches this ctx for shutdown. This is the
	// single source of truth for "are we shutting down?".
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// --- Database --------------------------------------------------------
	// NOTE: per the infra note, the DB at :5433 may be unreachable; this Ping
	// is bounded internally so it fails fast rather than hanging boot forever.
	pool, err := db.NewPool(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	if err := db.Migrate(ctx, pool); err != nil {
		return err
	}
	logger.Info("migrations applied")

	// --- Domain ----------------------------------------------------------
	store := postgresrepo.New(pool)
	svc := job.NewService(store, cfg.MaxAttempts)

	// --- Worker pool -----------------------------------------------------
	registry := worker.NewRegistry()
	registerDemoHandlers(registry, logger)

	pool2 := worker.New(store, registry, logger, worker.Config{
		WorkerCount:  cfg.WorkerCount,
		PollInterval: cfg.PollInterval,
		Backoff:      worker.DefaultBackoff,
	})

	// --- HTTP ------------------------------------------------------------
	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           httpapi.NewServer(svc, pool, logger).Handler(),
		ReadHeaderTimeout: 5 * time.Second, // Slowloris guard.
	}

	// We run two long-lived goroutines (HTTP + pool). A WaitGroup lets main
	// block until BOTH have fully drained before exiting.
	var wg sync.WaitGroup

	// --- Start the worker pool concurrently ------------------------------
	wg.Add(1)
	go func() {
		defer wg.Done()
		// Pool.Run blocks until ctx is cancelled and the pool drains.
		if err := pool2.Run(ctx); err != nil {
			logger.Error("worker pool stopped with error", "error", err)
		}
	}()

	// --- Start the HTTP server concurrently ------------------------------
	wg.Add(1)
	go func() {
		defer wg.Done()
		logger.Info("http server listening", "addr", srv.Addr)
		// ListenAndServe blocks until Shutdown is called (returns ErrServerClosed).
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("http server error", "error", err)
			stop() // Trigger shutdown of the rest of the system.
		}
	}()

	// --- Wait for a shutdown signal --------------------------------------
	<-ctx.Done()
	logger.Info("shutdown signal received; draining")

	// Give in-flight HTTP requests a bounded window to finish. We use a FRESH
	// context (not the cancelled ctx) with a timeout, because the server's
	// Shutdown needs a live deadline to wait against.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Error("http graceful shutdown failed", "error", err)
		_ = srv.Close()
	}

	// The pool is already draining because ctx is cancelled. wg.Wait blocks
	// until BOTH the HTTP goroutine and the pool goroutine have returned —
	// i.e. all in-flight work is done. THIS is the full graceful drain.
	wg.Wait()
	logger.Info("shutdown complete")
	return nil
}

// registerDemoHandlers wires a couple of illustrative job types so the queue
// does something visible out of the box. In a real service these would live in
// their own packages and be registered here.
func registerDemoHandlers(reg *worker.Registry, logger *slog.Logger) {
	// "noop": always succeeds. Demonstrates the happy path -> MarkDone.
	reg.RegisterFunc("noop", func(ctx context.Context, j job.Job) error {
		logger.Info("noop handler ran", "job_id", j.ID, "payload", string(j.Payload))
		return nil
	})

	// "echo": decodes {"message": "..."} and logs it. Demonstrates a typed
	// payload. Returns an error on bad JSON, exercising the retry path.
	reg.RegisterFunc("echo", func(ctx context.Context, j job.Job) error {
		var p struct {
			Message string `json:"message"`
		}
		if err := json.Unmarshal(j.Payload, &p); err != nil {
			return errors.New("echo: bad payload: " + err.Error())
		}
		logger.Info("echo", "message", p.Message, "job_id", j.ID)
		return nil
	})
}
