package postgresrepo

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

// migrationsFS embeds the .sql files into the binary at compile time. //go:embed
// means there are NO loose SQL files to ship alongside the binary — migrations
// travel inside the executable. The directory is read at build time.
//
// JS: comparable to bundling SQL with your app, but here it's a first-class
// language feature rather than a webpack/rollup loader hack.
//
//go:embed migrations/*.sql
var migrationsFS embed.FS

// advisoryLockKey is an arbitrary, app-chosen 64-bit constant. pg_advisory_lock
// uses it as a mutex name. ANY value works as long as this service always uses
// the SAME one — that's what serializes migrations across instances.
const advisoryLockKey int64 = 0x4155_5448_4D49_4752 // "AUTHMIGR" in hex-ish

// Migrate applies all pending migrations exactly once, safely, even if several
// instances of this service boot simultaneously (rolling deploy / k8s replicas).
//
// HOW it's multi-instance-safe:
//  1. We take a SESSION-level Postgres ADVISORY LOCK. Only one connection in
//     the whole cluster can hold it; everyone else BLOCKS until it's released.
//     So migrations never run concurrently.
//  2. A `auth.schema_migrations` table records which versions are applied.
//  3. Each migration file runs in its OWN transaction. A file either fully
//     applies (and its version is recorded in the same tx) or rolls back.
//
// Analogy: the advisory lock is the single bathroom key in an office — only one
// person migrates at a time; the schema_migrations table is the sign-in sheet
// recording who already went.
func Migrate(ctx context.Context, pool *pgxpool.Pool) error {
	// Grab a dedicated connection from the pool for the lock's lifetime. The
	// advisory lock is tied to THIS session, so we must hold the same conn.
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("migrate: acquiring connection: %w", err)
	}
	defer conn.Release()

	// Block until we hold the cluster-wide migration lock.
	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock($1)", advisoryLockKey); err != nil {
		return fmt.Errorf("migrate: acquiring advisory lock: %w", err)
	}
	// Always release the lock, even on error, so other instances can proceed.
	defer func() {
		_, _ = conn.Exec(ctx, "SELECT pg_advisory_unlock($1)", advisoryLockKey)
	}()

	// Ensure the schema + bookkeeping table exist before we read them.
	if err := ensureMigrationsTable(ctx, conn); err != nil {
		return err
	}

	applied, err := appliedVersions(ctx, conn)
	if err != nil {
		return err
	}

	files, err := migrationFiles()
	if err != nil {
		return err
	}

	for _, f := range files {
		if applied[f.version] {
			continue // already applied; skip
		}
		if err := applyOne(ctx, conn, f); err != nil {
			return fmt.Errorf("migrate: applying %s: %w", f.name, err)
		}
	}
	return nil
}

// ensureMigrationsTable creates the schema and the version-tracking table. Note
// it lives INSIDE the `auth` schema, keeping all our objects together.
func ensureMigrationsTable(ctx context.Context, conn *pgxpool.Conn) error {
	const ddl = `
CREATE SCHEMA IF NOT EXISTS auth;
CREATE TABLE IF NOT EXISTS auth.schema_migrations (
    version    TEXT PRIMARY KEY,
    applied_at TIMESTAMPTZ NOT NULL DEFAULT now()
);`
	if _, err := conn.Exec(ctx, ddl); err != nil {
		return fmt.Errorf("migrate: creating schema_migrations: %w", err)
	}
	return nil
}

// appliedVersions returns the set of versions already recorded as applied.
func appliedVersions(ctx context.Context, conn *pgxpool.Conn) (map[string]bool, error) {
	rows, err := conn.Query(ctx, "SELECT version FROM auth.schema_migrations")
	if err != nil {
		return nil, fmt.Errorf("migrate: reading applied versions: %w", err)
	}
	defer rows.Close()

	applied := make(map[string]bool)
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, fmt.Errorf("migrate: scanning version: %w", err)
		}
		applied[v] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("migrate: iterating versions: %w", err)
	}
	return applied, nil
}

// migration pairs a filename/version with its SQL body.
type migration struct {
	version string // e.g. "0001_init"
	name    string // filename, for error messages
	sql     string
}

// migrationFiles reads + sorts the embedded .sql files. Sorting by name gives a
// deterministic, lexical order (0001, 0002, ...), so migrations always apply in
// the intended sequence.
func migrationFiles() ([]migration, error) {
	entries, err := fs.ReadDir(migrationsFS, "migrations")
	if err != nil {
		return nil, fmt.Errorf("migrate: reading embedded migrations: %w", err)
	}

	var out []migration
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql") {
			continue
		}
		body, err := migrationsFS.ReadFile("migrations/" + e.Name())
		if err != nil {
			return nil, fmt.Errorf("migrate: reading %s: %w", e.Name(), err)
		}
		out = append(out, migration{
			version: strings.TrimSuffix(e.Name(), ".sql"),
			name:    e.Name(),
			sql:     string(body),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].version < out[j].version })
	return out, nil
}

// applyOne runs a single migration in ITS OWN transaction and records its
// version in the SAME transaction. Coupling the DDL and the bookkeeping insert
// means we can never end up "applied but unrecorded" (or vice versa).
func applyOne(ctx context.Context, conn *pgxpool.Conn, m migration) error {
	tx, err := conn.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	// Rollback is a no-op if we already committed; safe to always defer.
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, m.sql); err != nil {
		return fmt.Errorf("exec sql: %w", err)
	}
	if _, err := tx.Exec(ctx,
		"INSERT INTO auth.schema_migrations (version) VALUES ($1)", m.version,
	); err != nil {
		return fmt.Errorf("record version: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}
