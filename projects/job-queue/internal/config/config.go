// Package config loads typed configuration from environment variables.
//
// WHAT: A single struct describing every knob the service needs, plus a Load()
// that reads the environment, applies defaults, and validates.
//
// WHY: Centralizing config keeps the "12-factor" promise — the binary is built
// once and configured per-environment via env vars. No globals, no surprises.
//
// Analogy: think of this as the settings panel of an appliance. The hardware
// (code) is fixed; the dials (env) decide how it behaves in your kitchen.
//
// JS: In a Node/BullMQ app you'd reach for `dotenv` + `process.env.PORT ?? 8083`.
// Here we do the same parsing by hand, but with explicit types and validation
// so a bad value fails fast at boot instead of at 3am in production.
package config

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

// Config is the fully-resolved, validated runtime configuration.
type Config struct {
	Port         string        // HTTP listen port (e.g. "8083").
	DatabaseURL  string        // pgx connection string (DSN).
	WorkerCount  int           // Number of worker goroutines in the pool.
	PollInterval time.Duration // How often the pool polls for due jobs.
	MaxAttempts  int           // Default max retry attempts before a job is dead-lettered.
}

// Default values. Kept as constants so they're documented in one place.
const (
	defaultPort         = "8083"
	defaultDatabaseURL  = "postgres://copilot:copilot@localhost:5433/oms?sslmode=disable"
	defaultWorkerCount  = 4
	defaultPollInterval = 1 * time.Second
	defaultMaxAttempts  = 5
)

// Load reads configuration from the environment, applying defaults for any
// unset variable, then validates the result.
//
// WHY return an error instead of panicking: the composition root (main) decides
// how to react to a bad config; a library should never call os.Exit for you.
func Load() (Config, error) {
	cfg := Config{
		Port:         getEnv("PORT", defaultPort),
		DatabaseURL:  getEnv("DATABASE_URL", defaultDatabaseURL),
		WorkerCount:  defaultWorkerCount,
		PollInterval: defaultPollInterval,
		MaxAttempts:  defaultMaxAttempts,
	}

	// WORKER_COUNT — bounds the concurrency of the pool.
	if v := os.Getenv("WORKER_COUNT"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return Config{}, fmt.Errorf("config: invalid WORKER_COUNT %q: %w", v, err)
		}
		cfg.WorkerCount = n
	}

	// POLL_INTERVAL — Go duration syntax, e.g. "500ms", "2s".
	if v := os.Getenv("POLL_INTERVAL"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			return Config{}, fmt.Errorf("config: invalid POLL_INTERVAL %q: %w", v, err)
		}
		cfg.PollInterval = d
	}

	// MAX_ATTEMPTS — retry ceiling.
	if v := os.Getenv("MAX_ATTEMPTS"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return Config{}, fmt.Errorf("config: invalid MAX_ATTEMPTS %q: %w", v, err)
		}
		cfg.MaxAttempts = n
	}

	if err := cfg.validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// validate enforces invariants the rest of the program may safely assume.
func (c Config) validate() error {
	if c.WorkerCount < 1 {
		return fmt.Errorf("config: WORKER_COUNT must be >= 1, got %d", c.WorkerCount)
	}
	if c.PollInterval <= 0 {
		return fmt.Errorf("config: POLL_INTERVAL must be > 0, got %s", c.PollInterval)
	}
	if c.MaxAttempts < 1 {
		return fmt.Errorf("config: MAX_ATTEMPTS must be >= 1, got %d", c.MaxAttempts)
	}
	return nil
}

// getEnv returns the env var or a fallback when unset/empty.
func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
