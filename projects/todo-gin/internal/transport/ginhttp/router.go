package ginhttp

import (
	"context"
	"log/slog"

	"github.com/gin-gonic/gin"

	"github.com/muhammadjamil/todo-gin/internal/realtime"
	"github.com/muhammadjamil/todo-gin/internal/todo"
)

// apiVersion is the URL prefix for the versioned API. Versioning in the PATH
// (/v1/...) is the simplest scheme that lets us ship a breaking /v2 later
// without disturbing existing clients. Operational endpoints (health, docs) stay
// UNversioned — they're infrastructure, not the product API.
const apiVersion = "/v1"

// TodoService is the port the HTTP layer depends on — the consumer (this
// package) declares exactly the methods it calls. The concrete *todo.Service
// satisfies it. Depending on this interface (not the struct) keeps the handlers
// trivially testable with a fake and documents the transport's surface area.
type TodoService interface {
	Create(ctx context.Context, in todo.CreateInput) (*todo.Todo, error)
	Get(ctx context.Context, id string) (*todo.Todo, error)
	List(ctx context.Context, p todo.ListParams) ([]*todo.Todo, error)
	Update(ctx context.Context, id string, in todo.UpdateInput) (*todo.Todo, error)
	Complete(ctx context.Context, id string) (*todo.Todo, error)
	Delete(ctx context.Context, id string) error
}

// ReadinessChecker reports whether downstream dependencies (Mongo) are healthy.
// Used by /readyz so orchestrators only route traffic when we can serve it.
type ReadinessChecker func(ctx context.Context) error

// Deps is the explicit dependency set for the router. Passing a struct (vs many
// positional args) makes the wiring in main self-documenting and easy to extend.
type Deps struct {
	Service        TodoService
	Hub            *realtime.Hub
	Ready          ReadinessChecker
	Logger         *slog.Logger
	OpenAPISpec    []byte
	CORSOrigins    []string
	RateLimitRPS   float64
	RateLimitBurst int
	// TrustedProxies configures which proxy IPs Gin will trust for client-IP
	// resolution. nil means "trust none" (treat RemoteAddr as the client), which
	// is the safe default for direct exposure / local dev.
	TrustedProxies []string
}

// NewRouter builds the fully-wired Gin engine. This is the transport's
// composition root: it installs the global middleware chain, mounts the
// versioned API group, the WebSocket endpoint, and the operational endpoints.
func NewRouter(d Deps) *gin.Engine {
	log := d.Logger
	if log == nil {
		log = slog.Default()
	}

	// gin.New() (NOT gin.Default()) gives a bare engine with NO middleware, so we
	// control the exact chain and ordering instead of inheriting Gin's defaults.
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()

	// Tell Gin which proxies to trust for X-Forwarded-For. Default-deny avoids IP
	// spoofing of our rate-limiter key. SetTrustedProxies(nil) => trust none.
	_ = r.SetTrustedProxies(d.TrustedProxies)

	limiter := newKeyedLimiter(d.RateLimitRPS, d.RateLimitBurst)

	// Global middleware chain. ORDER MATTERS:
	//   recovery   — outermost, so a panic anywhere still gets a clean 500 + log
	//   requestID  — assign the correlation ID before anything logs
	//   logger     — record every request (and its final status)
	//   secure     — defensive headers on every response
	//   cors       — handle preflight + cross-origin before business logic
	//   rateLimit  — cheap rejection of abusive clients before we do real work
	r.Use(
		recovery(log),
		requestID(),
		requestLogger(log),
		secureHeaders(),
		cors(d.CORSOrigins),
		rateLimit(limiter),
	)

	h := &Handlers{
		svc:         d.Service,
		hub:         d.Hub,
		ready:       d.Ready,
		log:         log,
		openAPISpec: d.OpenAPISpec,
	}

	// Operational endpoints — unversioned infrastructure.
	r.GET("/healthz", h.healthz)
	r.GET("/readyz", h.readyz)
	r.GET("/openapi.yaml", h.openAPI)
	r.GET("/docs", h.docs)

	// WebSocket feed — unversioned, long-lived. Clients connect here to receive
	// live todo events. (See internal/realtime.)
	r.GET("/ws/todos", h.wsTodos)

	// Versioned product API. A route GROUP applies the prefix to every child —
	// this is Gin's mechanism for cleanly mounting a module under /v1 (and how
	// you'd add a future /v2 group side-by-side).
	v1 := r.Group(apiVersion)
	{
		todos := v1.Group("/todos")
		{
			todos.POST("", h.create)
			todos.GET("", h.list)
			todos.GET("/:id", h.get)
			todos.PATCH("/:id", h.update)
			todos.POST("/:id/complete", h.complete)
			todos.DELETE("/:id", h.delete)
		}
	}

	return r
}
