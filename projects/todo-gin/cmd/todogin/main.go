// Command todogin is the composition root: the ONE place that knows about every
// concrete dependency and wires them together. main() builds config → Mongo →
// repository → WebSocket hub → service (with the hub as its event publisher) →
// Gin router → HTTP server, then runs until a signal triggers graceful shutdown.
//
// Everything below "depends inward": main imports the adapters; the adapters
// import the domain; the domain imports nothing. That single rule is what let us
// reuse todo/service/mongorepo unchanged from the stdlib version and swap only
// the transport for Gin.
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
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"

	apidoc "github.com/muhammadjamil/todo-gin/api"
	"github.com/muhammadjamil/todo-gin/internal/config"
	"github.com/muhammadjamil/todo-gin/internal/realtime"
	"github.com/muhammadjamil/todo-gin/internal/todo"
	"github.com/muhammadjamil/todo-gin/internal/todo/mongorepo"
	"github.com/muhammadjamil/todo-gin/internal/transport/ginhttp"
)

func main() {
	// slog with JSON output: structured logs are the production default — every
	// line is machine-parseable for your log pipeline.
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(log)

	if err := run(log); err != nil {
		log.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	// signal.NotifyContext cancels ctx on SIGINT/SIGTERM. Every long-lived piece
	// (Mongo ops, the hub, the server) derives from this, so one Ctrl-C unwinds
	// the whole program cleanly.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// --- Mongo ---
	mctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	client, err := mongo.Connect(options.Client().ApplyURI(cfg.MongoURI))
	if err != nil {
		return err
	}
	defer func() {
		dc, c := context.WithTimeout(context.Background(), 5*time.Second)
		defer c()
		_ = client.Disconnect(dc)
	}()
	if err := client.Ping(mctx, readpref.Primary()); err != nil {
		return err
	}
	log.Info("connected to mongo", "uri", cfg.MongoURI, "db", cfg.MongoDB)

	db := client.Database(cfg.MongoDB)
	repo := mongorepo.New(db)
	if err := repo.EnsureIndexes(mctx); err != nil {
		return err
	}

	// --- WebSocket hub ---
	// The hub is both the event publisher injected into the service AND the
	// adapter that fans events out to connected sockets. Run it in its own
	// goroutine; it stops when ctx is cancelled.
	hub := realtime.NewHub(log)
	go hub.Run(ctx)

	// --- Service ---
	// Inject uuid for IDs, time.Now for the clock, and the hub as the event
	// publisher. The service emits domain events; the hub broadcasts them.
	svc := todo.NewService(repo, uuid.NewString, time.Now, hub)

	// --- Router (Gin) ---
	router := ginhttp.NewRouter(ginhttp.Deps{
		Service:        svc,
		Hub:            hub,
		Ready:          func(c context.Context) error { return client.Ping(c, readpref.Primary()) },
		Logger:         log,
		OpenAPISpec:    apidoc.OpenAPISpec,
		CORSOrigins:    cfg.CORSAllowedOrigins,
		RateLimitRPS:   cfg.RateLimitRPS,
		RateLimitBurst: cfg.RateLimitBurst,
		TrustedProxies: nil, // direct exposure / local dev: trust no proxy
	})

	srv := &http.Server{
		Addr:              cfg.Addr(),
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
		// NOTE: no WriteTimeout — it would kill long-lived WebSocket connections.
		// The realtime layer enforces its own read/write deadlines per message.
	}

	// Run the server in a goroutine so main can wait on ctx for the shutdown
	// signal.
	serverErr := make(chan error, 1)
	go func() {
		log.Info("todo-gin listening", "addr", cfg.Addr())
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
	}()

	// Block until either the server dies or we get a shutdown signal.
	select {
	case err := <-serverErr:
		return err
	case <-ctx.Done():
		log.Info("shutdown signal received")
	}

	// Graceful shutdown: stop accepting new requests, give in-flight ones up to
	// ShutdownTimeout to finish.
	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancelShutdown()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return err
	}
	log.Info("shutdown complete")
	return nil
}
