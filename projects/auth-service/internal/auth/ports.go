package auth

import (
	"context"
	"time"
)

// This file declares the "ports" — the interfaces the Service depends on.
// They are defined HERE, in the consumer package, on purpose. This is the Go
// idiom "accept interfaces, return structs" plus "the consumer owns the
// interface". The Postgres adapter doesn't dictate the shape; the Service
// states exactly what it needs, and the adapter conforms.
//
// JS: there's no compile-time interface in plain JS, so you'd lean on
// duck-typing or a DI container. Go makes the contract explicit and checked.

// Repository is everything the Service needs to persist auth state. A single
// interface keeps the dependency surface small. The Postgres adapter (and the
// in-memory fake used in tests) both satisfy it.
//
// Convention: ctx is ALWAYS the first parameter, so callers can cancel /
// time-bound every DB call. Errors are returned, never panicked.
type Repository interface {
	// CreateUser inserts a new user. It MUST return ErrEmailTaken if the
	// email already exists (the adapter maps the unique-violation to it).
	CreateUser(ctx context.Context, u User) error

	// FindUserByEmail returns the user or ErrUserNotFound.
	FindUserByEmail(ctx context.Context, email string) (User, error)

	// FindUserByID returns the user or ErrUserNotFound.
	FindUserByID(ctx context.Context, id string) (User, error)

	// CreateRefreshToken persists a refresh-token record (hash only).
	CreateRefreshToken(ctx context.Context, t RefreshToken) error

	// FindRefreshTokenByHash looks a token up by its SHA-256 hash, or
	// returns ErrTokenInvalid if no such row exists.
	FindRefreshTokenByHash(ctx context.Context, tokenHash string) (RefreshToken, error)

	// RevokeRefreshToken marks a token revoked (sets revoked_at=now). It is
	// idempotent: revoking an already-revoked token is not an error.
	RevokeRefreshToken(ctx context.Context, id string, now time.Time) error

	// Ping checks DB connectivity for the readiness probe.
	Ping(ctx context.Context) error
}

// IDGenerator produces unique IDs for new rows. Injected (rather than calling a
// UUID lib directly) so tests can use a deterministic generator.
//
// JS: like passing in a `uuidv4`-compatible function so you can stub it.
type IDGenerator interface {
	NewID() string
}

// Clock abstracts "what time is it now". Injecting the clock is THE trick that
// makes time-dependent logic (token expiry, rotation) testable without sleeps:
// a fake clock lets a test jump 16 minutes into the future instantly.
//
// JS: like injecting a `now()` function instead of calling `Date.now()`
// directly so Jest fake timers aren't even needed.
type Clock interface {
	Now() time.Time
}

// TokenIssuer mints and verifies access tokens (the JWT half). Defined as a
// port so the Service depends on the capability, not on the jwt library. The
// concrete HS256 implementation lives in jwt.go in this same package.
type TokenIssuer interface {
	// Issue returns a signed access token for the user, valid for ttl.
	Issue(userID string, now time.Time, ttl time.Duration) (string, error)
	// Verify checks the signature + expiry and returns the subject (userID).
	Verify(token string, now time.Time) (userID string, err error)
}
