// Package config loads typed application configuration from environment
// variables. Keeping all env-var reads in ONE place means the rest of the
// program never touches os.Getenv directly — it receives a fully-validated
// Config struct. Think of it as the "settings parser" you'd put at the top of
// a Node app.
//
// JS: in Express you might sprinkle `process.env.PORT || 8081` throughout the
// codebase, or use a `dotenv` + a config module. Here we centralize it and
// return a strongly-typed struct so a typo like `cfg.Prot` won't compile.
package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds every runtime setting the service needs. Fields are exported
// (capitalized) so other packages can read them.
type Config struct {
	// Port is the TCP port the HTTP server listens on.
	Port int
	// MongoURI is the connection string for MongoDB.
	MongoURI string
	// MongoDB is the database name inside the Mongo server.
	MongoDB string
	// ShutdownTimeout bounds how long graceful shutdown waits for in-flight
	// requests to finish before forcibly closing.
	ShutdownTimeout time.Duration

	// CORSAllowedOrigins is the list of browser origins allowed to call the API.
	// "*" allows any (fine for a public, credential-less API; tighten in prod).
	CORSAllowedOrigins []string
	// RateLimitRPS / RateLimitBurst control the per-client token bucket.
	RateLimitRPS   float64
	RateLimitBurst int
	// RedisURL points at the cache. Empty disables caching (the app still works,
	// just hits Mongo every time).
	RedisURL string
	// CacheTTL is how long a cached todo stays valid.
	CacheTTL time.Duration
}

// Load reads configuration from the environment, applying sane defaults.
// It returns an error if a provided value is malformed (e.g. PORT="abc"),
// because failing loudly at startup beats a confusing crash later.
//
// JS: equivalent to a `loadConfig()` that throws if a required var is bad.
func Load() (Config, error) {
	cfg := Config{
		Port:            8081,
		MongoURI:        "mongodb://localhost:27017",
		MongoDB:         "todo-db",
		ShutdownTimeout: 10 * time.Second,
	}

	// getenv returns the env value if set & non-empty, otherwise the fallback.
	// A tiny closure keeps the parsing below readable.
	getenv := func(key, fallback string) string {
		if v := os.Getenv(key); v != "" {
			return v
		}
		return fallback
	}

	if p := os.Getenv("PORT"); p != "" {
		// strconv.Atoi parses a base-10 int. Unlike JS's loose `Number("8081x")`,
		// Go reports an explicit error for bad input.
		port, err := strconv.Atoi(p)
		if err != nil {
			return Config{}, fmt.Errorf("config: invalid PORT %q: %w", p, err)
		}
		cfg.Port = port
	}

	cfg.MongoURI = getenv("MONGO_URI", cfg.MongoURI)
	cfg.MongoDB = getenv("MONGO_DB", cfg.MongoDB)

	// CORS_ALLOWED_ORIGINS is a comma-separated list; default "*".
	cfg.CORSAllowedOrigins = splitCSV(getenv("CORS_ALLOWED_ORIGINS", "*"))

	rps, err := strconv.ParseFloat(getenv("RATE_LIMIT_RPS", "20"), 64)
	if err != nil {
		return Config{}, fmt.Errorf("config: invalid RATE_LIMIT_RPS: %w", err)
	}
	cfg.RateLimitRPS = rps
	burst, err := strconv.Atoi(getenv("RATE_LIMIT_BURST", "40"))
	if err != nil {
		return Config{}, fmt.Errorf("config: invalid RATE_LIMIT_BURST: %w", err)
	}
	cfg.RateLimitBurst = burst

	cfg.RedisURL = getenv("REDIS_URL", "redis://localhost:6379/0")
	ttl, err := strconv.Atoi(getenv("CACHE_TTL_SECONDS", "60"))
	if err != nil {
		return Config{}, fmt.Errorf("config: invalid CACHE_TTL_SECONDS: %w", err)
	}
	cfg.CacheTTL = time.Duration(ttl) * time.Second

	return cfg, nil
}

// splitCSV splits "a, b ,c" into ["a","b","c"], trimming spaces and dropping
// empties.
func splitCSV(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// Addr returns the ":port" string http.Server expects.
func (c Config) Addr() string {
	return fmt.Sprintf(":%d", c.Port)
}
