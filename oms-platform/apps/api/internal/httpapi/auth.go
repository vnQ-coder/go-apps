package httpapi

import (
	"log/slog"
	"net/http"
	"strings"

	"github.com/muhammadjamil/oms/internal/auth"
)

// Authenticator verifies a presented bearer token into a Principal. The HTTP
// layer depends on this narrow interface (not the concrete *auth.Verifier) so
// tests can substitute a fake and main injects the real one.
type Authenticator interface {
	Verify(token string) (auth.Principal, error)
}

// publicPaths are exempt from API-key authentication:
//   - health/readiness/version probes (called by orchestrators, no creds),
//   - the payment webhook, which authenticates itself via HMAC (it has no API
//     key — the provider isn't one of our internal callers).
//
// Everything else requires a valid key.
func isPublicPath(p string) bool {
	switch p {
	case "/healthz", "/readyz", "/version", "/webhooks/payment":
		return true
	default:
		return false
	}
}

// bearerToken extracts the token from an "Authorization: Bearer <token>" header.
// The scheme is case-insensitive per RFC 6750; the token is returned verbatim.
func bearerToken(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if len(h) >= 7 && strings.EqualFold(h[:7], "bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return ""
}

// authenticate rejects any non-public request that lacks a valid API key, and
// on success injects the Principal into the request context for downstream
// authorization and per-client rate limiting.
func authenticate(a Authenticator) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if isPublicPath(r.URL.Path) {
				next.ServeHTTP(w, r)
				return
			}
			p, err := a.Verify(bearerToken(r))
			if err != nil {
				writeError(w, r, http.StatusUnauthorized, "unauthenticated", "missing or invalid API key")
				return
			}
			next.ServeHTTP(w, r.WithContext(auth.WithPrincipal(r.Context(), p)))
		})
	}
}

// requiredScope maps an HTTP method to the scope it needs: safe methods need
// read, everything else needs write.
func requiredScope(method string) auth.Scope {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return auth.ScopeRead
	default:
		return auth.ScopeWrite
	}
}

// authorize enforces scope at the boundary: a read key cannot perform writes.
// Public paths carry no principal and are skipped (they have their own auth or
// none by design). A missing principal on a protected path is a 401 — it means
// authenticate did not run, which is a wiring bug, so we fail closed.
func authorize(logger *slog.Logger) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if isPublicPath(r.URL.Path) {
				next.ServeHTTP(w, r)
				return
			}
			p, ok := auth.PrincipalFrom(r.Context())
			if !ok {
				logger.Error("authorize: no principal on protected path (auth middleware misordered?)",
					slog.String("path", r.URL.Path))
				writeError(w, r, http.StatusUnauthorized, "unauthenticated", "missing or invalid API key")
				return
			}
			if need := requiredScope(r.Method); !p.Has(need) {
				writeError(w, r, http.StatusForbidden, "forbidden", "insufficient scope")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
