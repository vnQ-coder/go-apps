// Package config loads runtime configuration from the environment.
//
// Why a package, and why env vars? A service must run unchanged across
// laptop, CI, staging, and prod — only its *configuration* differs. The
// 12-Factor rule: config comes from the environment, never hardcoded.
// Centralizing it here means there is exactly ONE place that reads os.Getenv,
// so the rest of the code just receives a typed Config struct.
package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config is the typed, validated configuration for the whole service.
// Everything downstream takes this struct (or pieces of it) instead of
// reaching into os.Getenv themselves. That keeps env-parsing in one spot
// and makes the rest of the code trivially testable (just build a Config).
type Config struct {
	Addr            string        // TCP listen address, e.g. ":8090"
	Env             string        // "development" | "production" etc.
	ShutdownTimeout time.Duration // how long to drain in-flight requests
	DatabaseURL     string        // Postgres DSN

	// Connection pool tunables (0 => library defaults applied in postgres.Connect).
	DBMaxConns        int32
	DBMinConns        int32
	DBConnMaxLifetime time.Duration

	PaymentWebhookSecret string // HMAC shared secret for payment webhooks
	SeedDevInventory     bool   // dev convenience: seed demo SKUs at startup

	APIKeys   string // API-key spec for internal/auth.NewVerifier (id:secret:scopes,...)
	AdminAddr string // loopback admin listener for pprof + metrics
}

// Load reads configuration from the environment, applies defaults, and
// validates. It returns (Config, error) — the idiomatic Go pair: the value
// on success, or a non-nil error explaining what was wrong. Callers MUST
// check the error; there are no exceptions to fall back on.
func Load() (Config, error) {
	cfg := Config{
		Addr:            ":" + getenv("PORT", "8090"),
		Env:             getenv("APP_ENV", "development"),
		ShutdownTimeout: 10 * time.Second,
		// Default points at the shared copilot-postgres, db "oms".
		DatabaseURL: getenv("DATABASE_URL", "postgres://copilot:copilot@localhost:5433/oms?sslmode=disable"),

		DBMaxConns:        int32(getInt("DB_MAX_CONNS", 10)),
		DBMinConns:        int32(getInt("DB_MIN_CONNS", 2)),
		DBConnMaxLifetime: time.Duration(getInt("DB_CONN_MAX_LIFETIME_SECONDS", 1800)) * time.Second,

		// No baked-in default secret: an unset webhook secret means "not
		// configured", which we reject in production below. A shipped default
		// secret is equivalent to no secret at all.
		PaymentWebhookSecret: os.Getenv("PAYMENT_WEBHOOK_SECRET"),
		// Seeding demo SKUs defaults OFF and is force-disabled in production
		// below — a dev convenience must never run against a prod database.
		SeedDevInventory: getenv("SEED_DEV_INVENTORY", "false") == "true",

		APIKeys: os.Getenv("API_KEYS"),
		// pprof + metrics bind to loopback by default — never the public
		// interface. Override only behind a trusted network boundary.
		AdminAddr: getenv("ADMIN_ADDR", "127.0.0.1:6060"),
	}

	// Only override the default if the operator explicitly set the var.
	if v := os.Getenv("SHUTDOWN_TIMEOUT_SECONDS"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			// %w WRAPS the underlying error so callers can inspect it with
			// errors.Is / errors.As. This is the modern Go error-chaining idiom.
			return Config{}, fmt.Errorf("config: invalid SHUTDOWN_TIMEOUT_SECONDS %q: %w", v, err)
		}
		if n <= 0 {
			return Config{}, fmt.Errorf("config: SHUTDOWN_TIMEOUT_SECONDS must be > 0, got %d", n)
		}
		cfg.ShutdownTimeout = time.Duration(n) * time.Second
	}

	// Fail fast in production on missing required configuration. A service that
	// boots without auth keys or a webhook secret is a security incident waiting
	// to happen — refuse to start rather than run wide open. In development these
	// may be empty (auth disabled, local webhook testing).
	if cfg.Env == "production" {
		var missing []string
		if cfg.APIKeys == "" {
			missing = append(missing, "API_KEYS")
		}
		if cfg.PaymentWebhookSecret == "" {
			missing = append(missing, "PAYMENT_WEBHOOK_SECRET")
		}
		if os.Getenv("DATABASE_URL") == "" {
			missing = append(missing, "DATABASE_URL")
		}
		if len(missing) > 0 {
			return Config{}, fmt.Errorf("config: required in production but unset: %s", strings.Join(missing, ", "))
		}
		// Belt and braces: never seed demo data into a production database, even
		// if the env var was set.
		cfg.SeedDevInventory = false
	}

	return cfg, nil
}

// getenv returns the env var if set and non-empty, otherwise def.
// Lowercase name = unexported = private to this package. Helpers like this
// stay internal so they don't leak into the package's public API.
func getenv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// getInt parses an int env var, returning def on empty/invalid input.
func getInt(key string, def int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}
