// Command todoapi is the entrypoint for the Todo service. main stays THIN: it
// wires dependencies (config, Mongo, repo, service, router), starts the HTTP
// server, and shuts down gracefully. All real logic lives under internal/.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	apidoc "github.com/muhammadjamil/todo-api/api"
	"github.com/muhammadjamil/todo-api/internal/config"
	"github.com/muhammadjamil/todo-api/internal/httpapi"
	redisx "github.com/muhammadjamil/todo-api/internal/platform/redis"
	"github.com/muhammadjamil/todo-api/internal/todo"
	"github.com/muhammadjamil/todo-api/internal/todo/mongorepo"
	"github.com/muhammadjamil/todo-api/internal/todo/rediscache"
)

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

	// signal.NotifyContext cancels ctx on SIGINT/SIGTERM — the modern idiom for
	// turning an OS signal into a cancellable context.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// --- Mongo connection ---
	client, err := mongo.Connect(options.Client().ApplyURI(cfg.MongoURI))
	if err != nil {
		return err
	}
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = client.Disconnect(shutdownCtx)
	}()

	// Connect is lazy — ping now so a bad URI / down DB fails at startup.
	pingCtx, cancelPing := context.WithTimeout(ctx, 5*time.Second)
	defer cancelPing()
	if err := client.Ping(pingCtx, nil); err != nil {
		return err
	}
	logger.Info("connected to mongo", "uri", cfg.MongoURI, "db", cfg.MongoDB)

	db := client.Database(cfg.MongoDB)
	mongoRepo := mongorepo.New(db)
	if err := mongoRepo.EnsureIndexes(ctx); err != nil {
		return err
	}

	// The service depends on the todo.Repository INTERFACE. By default that's the
	// Mongo repo; if Redis is configured and reachable, we transparently wrap it
	// in a caching decorator. The service never knows the difference.
	var repo todo.Repository = mongoRepo
	if cfg.RedisURL != "" {
		rdb, err := redisx.Connect(ctx, cfg.RedisURL)
		if err != nil {
			// Cache is an optimization, not a hard dependency: warn and continue.
			logger.Warn("redis unavailable; running without cache", "err", err)
		} else {
			defer func() { _ = rdb.Close() }()
			repo = rediscache.New(mongoRepo, rdb, cfg.CacheTTL, logger)
			logger.Info("redis cache enabled", "url", cfg.RedisURL, "ttl", cfg.CacheTTL)
		}
	}

	// --- composition root: wire repo -> service -> router ---
	svc := todo.NewService(repo, uuid.NewString, func() time.Time { return time.Now().UTC() })
	ready := func(ctx context.Context) error { return client.Ping(ctx, nil) }

	srv := &http.Server{
		Addr: cfg.Addr(),
		Handler: httpapi.NewRouter(httpapi.Deps{
			Logger:             logger,
			Service:            svc,
			Ready:              ready,
			CORSAllowedOrigins: cfg.CORSAllowedOrigins,
			RateLimitRPS:       cfg.RateLimitRPS,
			RateLimitBurst:     cfg.RateLimitBurst,
			OpenAPISpec:        apidoc.OpenAPISpec,
		}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	serverErr := make(chan error, 1)
	go func() {
		logger.Info("todo-api starting", "addr", cfg.Addr())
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

	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return errors.Join(errors.New("graceful shutdown failed"), err)
	}
	logger.Info("shutdown complete")
	return nil
}
