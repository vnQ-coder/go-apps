// Command authd is the auth service binary. This file is the COMPOSITION ROOT:
// the one place where all the concrete pieces are constructed and wired
// together. Everything below this layer depends only on interfaces; here we
// pick the real implementations and plug them in.
//
// Wiring order:
//
//	config → pgx pool → run migrations → repo → service → HTTP server → serve
//
// Analogy: main is the electrician who connects the appliances. The appliances
// (service, repo) don't know about each other's brands — main does the wiring.
//
// JS: this is your index.js / server.js that reads env, creates the pg Pool,
// builds the Express app, and calls app.listen() with graceful shutdown.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/muhammadjamil/auth-service/internal/auth"
	"github.com/muhammadjamil/auth-service/internal/auth/postgresrepo"
	"github.com/muhammadjamil/auth-service/internal/config"
	"github.com/muhammadjamil/auth-service/internal/httpapi"
	"github.com/muhammadjamil/auth-service/internal/sys"
)

func main() {
	// A structured JSON logger to stdout. JSON logs are machine-parseable —
	// the right default for production (ship to Loki/Datadog/CloudWatch).
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))
	slog.SetDefault(logger)

	// run() returns an error so main stays a thin shell; this is the idiomatic
	// Go pattern that keeps the real logic testable and avoids os.Exit sprawl.
	if err := run(logger); err != nil {
		logger.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	// signal.NotifyContext gives a context that's CANCELED on SIGINT/SIGTERM.
	// This is the modern, idiomatic way to wire OS signals into graceful
	// shutdown — when k8s sends SIGTERM, ctx.Done() fires.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// 1. Load + validate configuration (fails fast on missing JWT_SECRET).
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}
	logger.Info("config loaded", "port", cfg.Port, "access_ttl", cfg.AccessTTL, "refresh_ttl", cfg.RefreshTTL)

	// 2. Build the pgx connection POOL. We use a bounded startup timeout so a
	// dead database doesn't hang boot forever.
	poolCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	pool, err := pgxpool.New(poolCtx, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("creating pgx pool: %w", err)
	}
	defer pool.Close()

	// 3. Run migrations (advisory-locked, idempotent, multi-instance-safe).
	migrateCtx, cancelMigrate := context.WithTimeout(ctx, 30*time.Second)
	defer cancelMigrate()
	if err := postgresrepo.Migrate(migrateCtx, pool); err != nil {
		return fmt.Errorf("running migrations: %w", err)
	}
	logger.Info("migrations applied")

	// 4. Wire the dependency graph: repo → service.
	repo := postgresrepo.New(pool)
	issuer := auth.NewHS256Issuer(cfg.JWTSecret)
	svc := auth.NewService(
		repo,
		issuer,
		sys.UUIDGen{},
		sys.RealClock{},
		cfg.AccessTTL,
		cfg.RefreshTTL,
	)

	// 5. Build the HTTP handler. The repo doubles as the readiness Pinger.
	apiServer := httpapi.NewServer(svc, repo, logger)

	// 6. Configure the http.Server with sane TIMEOUTS. Defaults are unbounded,
	// which is a DoS risk (slowloris). Always set read/write/idle timeouts.
	srv := &http.Server{
		Addr:              net.JoinHostPort("", strconv.Itoa(cfg.Port)),
		Handler:           apiServer.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}

	// 7. Serve in a goroutine so main can also wait for the shutdown signal.
	serveErr := make(chan error, 1)
	go func() {
		logger.Info("http server listening", "addr", srv.Addr)
		// ListenAndServe returns ErrServerClosed on graceful shutdown — that's
		// the expected, non-error exit path.
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErr <- err
		}
		close(serveErr)
	}()

	// 8. Block until either the server errors or we get SIGINT/SIGTERM.
	select {
	case err := <-serveErr:
		if err != nil {
			return fmt.Errorf("http server: %w", err)
		}
		return nil
	case <-ctx.Done():
		logger.Info("shutdown signal received, draining connections")
	}

	// 9. GRACEFUL SHUTDOWN: stop accepting new conns, let in-flight requests
	// finish within a deadline, then exit. This prevents dropping requests
	// mid-flight during a deploy.
	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancelShutdown()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("graceful shutdown: %w", err)
	}
	logger.Info("server stopped cleanly")
	return nil
}
