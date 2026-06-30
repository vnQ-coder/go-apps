// Package config loads and validates all runtime configuration from the
// environment. We follow the 12-factor app principle: config lives in the
// environment, NOT in code or checked-in files. This keeps secrets (like the
// JWT signing key) out of the repo and lets the same binary run in dev/prod.
//
// Analogy: think of this as the "settings panel" of the app. main.go reads it
// ONCE at startup and hands the typed struct down to everything else. Nothing
// deeper in the app ever touches os.Getenv again — config is centralized.
//
// JS: in Node you'd typically use `dotenv` + `process.env.PORT` scattered
// around, or a `convict`/`zod` schema. Here we parse + validate once into a
// strongly-typed struct, and fail fast if something required is missing.
package config

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

// Config is the fully-parsed, validated configuration. Every field is a real
// Go type (time.Duration, int) rather than a raw string, so the rest of the
// program never re-parses env values.
type Config struct {
	Port        int           // HTTP listen port. Default 8082.
	DatabaseURL string        // pgx connection DSN.
	JWTSecret   []byte        // HMAC signing key for access tokens. REQUIRED.
	AccessTTL   time.Duration // Lifetime of an access JWT (short, e.g. 15m).
	RefreshTTL  time.Duration // Lifetime of a refresh token (long, e.g. 720h).
}

// Default values live as constants so they are documented in one place.
const (
	defaultPort        = 8082
	defaultDatabaseURL = "postgres://copilot:copilot@localhost:5433/oms?sslmode=disable"
	defaultAccessTTL   = 15 * time.Minute
	defaultRefreshTTL  = 30 * 24 * time.Hour // 30 days
)

// Load reads configuration from the environment, applies defaults, validates,
// and returns a typed Config. It returns an error (instead of panicking) so
// the caller — main.go — decides how to handle a bad config. We "fail fast":
// a misconfigured process should refuse to start rather than serve traffic
// with, say, an empty signing key.
//
// JS: equivalent to a `loadConfig()` that throws if `process.env.JWT_SECRET`
// is unset, called at the top of your server entrypoint.
func Load() (Config, error) {
	cfg := Config{
		Port:        defaultPort,
		DatabaseURL: getEnv("DATABASE_URL", defaultDatabaseURL),
		AccessTTL:   defaultAccessTTL,
		RefreshTTL:  defaultRefreshTTL,
	}

	// PORT — optional, must be a valid integer if present.
	if v := os.Getenv("PORT"); v != "" {
		p, err := strconv.Atoi(v)
		if err != nil {
			return Config{}, fmt.Errorf("config: invalid PORT %q: %w", v, err)
		}
		cfg.Port = p
	}

	// JWT_SECRET — REQUIRED. An empty signing key would let anyone forge
	// tokens, so we refuse to boot without it. This is the single most
	// important fail-fast check in the whole config.
	secret := os.Getenv("JWT_SECRET")
	if secret == "" {
		return Config{}, fmt.Errorf("config: JWT_SECRET is required but empty")
	}
	cfg.JWTSecret = []byte(secret)

	// ACCESS_TTL / REFRESH_TTL — optional Go durations like "15m", "720h".
	if v := os.Getenv("ACCESS_TTL"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			return Config{}, fmt.Errorf("config: invalid ACCESS_TTL %q: %w", v, err)
		}
		cfg.AccessTTL = d
	}
	if v := os.Getenv("REFRESH_TTL"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			return Config{}, fmt.Errorf("config: invalid REFRESH_TTL %q: %w", v, err)
		}
		cfg.RefreshTTL = d
	}

	return cfg, nil
}

// getEnv returns the env var or a fallback. A tiny helper to keep Load tidy.
//
// JS: `process.env[key] ?? fallback`.
func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
