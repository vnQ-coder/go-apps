// Topic 06: Typed configuration from environment variables (12-factor style).
//
// WHAT: Load config from env vars into a typed struct, with sensible DEFAULTS
//
//	for optional values and FAIL-FAST for required/invalid ones. Parse strings
//	into real types (int, bool, time.Duration) up front.
//
// WHY: 12-factor apps keep config in the environment, not in code. Loading it
//
//	ONCE into a typed struct means the rest of your program never touches
//	os.Getenv and never re-parses strings — and bad config crashes at startup,
//	not at 3am under load.
//
// ANALOGY: Config loading is airport check-in. You verify every passenger
//
//	(env var) has a valid ticket once at the gate. If something's wrong, they
//	don't board at all (fail-fast) — far better than discovering it mid-flight.
//
// JS: Node devs use `process.env.PORT` scattered everywhere, often with
//
//	dotenv + no type checks. Here we centralize parsing and validation, turning
//	stringly-typed env into a strongly-typed Config the compiler understands.
package main

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"
)

// Config is the single typed source of truth for runtime settings.
type Config struct {
	Port        int           // required-ish, but we provide a default
	Env         string        // "dev" | "prod"
	DatabaseURL string        // REQUIRED: no sensible default, must be supplied
	Timeout     time.Duration // parsed from something like "5s"
	Debug       bool          // parsed from "true"/"false"/"1"/"0"
}

// Load reads the environment and returns a validated Config, or an error listing
// EVERY problem found (so you fix them all in one go, not one per restart).
func Load(getenv func(string) string) (Config, error) {
	var problems []string

	// Helper: optional string with a default.
	str := func(key, def string) string {
		if v := getenv(key); v != "" {
			return v
		}
		return def
	}

	cfg := Config{
		Env: str("APP_ENV", "dev"),
	}

	// Optional int with default + validation.
	cfg.Port = 8080
	if raw := getenv("PORT"); raw != "" {
		if n, err := strconv.Atoi(raw); err != nil {
			problems = append(problems, fmt.Sprintf("PORT %q is not an integer", raw))
		} else if n < 1 || n > 65535 {
			problems = append(problems, fmt.Sprintf("PORT %d out of range 1..65535", n))
		} else {
			cfg.Port = n
		}
	}

	// Optional duration with default. time.ParseDuration handles "5s", "200ms".
	cfg.Timeout = 5 * time.Second
	if raw := getenv("TIMEOUT"); raw != "" {
		if d, err := time.ParseDuration(raw); err != nil {
			problems = append(problems, fmt.Sprintf("TIMEOUT %q is not a duration (try \"5s\")", raw))
		} else {
			cfg.Timeout = d
		}
	}

	// Optional bool with default false. strconv.ParseBool accepts 1/t/T/true...
	if raw := getenv("DEBUG"); raw != "" {
		if b, err := strconv.ParseBool(raw); err != nil {
			problems = append(problems, fmt.Sprintf("DEBUG %q is not a boolean", raw))
		} else {
			cfg.Debug = b
		}
	}

	// REQUIRED value: fail if missing. This is the fail-fast core.
	cfg.DatabaseURL = getenv("DATABASE_URL")
	if cfg.DatabaseURL == "" {
		problems = append(problems, "DATABASE_URL is required")
	}

	if len(problems) > 0 {
		// Join all problems into one error; caller logs and exits non-zero.
		return Config{}, errors.New("invalid config: " + fmt.Sprint(problems))
	}
	return cfg, nil
}

func main() {
	// We inject getenv as a function so this is TESTABLE without mutating the
	// real process environment. (Real main would pass os.Getenv.)
	// JS: equivalent to dependency-injecting process.env for testability.

	// --- Demo 1: missing required var -> fail-fast ---
	empty := func(string) string { return "" }
	if _, err := Load(empty); err != nil {
		fmt.Println("Demo 1 (empty env):", err)
	}

	// --- Demo 2: a fully valid env ---
	fakeEnv := map[string]string{
		"PORT":         "9090",
		"APP_ENV":      "prod",
		"DATABASE_URL": "postgres://localhost/oms",
		"TIMEOUT":      "3s",
		"DEBUG":        "true",
	}
	get := func(k string) string { return fakeEnv[k] }
	cfg, err := Load(get)
	if err != nil {
		fmt.Println("unexpected error:", err)
		os.Exit(1)
	}
	fmt.Printf("Demo 2 (valid env): %+v\n", cfg)

	// --- Demo 3: bad values are all reported together ---
	bad := map[string]string{"PORT": "abc", "TIMEOUT": "soon", "DATABASE_URL": ""}
	if _, err := Load(func(k string) string { return bad[k] }); err != nil {
		fmt.Println("Demo 3 (bad env):", err)
	}

	fmt.Println("done")
}
