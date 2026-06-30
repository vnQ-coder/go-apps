// Package auth is the HEART of the service: the domain model + business rules.
// It is deliberately free of HTTP, SQL, and framework code. That separation is
// the whole point of "hexagonal" (ports & adapters) architecture:
//
//	httpapi (adapter) ─▶ auth.Service (core) ─▶ Repository (port) ◀─ postgresrepo (adapter)
//
// The core defines the INTERFACES it needs (the "ports") and depends only on
// them. Adapters on the outside implement those interfaces. The core never
// imports an adapter, so you could swap Postgres for MySQL, or net/http for
// gRPC, without touching a single business rule.
//
// Analogy: the Service is a chef. The Repository is "a fridge" — the chef
// states what a fridge must do (store/fetch ingredients) but doesn't care if
// it's a Samsung or an LG. main.go plugs in the real fridge.
//
// JS: in an Express app this is your "service layer" / use-cases, with the
// Express routes and the Postgres `pg` queries kept in separate modules.
package auth

import (
	"errors"
	"time"
)

// User is the domain entity. Notice there are NO json or db struct tags here:
// the domain shouldn't know how it's serialized to JSON or stored in SQL. Each
// adapter owns its own mapping. This keeps the core pure.
type User struct {
	ID           string    // Opaque unique ID (UUID-ish string from idgen).
	Email        string    // Unique, normalized to lowercase.
	PasswordHash string    // bcrypt hash. We NEVER store or log plaintext.
	CreatedAt    time.Time // When the account was created (UTC).
}

// RefreshToken is the persisted record for a single refresh token. Crucially
// we store only the SHA-256 HASH of the token, never the plaintext — same
// reasoning as password hashing. If the DB leaks, the hashes are useless for
// minting new access tokens.
type RefreshToken struct {
	ID        string     // Row ID.
	UserID    string     // Owner.
	TokenHash string     // hex(sha256(plaintext)). Plaintext lives only client-side.
	ExpiresAt time.Time  // Absolute expiry.
	RevokedAt *time.Time // nil = active; non-nil = revoked (logout or rotation).
	CreatedAt time.Time
}

// IsActive reports whether the token can still be used at time `now`: not
// revoked and not expired. Centralizing this rule means the Service and tests
// agree on exactly one definition of "usable".
func (t RefreshToken) IsActive(now time.Time) bool {
	if t.RevokedAt != nil {
		return false
	}
	return now.Before(t.ExpiresAt)
}

// --- Sentinel errors -------------------------------------------------------
//
// Sentinel errors are package-level error values callers compare with
// errors.Is(). They form the stable "vocabulary" between the core and the
// HTTP layer: handlers map each sentinel to an HTTP status WITHOUT knowing the
// gory internal cause. We never leak a raw DB error to a client.
//
// JS: equivalent to exporting typed error classes (class EmailTakenError
// extends Error) and `if (err instanceof EmailTakenError) res.status(409)`.
var (
	ErrEmailTaken         = errors.New("auth: email already registered")
	ErrInvalidCredentials = errors.New("auth: invalid email or password")
	ErrUserNotFound       = errors.New("auth: user not found")
	ErrWeakPassword       = errors.New("auth: password does not meet strength requirements")
	ErrInvalidEmail       = errors.New("auth: invalid email address")
	ErrTokenInvalid       = errors.New("auth: token is invalid")
	ErrTokenExpired       = errors.New("auth: token is expired")
	ErrTokenRevoked       = errors.New("auth: token is revoked")
)
