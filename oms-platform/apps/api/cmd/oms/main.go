// Package main is the entrypoint for the OMS service. It stays THIN in logic
// but it IS the composition root: the single place that knows every concrete
// type and wires the object graph together, then injects it downward through
// interfaces. Below this file, modules know only interfaces.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/pprof"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/muhammadjamil/oms/internal/app"
	"github.com/muhammadjamil/oms/internal/auth"
	"github.com/muhammadjamil/oms/internal/config"
	"github.com/muhammadjamil/oms/internal/httpapi"
	"github.com/muhammadjamil/oms/internal/inventory"
	invpg "github.com/muhammadjamil/oms/internal/inventory/postgresrepo"
	"github.com/muhammadjamil/oms/internal/notification"
	notifpg "github.com/muhammadjamil/oms/internal/notification/postgresrepo"
	"github.com/muhammadjamil/oms/internal/observability"
	"github.com/muhammadjamil/oms/internal/order"
	orderpg "github.com/muhammadjamil/oms/internal/order/postgresrepo"
	"github.com/muhammadjamil/oms/internal/payment"
	paymentpg "github.com/muhammadjamil/oms/internal/payment/postgresrepo"
	"github.com/muhammadjamil/oms/internal/platform/postgres"
	"github.com/muhammadjamil/oms/migrations"
)

// version is overridden at build time via -ldflags "-X main.version=...".
// A var (not const) so the linker can inject the real git SHA / tag.
var version = "dev"

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(logger); err != nil {
		logger.Error("service exited with error", "err", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// Shared infra.
	pool, err := postgres.Connect(ctx, cfg.DatabaseURL, postgres.PoolConfig{
		MaxConns:        cfg.DBMaxConns,
		MinConns:        cfg.DBMinConns,
		MaxConnLifetime: cfg.DBConnMaxLifetime,
	})
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := postgres.Migrate(ctx, pool, migrations.FS); err != nil {
		return err
	}
	logger.Info("migrations applied")

	// Shared dependencies injected into every module for testability.
	idgen := func() string { return uuid.NewString() }
	now := func() time.Time { return time.Now().UTC() }

	// --- module construction (composition root) ---
	orderSvc := order.NewService(orderpg.New(pool), idgen, now)
	invSvc := inventory.NewService(invpg.New(pool), now)
	paymentSvc := payment.NewService(paymentpg.New(pool), &payment.StubGateway{}, idgen, now, nil)
	_ = paymentSvc // charge flow is exercised via the webhook + future order-pay endpoint

	// Notification worker (outbox dispatcher) with a stub sender for dev.
	dispatcher := notification.NewDispatcher(notifpg.New(pool), notification.NewStubSender(), logger, notification.Config{
		WorkerCount:  8,
		PollInterval: time.Second,
		MaxAttempts:  3,
		Now:          now,
	})

	// Orchestration layer ties order + inventory + notification into use cases.
	ordering := app.NewOrdering(orderSvc, invSvc, dispatcher, logger, idgen, now)

	// Payment webhook handler (HMAC-verified, dedup'd).
	webhook := payment.NewWebhookHandler(
		payment.NewWebhookProcessor(paymentpg.New(pool), now),
		cfg.PaymentWebhookSecret, logger)

	if cfg.SeedDevInventory {
		if err := seedDevInventory(ctx, pool); err != nil {
			logger.Warn("dev inventory seed failed", "err", err)
		} else {
			logger.Info("dev inventory seeded")
		}
	}

	ready := func(ctx context.Context) error { return pool.Ping(ctx) }

	metrics := observability.NewMetrics()

	// API-key authentication. When API_KEYS is unset (local dev), auth is left
	// nil (disabled) and we warn loudly. Production fail-fast in config.Load
	// guarantees API_KEYS is present, so this is always enabled in prod.
	var authn httpapi.Authenticator
	if cfg.APIKeys != "" {
		v, err := auth.NewVerifier(cfg.APIKeys)
		if err != nil {
			return fmt.Errorf("parse API_KEYS: %w", err)
		}
		authn = v
	} else {
		logger.Warn("API-key authentication DISABLED (API_KEYS unset) — never run this way in production")
	}

	srv := &http.Server{
		Addr: cfg.Addr,
		Handler: httpapi.NewRouter(httpapi.Deps{
			Logger:            logger,
			Version:           version,
			Orders:            ordering,
			Inventory:         invSvc,
			Ready:             ready,
			PaymentWebhook:    webhook,
			Auth:              authn,
			MetricsMiddleware: metrics.Middleware,
			RateLimitPerSec:   100, // global safety valve; tune per workload
			RateLimitBurst:    50,
		}),
		// Timeout ladder: WriteTimeout (20s) > handler timeout (15s, in the
		// middleware) > ReadTimeout (10s). The handler's own deadline must fire
		// FIRST so the client gets a clean 503; if WriteTimeout fired first it
		// would kill the connection mid-response and race the 503.
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      20 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	// Admin server: pprof + Prometheus /metrics, bound to LOOPBACK (cfg.AdminAddr
	// defaults to 127.0.0.1:6060). Profiling dumps and internal metrics are
	// sensitive and a CPU-profile endpoint is a DoS vector — neither belongs on
	// the public interface. Scrape it over a trusted network path (sidecar/SSH).
	adminSrv := &http.Server{
		Addr:              cfg.AdminAddr,
		Handler:           adminMux(metrics.ExposeHandler()),
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		logger.Info("admin server starting (pprof + metrics)", "addr", cfg.AdminAddr)
		if err := adminSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("admin server failed", "err", err)
		}
	}()
	defer func() {
		sc, c := context.WithTimeout(context.Background(), 2*time.Second)
		defer c()
		_ = adminSrv.Shutdown(sc)
	}()

	// Start the background notification dispatcher; it stops when ctx cancels.
	dispatcherDone := make(chan error, 1)
	go func() { dispatcherDone <- dispatcher.Run(ctx) }()

	serverErr := make(chan error, 1)
	go func() {
		logger.Info("OMS starting", "addr", cfg.Addr, "env", cfg.Env, "version", version)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
	}()

	select {
	case err := <-serverErr:
		return err
	case <-ctx.Done():
		logger.Info("shutdown signal received, draining in-flight requests")
	}

	// Drain HTTP first (stop new work), then wait for the dispatcher to finish.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return errors.Join(errors.New("graceful shutdown failed"), err)
	}
	if err := <-dispatcherDone; err != nil && !errors.Is(err, context.Canceled) {
		logger.Error("dispatcher stopped with error", "err", err)
	}
	logger.Info("shutdown complete")
	return nil
}

// adminMux builds the loopback-only admin mux: Go profiling endpoints
// (/debug/pprof/...) plus the Prometheus /metrics handler. Both are sensitive
// and live here, off the public API port.
func adminMux(metricsHandler http.Handler) *http.ServeMux {
	mux := http.NewServeMux()
	mux.Handle("/metrics", metricsHandler)
	mux.HandleFunc("/debug/pprof/", pprof.Index)
	mux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
	mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("/debug/pprof/trace", pprof.Trace)
	return mux
}

// seedDevInventory inserts a few demo SKUs so the place-order flow can reserve
// stock locally. Dev-only convenience; production seeds stock via real flows.
func seedDevInventory(ctx context.Context, pool *pgxpool.Pool) error {
	_, err := pool.Exec(ctx, `
		INSERT INTO inventory (sku, available, reserved) VALUES
			('BOOK-1', 100, 0), ('PEN-9', 500, 0)
		ON CONFLICT (sku) DO NOTHING`)
	return err
}
