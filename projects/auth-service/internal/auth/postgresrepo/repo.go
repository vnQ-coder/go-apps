// Package postgresrepo is the PostgreSQL ADAPTER implementing auth.Repository.
// It is the only place in the codebase that knows SQL. It translates between
// the pure domain types and database rows, and — importantly — maps low-level
// driver errors (unique violations, no-rows) into the domain's SENTINEL errors
// so the rest of the app never sees a raw pgx/Postgres error.
//
// JS: this is your `pg`/`knex`/`prisma` data-access layer, isolated so the
// service layer stays database-agnostic.
package postgresrepo

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/muhammadjamil/auth-service/internal/auth"
)

// uniqueViolation is the Postgres SQLSTATE for a unique-constraint violation.
// We match on it to turn a duplicate-email insert into auth.ErrEmailTaken.
const uniqueViolation = "23505"

// Repo holds the connection pool. pgxpool is a concurrency-safe pool of
// connections — share ONE across the whole app; don't open a connection per
// request. (JS: like a single `pg.Pool` instance.)
type Repo struct {
	pool *pgxpool.Pool
}

// New constructs the adapter. The pool is created and owned by main.go and
// injected here, so this package doesn't dictate pool sizing/lifecycle.
func New(pool *pgxpool.Pool) *Repo {
	return &Repo{pool: pool}
}

// Compile-time check: *Repo MUST satisfy auth.Repository. If a method signature
// drifts, the build fails HERE with a clear message rather than somewhere far
// away. This single line is a cheap, powerful guardrail.
var _ auth.Repository = (*Repo)(nil)

// CreateUser inserts a user, mapping a duplicate email to ErrEmailTaken.
func (r *Repo) CreateUser(ctx context.Context, u auth.User) error {
	const q = `
INSERT INTO auth.users (id, email, password_hash, created_at)
VALUES ($1, $2, $3, $4)`
	_, err := r.pool.Exec(ctx, q, u.ID, u.Email, u.PasswordHash, u.CreatedAt)
	if err != nil {
		// Inspect the typed pg error for the unique-violation SQLSTATE.
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == uniqueViolation {
			return auth.ErrEmailTaken
		}
		return fmt.Errorf("postgresrepo: insert user: %w", err)
	}
	return nil
}

// FindUserByEmail returns the user or auth.ErrUserNotFound.
func (r *Repo) FindUserByEmail(ctx context.Context, email string) (auth.User, error) {
	const q = `
SELECT id, email, password_hash, created_at
FROM auth.users WHERE email = $1`
	return r.scanUser(r.pool.QueryRow(ctx, q, email))
}

// FindUserByID returns the user or auth.ErrUserNotFound.
func (r *Repo) FindUserByID(ctx context.Context, id string) (auth.User, error) {
	const q = `
SELECT id, email, password_hash, created_at
FROM auth.users WHERE id = $1`
	return r.scanUser(r.pool.QueryRow(ctx, q, id))
}

// scanUser centralizes row→User mapping and the no-rows→sentinel translation.
func (r *Repo) scanUser(row pgx.Row) (auth.User, error) {
	var u auth.User
	err := row.Scan(&u.ID, &u.Email, &u.PasswordHash, &u.CreatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return auth.User{}, auth.ErrUserNotFound
		}
		return auth.User{}, fmt.Errorf("postgresrepo: scan user: %w", err)
	}
	return u, nil
}

// CreateRefreshToken persists a refresh-token record (hash only).
func (r *Repo) CreateRefreshToken(ctx context.Context, t auth.RefreshToken) error {
	const q = `
INSERT INTO auth.refresh_tokens (id, user_id, token_hash, expires_at, revoked_at, created_at)
VALUES ($1, $2, $3, $4, $5, $6)`
	_, err := r.pool.Exec(ctx, q,
		t.ID, t.UserID, t.TokenHash, t.ExpiresAt, t.RevokedAt, t.CreatedAt,
	)
	if err != nil {
		return fmt.Errorf("postgresrepo: insert refresh token: %w", err)
	}
	return nil
}

// FindRefreshTokenByHash looks up a token by hash, mapping no-rows to
// ErrTokenInvalid (an unknown token is, from the caller's view, invalid).
func (r *Repo) FindRefreshTokenByHash(ctx context.Context, tokenHash string) (auth.RefreshToken, error) {
	const q = `
SELECT id, user_id, token_hash, expires_at, revoked_at, created_at
FROM auth.refresh_tokens WHERE token_hash = $1`
	row := r.pool.QueryRow(ctx, q, tokenHash)

	var t auth.RefreshToken
	err := row.Scan(&t.ID, &t.UserID, &t.TokenHash, &t.ExpiresAt, &t.RevokedAt, &t.CreatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return auth.RefreshToken{}, auth.ErrTokenInvalid
		}
		return auth.RefreshToken{}, fmt.Errorf("postgresrepo: scan refresh token: %w", err)
	}
	return t, nil
}

// RevokeRefreshToken sets revoked_at=now if not already revoked. Idempotent:
// the WHERE clause means re-revoking is a harmless no-op (0 rows affected), and
// we don't treat 0 rows as an error.
func (r *Repo) RevokeRefreshToken(ctx context.Context, id string, now time.Time) error {
	const q = `
UPDATE auth.refresh_tokens SET revoked_at = $2
WHERE id = $1 AND revoked_at IS NULL`
	_, err := r.pool.Exec(ctx, q, id, now)
	if err != nil {
		return fmt.Errorf("postgresrepo: revoke refresh token: %w", err)
	}
	return nil
}

// Ping checks DB connectivity for the readiness probe.
func (r *Repo) Ping(ctx context.Context) error {
	if err := r.pool.Ping(ctx); err != nil {
		return fmt.Errorf("postgresrepo: ping: %w", err)
	}
	return nil
}
