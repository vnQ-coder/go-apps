package db

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// pgxConn is the minimal subset of pgx connection behaviour the migration
// runner needs. Defining it locally lets us accept either a *pgxpool.Conn or a
// raw *pgx.Conn, and keeps the migrate code honest about what it uses.
type pgxConn interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	Begin(ctx context.Context) (pgx.Tx, error)
}

// NewPool builds and verifies a pgx connection pool from a DSN.
//
// WHY ping here: a pool created with New() is lazy — it doesn't connect until
// first use. We Ping so that a bad DSN or down database surfaces at boot, where
// it's easy to diagnose, rather than on the first HTTP request.
//
// NOTE: per the project's infra note, the live DB at :5433 may be unreachable;
// callers should treat a NewPool error as fatal at startup.
func NewPool(ctx context.Context, dsn string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("db: parse dsn: %w", err)
	}

	// Reasonable production-ish pool defaults.
	cfg.MaxConns = 10
	cfg.MinConns = 1
	cfg.MaxConnIdleTime = 5 * time.Minute
	cfg.MaxConnLifetime = 1 * time.Hour

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("db: create pool: %w", err)
	}

	// Bound the initial connectivity check so a hung network doesn't hang boot.
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("db: ping: %w", err)
	}
	return pool, nil
}
