package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strings"
	"time"
)

// ctxKey is an unexported type for context keys. Using a private type (rather
// than a bare string) guarantees no other package can collide with our keys —
// a standard Go idiom for context values.
type ctxKey int

const (
	ctxKeyRequestID ctxKey = iota
	ctxKeyUserID
	ctxKeyLogger
)

// Middleware is the classic decorator signature: takes a handler, returns a
// wrapped handler. We compose them like an onion around the router.
//
// JS: identical idea to Express middleware (req, res, next), just expressed as
// function composition instead of a next() callback.
type Middleware func(http.Handler) http.Handler

// chain applies middlewares so the FIRST listed runs OUTERMOST (first on the
// way in, last on the way out). Order matters: requestID → logging → recovery.
func chain(h http.Handler, mws ...Middleware) http.Handler {
	for i := len(mws) - 1; i >= 0; i-- {
		h = mws[i](h)
	}
	return h
}

// requestIDMiddleware assigns a unique ID to every request and stashes it in
// the context + response header. This is the thread you pull to trace one
// request across all its log lines (and across services).
func requestIDMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Request-ID")
		if id == "" {
			id = newRequestID()
		}
		w.Header().Set("X-Request-ID", id)
		ctx := context.WithValue(r.Context(), ctxKeyRequestID, id)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// loggingMiddleware logs one structured access line per request and injects a
// request-scoped slog.Logger (pre-tagged with the request ID) into the context
// so downstream handlers log with the same correlation ID.
func loggingMiddleware(base *slog.Logger) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			reqID, _ := r.Context().Value(ctxKeyRequestID).(string)
			logger := base.With("request_id", reqID)

			// Wrap the ResponseWriter to capture the status code, which the
			// stdlib doesn't expose after the fact.
			sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}

			ctx := context.WithValue(r.Context(), ctxKeyLogger, logger)
			next.ServeHTTP(sw, r.WithContext(ctx))

			logger.Info("http_request",
				"method", r.Method,
				"path", r.URL.Path,
				"status", sw.status,
				"duration_ms", time.Since(start).Milliseconds(),
				"remote", r.RemoteAddr,
			)
		})
	}
}

// recoveryMiddleware turns a panic in any handler into a clean 500 instead of
// crashing the whole server. It logs the stack trace for debugging but tells
// the client only "internal server error". This is the last line of defense.
//
// JS: like a top-level error-handling middleware that catches thrown errors so
// one bad route doesn't take down the process.
func recoveryMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				logger := loggerFrom(r.Context())
				logger.Error("http_panic",
					"err", rec,
					"stack", string(debug.Stack()),
				)
				// If nothing was written yet, send a clean 500.
				writeError(w, http.StatusInternalServerError, "internal", "internal server error")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// authMiddleware protects routes. It extracts a Bearer access token, verifies
// it via the auth service, and injects the resulting user ID into the context.
// On any failure it short-circuits with 401 and the handler never runs.
func (s *Server) authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := r.Header.Get("Authorization")
		// Expect exactly "Bearer <token>".
		const prefix = "Bearer "
		if !strings.HasPrefix(header, prefix) {
			writeError(w, http.StatusUnauthorized, "unauthorized", "missing bearer token")
			return
		}
		token := strings.TrimSpace(strings.TrimPrefix(header, prefix))
		if token == "" {
			writeError(w, http.StatusUnauthorized, "unauthorized", "missing bearer token")
			return
		}

		userID, err := s.svc.VerifyAccessToken(token)
		if err != nil {
			// Reuse the central mapping so expired/invalid get precise codes.
			errorResponse(w, loggerFrom(r.Context()), err)
			return
		}

		ctx := context.WithValue(r.Context(), ctxKeyUserID, userID)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// --- helpers ---------------------------------------------------------------

// statusWriter remembers the status code written, which the stdlib
// ResponseWriter doesn't otherwise let us read back.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

// newRequestID returns a random 128-bit hex id. crypto/rand so IDs aren't
// guessable/collidable.
func newRequestID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		// Extremely unlikely; fall back to a timestamp-based id.
		return time.Now().UTC().Format("20060102150405.000000000")
	}
	return hex.EncodeToString(b)
}

// loggerFrom returns the request-scoped logger, or the default if absent (e.g.
// a panic before logging middleware ran).
func loggerFrom(ctx context.Context) *slog.Logger {
	if l, ok := ctx.Value(ctxKeyLogger).(*slog.Logger); ok {
		return l
	}
	return slog.Default()
}

// userIDFrom returns the authenticated user id injected by authMiddleware.
func userIDFrom(ctx context.Context) (string, bool) {
	id, ok := ctx.Value(ctxKeyUserID).(string)
	return id, ok
}
