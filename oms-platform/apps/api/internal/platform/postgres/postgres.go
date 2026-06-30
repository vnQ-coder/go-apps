// Package postgres holds the database connection plumbing shared by all repos:
// building a connection pool and running migrations. It is infrastructure, not
// domain — no business rules live here.
package postgres

import (
	"context"
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// PoolConfig tunes the connection pool. Zero values fall back to sane defaults.
type PoolConfig struct {
	MaxConns        int32
	MinConns        int32
	MaxConnIdleTime time.Duration
	MaxConnLifetime time.Duration
}

// Connect opens a connection POOL (not a single connection) to Postgres.
//
// Why a pool? Opening a TCP+TLS+auth connection per query is brutally slow.
// pgxpool keeps a set of warm connections and hands them out per query. This is
// the single most important database performance setting in any Go service.
func Connect(ctx context.Context, dsn string, pc PoolConfig) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("parse dsn: %w", err)
	}

	// Apply tunables with sensible defaults. Too few = requests queue waiting for
	// a connection; too many = you exhaust Postgres's own max_connections.
	cfg.MaxConns = orInt32(pc.MaxConns, 10)
	cfg.MinConns = orInt32(pc.MinConns, 2)
	cfg.MaxConnIdleTime = orDur(pc.MaxConnIdleTime, 5*time.Minute)
	cfg.MaxConnLifetime = orDur(pc.MaxConnLifetime, 30*time.Minute)

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("create pool: %w", err)
	}

	// NewWithConfig is lazy — it doesn't actually connect until first use. Ping
	// now so a bad DSN/down DB fails at startup, not on the first request.
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping: %w", err)
	}
	return pool, nil
}

func orInt32(v, def int32) int32 {
	if v > 0 {
		return v
	}
	return def
}
func orDur(v, def time.Duration) time.Duration {
	if v > 0 {
		return v
	}
	return def
}

// migrationLockKey is an arbitrary, fixed advisory-lock key. Every instance uses
// the same key, so Postgres serializes migrations: only one process can run them
// at a time, even during a rolling deploy with multiple replicas starting at
// once. (pg advisory locks are per-key, app-defined mutexes inside Postgres.)
const migrationLockKey int64 = 0x4F4D535F4D4947 // "OMS_MIG"

// Migrate applies every embedded .sql migration that has not been applied yet,
// in lexical order. It is safe under concurrency and crash-safe:
//
//   - A session-level ADVISORY LOCK serializes concurrent migrators (no two
//     instances apply DDL at the same time).
//   - A schema_migrations table records which versions are applied, so each
//     file runs exactly once across all boots (not "every boot relying on IF
//     NOT EXISTS").
//   - Each file + its bookkeeping row run in ONE transaction, so a failure
//     leaves no half-applied migration.
//
// Migrations come from an fs.FS (embedded), so the binary is self-contained.
func Migrate(ctx context.Context, pool *pgxpool.Pool, fsys fs.FS) error {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("acquire conn: %w", err)
	}
	defer conn.Release()

	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock($1)", migrationLockKey); err != nil {
		return fmt.Errorf("acquire migration lock: %w", err)
	}
	// Unlock on a fresh context so we still release if ctx was cancelled.
	defer conn.Exec(context.Background(), "SELECT pg_advisory_unlock($1)", migrationLockKey) //nolint:errcheck

	if _, err := conn.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version    TEXT PRIMARY KEY,
			applied_at TIMESTAMPTZ NOT NULL DEFAULT now()
		)`); err != nil {
		return fmt.Errorf("ensure schema_migrations: %w", err)
	}

	files, err := sortedSQLFiles(fsys)
	if err != nil {
		return err
	}

	for _, name := range files {
		var applied bool
		if err := conn.QueryRow(ctx,
			`SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version = $1)`, name).Scan(&applied); err != nil {
			return fmt.Errorf("check migration %s: %w", name, err)
		}
		if applied {
			continue
		}

		body, err := fs.ReadFile(fsys, name)
		if err != nil {
			return fmt.Errorf("read %s: %w", name, err)
		}

		tx, err := conn.Begin(ctx)
		if err != nil {
			return fmt.Errorf("begin %s: %w", name, err)
		}
		if _, err := tx.Exec(ctx, string(body)); err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("apply %s: %w", name, err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations (version) VALUES ($1)`, name); err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("record %s: %w", name, err)
		}
		if err := tx.Commit(ctx); err != nil {
			return fmt.Errorf("commit %s: %w", name, err)
		}
	}
	return nil
}

func sortedSQLFiles(fsys fs.FS) ([]string, error) {
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return nil, fmt.Errorf("read migrations: %w", err)
	}
	var files []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".sql") {
			files = append(files, e.Name())
		}
	}
	sort.Strings(files) // 0001_, 0002_, ...
	return files, nil
}
