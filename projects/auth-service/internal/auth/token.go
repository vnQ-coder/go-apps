package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
)

// This file deals with the REFRESH token, which is NOT a JWT. It's an opaque,
// high-entropy random string. The server keeps only its SHA-256 hash; the
// plaintext is returned to the client exactly once and never persisted.
//
// Why not a JWT for refresh? Because we need to REVOKE refresh tokens (logout,
// rotation). A stateless JWT can't be revoked without extra machinery. An
// opaque token backed by a DB row gives us a revoked_at column — trivial,
// auditable revocation.

const refreshTokenBytes = 32 // 256 bits of entropy. Unguessable.

// generateRefreshToken returns (plaintext, sha256hash). The plaintext goes to
// the client; the hash is what we store. crypto/rand is a CRYPTOGRAPHICALLY
// SECURE RNG — never use math/rand for security tokens (it's predictable).
//
// JS: crypto.randomBytes(32).toString('hex') for the plaintext, and
// crypto.createHash('sha256').update(plain).digest('hex') for the stored hash.
func generateRefreshToken() (plaintext, hash string, err error) {
	buf := make([]byte, refreshTokenBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", "", fmt.Errorf("auth: generating refresh token: %w", err)
	}
	plaintext = hex.EncodeToString(buf)
	hash = hashToken(plaintext)
	return plaintext, hash, nil
}

// hashToken returns hex(sha256(token)). We use a plain (fast) hash here, NOT
// bcrypt: bcrypt is for low-entropy human passwords that must resist brute
// force. A refresh token already has 256 bits of entropy, so it's
// un-brute-forceable; a fast hash is correct and lets us index/look it up.
func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// constantTimeEqual compares two hex strings without leaking timing info.
// Although we look refresh tokens up BY their hash (so the DB does the match),
// we use this for any direct comparison to stay in the constant-time habit and
// avoid timing side-channels.
//
// JS: crypto.timingSafeEqual(Buffer.from(a), Buffer.from(b)).
func constantTimeEqual(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}
