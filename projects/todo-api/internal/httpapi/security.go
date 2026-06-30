package httpapi

import (
	"net"
	"net/http"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// --- CORS -----------------------------------------------------------------
//
// CORS (Cross-Origin Resource Sharing) is a BROWSER security rule: a page at
// site-a.com cannot read responses from your API at site-b.com unless your API
// explicitly allows it via Access-Control-* headers. This middleware adds those
// headers and answers the browser's preflight OPTIONS request.
//
// JS: this is exactly what the `cors` npm package does for Express.
func cors(allowed []string) Middleware {
	allowAny := false
	set := make(map[string]bool, len(allowed))
	for _, o := range allowed {
		if o == "*" {
			allowAny = true
		}
		set[o] = true
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			origin := r.Header.Get("Origin")
			if origin != "" && (allowAny || set[origin]) {
				if allowAny {
					w.Header().Set("Access-Control-Allow-Origin", "*")
				} else {
					// Echo the specific origin and Vary so caches don't mix them up.
					w.Header().Set("Access-Control-Allow-Origin", origin)
					w.Header().Add("Vary", "Origin")
				}
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, DELETE, OPTIONS")
				w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
				w.Header().Set("Access-Control-Max-Age", "300")
			}
			// Preflight: the browser sends OPTIONS before the real request to ask
			// "am I allowed?". Answer 204 and stop — no business logic runs.
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// --- Security headers (the "helmet" equivalent) ---------------------------
//
// These response headers harden the browser against common attacks. They are
// the Go equivalent of Express's `helmet` middleware. (We deliberately do NOT
// set a global Content-Security-Policy here because the /docs page needs a
// relaxed one — it sets its own.)
func secureHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")         // don't MIME-sniff
		h.Set("X-Frame-Options", "DENY")                   // no clickjacking via <iframe>
		h.Set("Referrer-Policy", "no-referrer")            // don't leak the URL on outbound links
		h.Set("Cross-Origin-Opener-Policy", "same-origin") // isolate the browsing context
		h.Set("Permissions-Policy", "geolocation=(), camera=(), microphone=()")
		next.ServeHTTP(w, r)
	})
}

// --- Per-client rate limiting ---------------------------------------------
//
// One token bucket PER client (keyed by IP) so one noisy client can't exhaust
// everyone's budget. Stale buckets are swept lazily to bound memory without a
// background goroutine.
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

// rateLimit returns 429 when a client exceeds r requests/sec (with burst).
func rateLimit(r float64, burst int) Middleware {
	kl := newKeyedLimiter(rate.Limit(r), burst, 10*time.Minute)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if !kl.allow(clientIP(req), time.Now()) {
				w.Header().Set("Retry-After", "1")
				writeError(w, req, http.StatusTooManyRequests, "rate_limited", "too many requests")
				return
			}
			next.ServeHTTP(w, req)
		})
	}
}

// clientIP returns the connecting peer's IP. We do NOT trust X-Forwarded-For by
// default (it's client-spoofable); behind a trusted proxy you'd parse it after
// validating the proxy hop.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
