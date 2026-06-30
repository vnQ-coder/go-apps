package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"github.com/muhammadjamil/oms/internal/auth"
)

// Middleware is a function that wraps an http.Handler to add behavior
// (logging, auth, recovery...) and returns a new handler. This
// func(http.Handler) http.Handler shape is THE standard middleware contract
// in Go — every router/framework uses it. Composing them is just nesting.
type Middleware func(http.Handler) http.Handler

// chain applies middlewares to a handler. We apply in REVERSE so that the
// first middleware in the list is the OUTERMOST (runs first on the way in,
// last on the way out). chain(h, A, B) => A(B(h)): request flows A -> B -> h.
func chain(h http.Handler, mw ...Middleware) http.Handler {
	for i := len(mw) - 1; i >= 0; i-- {
		h = mw[i](h)
	}
	return h
}

// --- context plumbing for the request ID ---

// ctxKey is an unexported type used as a context key. Using a custom UNEXPORTED
// type (not a string) guarantees no other package can collide with our key —
// the classic Go pattern for context values. Never use a bare string key.
type ctxKey int

const requestIDKey ctxKey = iota

// RequestIDFrom extracts the request ID placed in the context by the
// requestID middleware. Returns "" if absent. Exported so handlers/services
// can log it for correlation.
func RequestIDFrom(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey).(string) // comma-ok: safe even if absent
	return id
}

// requestID assigns each request a unique ID (or honors an inbound
// X-Request-ID from an upstream proxy), stashes it in the context, and echoes
// it in the response header. This is the single thread that lets you trace one
// request across every log line and every service hop.
func requestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Request-ID")
		if id == "" {
			id = newID()
		}
		w.Header().Set("X-Request-ID", id)
		ctx := context.WithValue(r.Context(), requestIDKey, id)
		next.ServeHTTP(w, r.WithContext(ctx)) // pass the enriched request down
	})
}

func newID() string {
	var b [16]byte
	_, _ = rand.Read(b[:]) // crypto/rand never fails in practice on these OSes
	return hex.EncodeToString(b[:])
}

// statusRecorder wraps http.ResponseWriter to capture the status code, which
// the writer otherwise hides after WriteHeader. We need it for access logging.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

// logging emits one structured access-log line per request with method, path,
// status, duration, and the request ID. This is your primary operational
// signal: latency, error rates, and traffic all come from these lines.
func logging(logger *slog.Logger) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}

			next.ServeHTTP(rec, r)

			logger.LogAttrs(r.Context(), slog.LevelInfo, "http_request",
				slog.String("method", r.Method),
				slog.String("path", r.URL.Path),
				slog.Int("status", rec.status),
				slog.Duration("duration", time.Since(start)),
				slog.String("request_id", RequestIDFrom(r.Context())),
			)
		})
	}
}

// recoverPanic turns a panic in any handler into a 500 instead of crashing the
// whole server. A panic in one request must never take down the process and
// every other in-flight request. This is mandatory in production.
func recoverPanic(logger *slog.Logger) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if rec := recover(); rec != nil {
					logger.LogAttrs(r.Context(), slog.LevelError, "panic recovered",
						slog.Any("panic", rec),
						slog.String("request_id", RequestIDFrom(r.Context())),
					)
					writeError(w, r, http.StatusInternalServerError, "internal", "internal server error")
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}

// keyedLimiter holds one token bucket PER client key, so one noisy client can't
// exhaust everyone else's budget (which a single global limiter would allow).
// Stale buckets are swept lazily (on access) to bound memory without a
// background goroutine that would have to be lifecycle-managed.
type keyedLimiter struct {
	mu        sync.Mutex
	buckets   map[string]*bucket
	r         rate.Limit
	burst     int
	ttl       time.Duration
	lastSweep time.Time
}

type bucket struct {
	lim      *rate.Limiter
	lastSeen time.Time
}

func newKeyedLimiter(r rate.Limit, burst int, ttl time.Duration) *keyedLimiter {
	return &keyedLimiter{buckets: map[string]*bucket{}, r: r, burst: burst, ttl: ttl}
}

// allow reports whether the client identified by key may proceed now, creating
// its bucket on first sight and evicting buckets idle longer than ttl.
func (k *keyedLimiter) allow(key string, now time.Time) bool {
	k.mu.Lock()
	defer k.mu.Unlock()

	if now.Sub(k.lastSweep) > k.ttl {
		for kk, b := range k.buckets {
			if now.Sub(b.lastSeen) > k.ttl {
				delete(k.buckets, kk)
			}
		}
		k.lastSweep = now
	}

	b, ok := k.buckets[key]
	if !ok {
		b = &bucket{lim: rate.NewLimiter(k.r, k.burst)}
		k.buckets[key] = b
	}
	b.lastSeen = now
	return b.lim.Allow()
}

// clientKey identifies the caller for rate limiting: by authenticated key id
// when present, otherwise by source IP (used for public paths like the webhook).
func clientKey(r *http.Request) string {
	if p, ok := auth.PrincipalFrom(r.Context()); ok {
		return "key:" + p.KeyID
	}
	return "ip:" + clientIP(r)
}

// clientIP returns the connecting peer's IP. We deliberately do NOT trust
// X-Forwarded-For by default — it is client-controlled and spoofing it would let
// an attacker evade per-IP limits. Behind a trusted proxy, parse XFF only after
// validating the proxy hop (a future TrustProxy config).
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// rateLimit applies a PER-CLIENT token bucket (r tokens/sec, burst b). Over the
// limit returns 429 immediately (shed load) rather than queueing.
//
// Caveat: the buckets are in-process, so behind N replicas the effective limit
// is r×N and uncoordinated. A distributed limiter (Redis) is the next step for
// strict cross-replica fairness.
func rateLimit(r rate.Limit, burst int) Middleware {
	kl := newKeyedLimiter(r, burst, 10*time.Minute)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if !kl.allow(clientKey(req), time.Now()) {
				writeError(w, req, http.StatusTooManyRequests, "rate_limited", "too many requests")
				return
			}
			next.ServeHTTP(w, req)
		})
	}
}

// timeout bounds how long a handler may run. When it fires, the request's
// context is cancelled (so DB queries etc. abort) and the client gets 503.
// We'll lean on this context cancellation heavily once real DB work exists.
func timeout(d time.Duration) Middleware {
	return func(next http.Handler) http.Handler {
		return http.TimeoutHandler(next, d, `{"error":{"code":"timeout","message":"request timed out"}}`)
	}
}
