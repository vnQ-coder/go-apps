package auth

import (
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// HS256Issuer implements TokenIssuer using HMAC-SHA256 signed JWTs. HS256 uses
// a single shared secret for both signing and verifying (symmetric). That's
// fine for a service that both issues AND verifies its own tokens. (If a third
// party needed to verify without being able to sign, you'd reach for RS256 /
// asymmetric keys instead.)
//
// JS: this is your `jsonwebtoken` wrapper: jwt.sign(payload, secret,
// {algorithm:'HS256', expiresIn:'15m'}) and jwt.verify(token, secret,
// {algorithms:['HS256']}).
type HS256Issuer struct {
	secret []byte
}

// NewHS256Issuer constructs the issuer. The secret comes from config (REQUIRED,
// validated non-empty there).
func NewHS256Issuer(secret []byte) *HS256Issuer {
	return &HS256Issuer{secret: secret}
}

// Issue builds and signs an access token. We set:
//   - sub: the user ID (the "subject" — who the token is about)
//   - iat: issued-at, for auditing/clock-skew tooling
//   - exp: expiry; the library rejects expired tokens on Verify
//
// We pass `now` in (rather than calling time.Now) so issuance is driven by the
// injected Clock and is fully deterministic in tests.
func (s *HS256Issuer) Issue(userID string, now time.Time, ttl time.Duration) (string, error) {
	claims := jwt.RegisteredClaims{
		Subject:   userID,
		IssuedAt:  jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := token.SignedString(s.secret)
	if err != nil {
		return "", fmt.Errorf("auth: signing access token: %w", err)
	}
	return signed, nil
}

// Verify parses + validates a token and returns its subject (the user ID).
//
// SECURITY — the most important lines in this file:
//
//  1. jwt.WithValidMethods([]string{"HS256"}) is an explicit algorithm
//     ALLOWLIST. Without it, an attacker can set the token header to
//     alg=none (no signature) or swap HS256↔RS256 to bypass verification.
//     This is the infamous "alg=none / JWT algorithm confusion" attack class.
//     We reject anything that isn't exactly HS256.
//
//  2. The keyfunc double-checks the concrete signing method is HMAC before
//     handing over the secret — defense in depth.
//
//  3. jwt.WithTimeFunc(...) feeds the injected clock so expiry checks are
//     deterministic in tests.
//
// JS: the equivalent footgun is calling jwt.verify(token, secret) WITHOUT the
// {algorithms:['HS256']} option — always pass it.
func (s *HS256Issuer) Verify(token string, now time.Time) (string, error) {
	parsed, err := jwt.ParseWithClaims(
		token,
		&jwt.RegisteredClaims{},
		func(t *jwt.Token) (any, error) {
			// Defense in depth: confirm the signing method really is HMAC.
			if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
				return nil, fmt.Errorf("auth: unexpected signing method %v", t.Header["alg"])
			}
			return s.secret, nil
		},
		jwt.WithValidMethods([]string{"HS256"}), // the allowlist — rejects alg=none
		jwt.WithTimeFunc(func() time.Time { return now }),
	)
	if err != nil {
		// Distinguish "expired" from other failures so the API can return a
		// precise reason, but collapse everything else into ErrTokenInvalid
		// so we never leak internal parser details to clients.
		switch {
		case isExpiredErr(err):
			return "", fmt.Errorf("%w: %v", ErrTokenExpired, err)
		default:
			return "", fmt.Errorf("%w: %v", ErrTokenInvalid, err)
		}
	}

	claims, ok := parsed.Claims.(*jwt.RegisteredClaims)
	if !ok || !parsed.Valid || claims.Subject == "" {
		return "", ErrTokenInvalid
	}
	return claims.Subject, nil
}

// isExpiredErr reports whether the jwt error chain includes the expiry error.
// jwt/v5's sentinel errors are errors.Is-compatible, so this is a one-liner.
func isExpiredErr(err error) bool {
	return errors.Is(err, jwt.ErrTokenExpired)
}
