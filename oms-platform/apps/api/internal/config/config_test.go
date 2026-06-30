package config

import (
	"strings"
	"testing"
	"time"
)

func TestLoadDefaults(t *testing.T) {
	// t.Setenv sets an env var JUST for this test and auto-restores it after.
	// It also forbids running the test in parallel (env is process-global),
	// which is exactly the safety we want. Here we clear the vars to defaults.
	t.Setenv("PORT", "")
	t.Setenv("APP_ENV", "")
	t.Setenv("SHUTDOWN_TIMEOUT_SECONDS", "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Addr != ":8090" {
		t.Errorf("Addr: got %q, want %q", cfg.Addr, ":8090")
	}
	if cfg.Env != "development" {
		t.Errorf("Env: got %q, want %q", cfg.Env, "development")
	}
	if cfg.ShutdownTimeout != 10*time.Second {
		t.Errorf("ShutdownTimeout: got %v, want %v", cfg.ShutdownTimeout, 10*time.Second)
	}
}

func TestLoadOverrides(t *testing.T) {
	t.Setenv("PORT", "9999")
	t.Setenv("APP_ENV", "production")
	t.Setenv("SHUTDOWN_TIMEOUT_SECONDS", "30")
	// Production now requires these; supply them so this override test is about
	// overrides, not the fail-fast (which has its own test below).
	t.Setenv("API_KEYS", "ops:secret:read|write")
	t.Setenv("PAYMENT_WEBHOOK_SECRET", "whsec")
	t.Setenv("DATABASE_URL", "postgres://u:p@db:5432/oms")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Addr != ":9999" {
		t.Errorf("Addr: got %q, want %q", cfg.Addr, ":9999")
	}
	if cfg.Env != "production" {
		t.Errorf("Env: got %q, want %q", cfg.Env, "production")
	}
	if cfg.ShutdownTimeout != 30*time.Second {
		t.Errorf("ShutdownTimeout: got %v, want %v", cfg.ShutdownTimeout, 30*time.Second)
	}
	if cfg.AdminAddr != "127.0.0.1:6060" {
		t.Errorf("AdminAddr default: got %q", cfg.AdminAddr)
	}
}

func TestLoadInvalidTimeout(t *testing.T) {
	t.Setenv("SHUTDOWN_TIMEOUT_SECONDS", "not-a-number")

	_, err := Load()
	if err == nil {
		t.Fatal("expected an error for non-numeric timeout, got nil")
	}
}

func TestLoadProductionRequiresSecrets(t *testing.T) {
	t.Setenv("APP_ENV", "production")
	t.Setenv("SHUTDOWN_TIMEOUT_SECONDS", "")
	t.Setenv("API_KEYS", "")               // missing
	t.Setenv("PAYMENT_WEBHOOK_SECRET", "") // missing
	t.Setenv("DATABASE_URL", "")           // missing

	_, err := Load()
	if err == nil {
		t.Fatal("expected fail-fast error in production with missing secrets, got nil")
	}
	for _, want := range []string{"API_KEYS", "PAYMENT_WEBHOOK_SECRET", "DATABASE_URL"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q should mention %q", err.Error(), want)
		}
	}
}

func TestLoadDevelopmentAllowsEmptySecrets(t *testing.T) {
	t.Setenv("APP_ENV", "development")
	t.Setenv("API_KEYS", "")
	t.Setenv("PAYMENT_WEBHOOK_SECRET", "")
	t.Setenv("SHUTDOWN_TIMEOUT_SECONDS", "")

	if _, err := Load(); err != nil {
		t.Fatalf("development must not require secrets: %v", err)
	}
}
