package ginhttp

import (
	"net"
	"net/http"
	"sync"
	"time"

	"log/slog"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"golang.org/x/time/rate"
)

// This file is the middleware stack, written as Gin's gin.HandlerFunc. A Gin
// middleware is just a handler that calls c.Next() to continue the chain (or
// c.Abort() to stop it). That's the whole framework idea: handlers and
// middleware are the same type, composed in order.
//
// We deliberately hand-roll these (instead of pulling gin-contrib for each)
// because the goal is to LEARN the framework — and because these mirror the
// production middleware we already wrote for the stdlib version, so you can see
// the same concepts expressed in Gin.

// requestID assigns each request a correlation ID (honoring an inbound
// X-Request-ID if present) and stores it on the context + response header.
func requestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.GetHeader("X-Request-ID")
		if id == "" {
			id = uuid.NewString()
		}
		c.Set(requestIDKey, id)
		c.Writer.Header().Set("X-Request-ID", id)
		c.Next()
	}
}

// requestLogger emits one structured slog line per request AFTER it completes,
// including status, latency, and the request ID. c.Next() runs the rest of the
// chain; everything after it is the "response" phase.
func requestLogger(log *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		log.Info("http request",
			"method", c.Request.Method,
			"path", c.Request.URL.Path,
			"status", c.Writer.Status(),
			"bytes", c.Writer.Size(),
			"latency_ms", time.Since(start).Milliseconds(),
			"client_ip", c.ClientIP(),
			"request_id", c.GetString(requestIDKey),
		)
	}
}

// recovery converts a panic in any downstream handler into a clean 500 (using
// our uniform error envelope) instead of crashing the process. Gin ships
// gin.Recovery(), but we use ours so the body matches every other error.
func recovery(log *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if r := recover(); r != nil {
				log.Error("panic recovered", "panic", r, "path", c.Request.URL.Path,
					"request_id", c.GetString(requestIDKey))
				respondError(c, http.StatusInternalServerError, "internal", "internal server error")
				c.Abort()
			}
		}()
		c.Next()
	}
}

// secureHeaders sets defensive response headers (the "helmet" set). We do NOT
// set a global Content-Security-Policy here — a JSON API doesn't render HTML, and
// a strict CSP would break the /docs Swagger page (which sets its own).
func secureHeaders() gin.HandlerFunc {
	return func(c *gin.Context) {
		h := c.Writer.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Permissions-Policy", "geolocation=(), microphone=(), camera=()")
		c.Next()
	}
}

// cors implements a small, explicit CORS policy. If "*" is allowed we echo it;
// otherwise we reflect the Origin only when it's on the allow-list (required to
// combine credentials with a specific origin). Preflight OPTIONS short-circuits
// with 204.
func cors(allowed []string) gin.HandlerFunc {
	allowAll := false
	set := make(map[string]struct{}, len(allowed))
	for _, o := range allowed {
		if o == "*" {
			allowAll = true
		}
		set[o] = struct{}{}
	}
	return func(c *gin.Context) {
		origin := c.GetHeader("Origin")
		if origin != "" {
			if allowAll {
				c.Writer.Header().Set("Access-Control-Allow-Origin", "*")
			} else if _, ok := set[origin]; ok {
				c.Writer.Header().Set("Access-Control-Allow-Origin", origin)
				c.Writer.Header().Add("Vary", "Origin")
			}
			c.Writer.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, DELETE, OPTIONS")
			c.Writer.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-Request-ID")
			c.Writer.Header().Set("Access-Control-Max-Age", "600")
		}
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}

// --- rate limiting --------------------------------------------------------

// keyedLimiter holds one token bucket per client IP. A real fleet would use a
// shared store (Redis) so limits hold across instances; per-instance in-memory
// is the right default for a single-node service and a clear teaching example.
type keyedLimiter struct {
	mu      sync.Mutex
	buckets map[string]*rate.Limiter
	rps     rate.Limit
	burst   int
}

func newKeyedLimiter(rps float64, burst int) *keyedLimiter {
	return &keyedLimiter{
		buckets: make(map[string]*rate.Limiter),
		rps:     rate.Limit(rps),
		burst:   burst,
	}
}

func (k *keyedLimiter) get(key string) *rate.Limiter {
	k.mu.Lock()
	defer k.mu.Unlock()
	l, ok := k.buckets[key]
	if !ok {
		l = rate.NewLimiter(k.rps, k.burst)
		k.buckets[key] = l
	}
	return l
}

// rateLimit rejects requests that exceed the per-client token bucket with 429 +
// Retry-After. We key on Gin's c.ClientIP() (which respects the trusted-proxy
// configuration set on the engine) rather than trusting a raw XFF header.
func rateLimit(k *keyedLimiter) gin.HandlerFunc {
	return func(c *gin.Context) {
		ip := clientIP(c)
		if !k.get(ip).Allow() {
			c.Writer.Header().Set("Retry-After", "1")
			respondError(c, http.StatusTooManyRequests, "rate_limited", "too many requests; slow down")
			c.Abort()
			return
		}
		c.Next()
	}
}

// clientIP returns a stable per-client key. Gin's ClientIP already handles the
// trusted-proxy logic; we strip the port so all requests from one host share a
// bucket.
func clientIP(c *gin.Context) string {
	ip := c.ClientIP()
	if host, _, err := net.SplitHostPort(ip); err == nil {
		return host
	}
	return ip
}
