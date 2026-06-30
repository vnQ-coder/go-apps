// Package db owns the database connection pool and schema migrations.
//
// WHAT: a tiny, dependency-free migration runner. Migrations are .sql files
// embedded into the binary via go:embed and applied in filename order, each in
// its own transaction, guarded by a Postgres advisory lock and tracked in a
// jobs.schema_migrations version table.
//
// WHY embed + advisory lock:
//   - Embedding means the binary is self-contained; no "where are the .sql
//     files in prod" problems.
//   - The advisory lock means if two instances boot at once, only one runs
//     migrations; the other waits, then sees them already applied. No races.
//
// Analogy: the advisory lock is a "DO NOT ENTER, RENOVATION IN PROGRESS" sign
// on the schema. Whoever grabs it renovates; everyone else waits in the lobby.
//
// JS: equivalent to node-pg-migrate / Prisma Migrate, but hand-rolled in ~80
// lines because the stdlib + pgx is all we need.
package db

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"sort"

	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed all:migrations
var migrationsFS embed.FS

// migrationLockKey is an arbitrary but fixed 64-bit key for pg_advisory_lock.
// Any value works as long as it's stable and unlikely to collide with another
// subsystem's advisory lock in the same database.
const migrationLockKey int64 = 0x6A4F42515545 // "jOBQUE" ish.

// Migrate applies all pending migrations against the pool. It is idempotent:
// running it repeatedly is a no-op once everything is applied.
func Migrate(ctx context.Context, pool *pgxpool.Pool) error {
	files, err := loadMigrations()
	if err != nil {
		return err
	}

	// Acquire a session-scoped advisory lock so only one instance migrates.
	// We grab a dedicated connection because the lock is tied to the session.
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("migrate: acquire conn: %w", err)
	}
	defer conn.Release()

	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock($1)", migrationLockKey); err != nil {
		return fmt.Errorf("migrate: acquire advisory lock: %w", err)
	}
	// Always release the lock, even on error.
	defer func() {
		_, _ = conn.Exec(ctx, "SELECT pg_advisory_unlock($1)", migrationLockKey)
	}()

	// Ensure the schema + version table exist before we consult them.
	if err := ensureVersionTable(ctx, conn); err != nil {
		return err
	}

	applied, err := appliedVersions(ctx, conn)
	if err != nil {
		return err
	}

	for _, f := range files {
		if applied[f.version] {
			continue // Already applied; skip.
		}
		if err := applyOne(ctx, conn, f); err != nil {
			return fmt.Errorf("migrate: applying %s: %w", f.name, err)
		}
	}
	return nil
}

// migrationFile is one embedded .sql file with its derived version (the leading
// numeric prefix, e.g. "0001").
type migrationFile struct {
	version string
	name    string
	body    string
}

// loadMigrations reads and sorts the embedded migration files.
func loadMigrations() ([]migrationFile, error) {
	entries, err := fs.ReadDir(migrationsFS, "migrations")
	if err != nil {
		return nil, fmt.Errorf("migrate: read embedded migrations: %w", err)
	}

	var files []migrationFile
	for _, e := range entries {
		if e.IsDir() || len(e.Name()) < 5 || e.Name()[len(e.Name())-4:] != ".sql" {
			continue
		}
		body, err := migrationsFS.ReadFile("migrations/" + e.Name())
		if err != nil {
			return nil, fmt.Errorf("migrate: read %s: %w", e.Name(), err)
		}
		// Version is the filename up to the first underscore (e.g. "0001").
		version := e.Name()
		for i, r := range e.Name() {
			if r == '_' {
				version = e.Name()[:i]
				break
			}
		}
		files = append(files, migrationFile{version: version, name: e.Name(), body: string(body)})
	}

	// Apply in lexical filename order — that's why we zero-pad (0001, 0002…).
	sort.Slice(files, func(i, j int) bool { return files[i].name < files[j].name })
	return files, nil
}

// ensureVersionTable creates the schema + schema_migrations table if missing.
func ensureVersionTable(ctx context.Context, conn pgxConn) error {
	const ddl = `
CREATE SCHEMA IF NOT EXISTS jobs;
CREATE TABLE IF NOT EXISTS jobs.schema_migrations (
    version     TEXT PRIMARY KEY,
    applied_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);`
	if _, err := conn.Exec(ctx, ddl); err != nil {
		return fmt.Errorf("migrate: ensure version table: %w", err)
	}
	return nil
}

// appliedVersions returns the set of versions already recorded.
func appliedVersions(ctx context.Context, conn pgxConn) (map[string]bool, error) {
	rows, err := conn.Query(ctx, "SELECT version FROM jobs.schema_migrations")
	if err != nil {
		return nil, fmt.Errorf("migrate: query applied: %w", err)
	}
	defer rows.Close()

	applied := make(map[string]bool)
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, fmt.Errorf("migrate: scan applied: %w", err)
		}
		applied[v] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("migrate: iterate applied: %w", err)
	}
	return applied, nil
}

// applyOne runs a single migration file in ONE transaction, then records its
// version. One-tx-per-file means a failing migration rolls back fully — the DB
// is never left half-migrated.
func applyOne(ctx context.Context, conn pgxConn, f migrationFile) error {
	tx, err := conn.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	// Rollback is a no-op after a successful Commit, so this defer is safe.
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, f.body); err != nil {
		return fmt.Errorf("exec sql: %w", err)
	}
	if _, err := tx.Exec(ctx,
		"INSERT INTO jobs.schema_migrations (version) VALUES ($1)", f.version); err != nil {
		return fmt.Errorf("record version: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}
