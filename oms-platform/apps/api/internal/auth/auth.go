// Package auth provides API-key (bearer token) authentication for the OMS API.
//
// Topology note: the API's only callers are trusted services (the web
// dashboard's server-side proxy, internal tools), not end-users. So we
// authenticate CALLERS with scoped service keys rather than running a full
// user/OIDC stack. Each key carries coarse scopes (read / write). JWT/OIDC is
// the documented upgrade path if end-user identity is ever needed.
package auth

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
)

// Scope is a coarse capability a key may hold.
type Scope string

const (
	ScopeRead  Scope = "read"
	ScopeWrite Scope = "write"
)

func parseScope(s string) (Scope, error) {
	switch Scope(s) {
	case ScopeRead:
		return ScopeRead, nil
	case ScopeWrite:
		return ScopeWrite, nil
	default:
		return "", fmt.Errorf("unknown scope %q", s)
	}
}

// ErrUnauthenticated is returned when a presented token matches no configured
// key. It is a sentinel so the HTTP layer maps it to 401.
var ErrUnauthenticated = errors.New("unauthenticated")

// Principal is the authenticated caller derived from a valid key.
type Principal struct {
	KeyID  string
	Scopes []Scope
}

// Has reports whether the principal holds scope s.
func (p Principal) Has(s Scope) bool {
	for _, have := range p.Scopes {
		if have == s {
			return true
		}
	}
	return false
}

// apiKey is one configured credential. We store the SHA-256 of the secret, not
// the secret itself: it avoids holding plaintext and gives a fixed-size,
// high-entropy lookup handle.
type apiKey struct {
	id     string
	scopes []Scope
}

// Verifier authenticates presented tokens against the configured keys. Keys are
// indexed by the SHA-256 digest of their secret, so verification is an O(1) map
// lookup on the digest: it neither scales with the number of keys (no timing
// signal about how many exist) nor compares secrets byte-by-byte. The digest is
// a 256-bit value, so a lookup "match" is cryptographically equivalent to
// knowing the secret.
type Verifier struct {
	byHash map[[32]byte]apiKey
}

// NewVerifier parses a key spec string of the form:
//
//	id:secret:scope|scope,id2:secret2:scope
//
// e.g. "ops:s3cret:read|write,dash:abc:read". An empty spec yields a Verifier
// with no keys (used in development, where auth may be disabled). Parsing is
// strict: malformed entries, empty fields, unknown scopes, and duplicate ids
// are rejected so a typo never silently grants or drops access.
func NewVerifier(spec string) (*Verifier, error) {
	v := &Verifier{byHash: map[[32]byte]apiKey{}}
	if strings.TrimSpace(spec) == "" {
		return v, nil
	}
	seenID := map[string]bool{}
	for _, entry := range strings.Split(spec, ",") {
		parts := strings.Split(entry, ":")
		if len(parts) != 3 {
			return nil, fmt.Errorf("auth: malformed key entry %q (want id:secret:scopes)", entry)
		}
		id := strings.TrimSpace(parts[0])
		secret := strings.TrimSpace(parts[1])
		if id == "" || secret == "" {
			return nil, fmt.Errorf("auth: key entry %q has empty id or secret", entry)
		}
		if seenID[id] {
			return nil, fmt.Errorf("auth: duplicate key id %q", id)
		}
		var scopes []Scope
		for _, raw := range strings.Split(parts[2], "|") {
			sc, err := parseScope(strings.TrimSpace(raw))
			if err != nil {
				return nil, fmt.Errorf("auth: key %q: %w", id, err)
			}
			scopes = append(scopes, sc)
		}
		hash := sha256.Sum256([]byte(secret))
		if _, dup := v.byHash[hash]; dup {
			return nil, fmt.Errorf("auth: key %q reuses a secret already assigned to another key", id)
		}
		seenID[id] = true
		v.byHash[hash] = apiKey{id: id, scopes: scopes}
	}
	return v, nil
}

// Verify authenticates a presented bearer token, returning the Principal it maps
// to or ErrUnauthenticated. Verification hashes the token and looks the digest
// up in the key map — O(1), independent of the number of configured keys, and
// it never compares secrets byte-by-byte (no timing oracle on the secret).
func (v *Verifier) Verify(token string) (Principal, error) {
	if token == "" {
		return Principal{}, ErrUnauthenticated
	}
	k, ok := v.byHash[sha256.Sum256([]byte(token))]
	if !ok {
		return Principal{}, ErrUnauthenticated
	}
	return Principal{KeyID: k.id, Scopes: k.scopes}, nil
}

// --- context propagation ---

type ctxKey int

const principalKey ctxKey = iota

// WithPrincipal returns a context carrying the authenticated principal.
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalKey, p)
}

// PrincipalFrom extracts the principal from the context. ok is false if the
// request was not authenticated (e.g. a public route).
func PrincipalFrom(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(principalKey).(Principal)
	return p, ok
}
