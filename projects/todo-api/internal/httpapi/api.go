// Package httpapi owns the HTTP layer: router, middleware, handlers, and the
// JSON response format. It depends on the todo service via a narrow interface,
// not a concrete type, so it stays decoupled from persistence.
package httpapi

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/muhammadjamil/todo-api/internal/todo"
)

// TodoService is the slice of the service the HTTP layer needs. Declaring the
// interface at the CONSUMER keeps handlers testable with a fake and documents
// exactly what HTTP depends on.
type TodoService interface {
	Create(ctx context.Context, in todo.CreateInput) (*todo.Todo, error)
	Get(ctx context.Context, id string) (*todo.Todo, error)
	List(ctx context.Context, p todo.ListParams) ([]*todo.Todo, error)
	Update(ctx context.Context, id string, in todo.UpdateInput) (*todo.Todo, error)
	Complete(ctx context.Context, id string) (*todo.Todo, error)
	Delete(ctx context.Context, id string) error
}

// ReadinessChecker reports whether dependencies (Mongo) are usable right now.
type ReadinessChecker func(ctx context.Context) error

// Deps bundles the router's dependencies (a struct beats an ever-growing
// parameter list).
type Deps struct {
	Logger  *slog.Logger
	Service TodoService
	Ready   ReadinessChecker

	// CORS + rate limiting + API docs (all optional).
	CORSAllowedOrigins []string
	RateLimitRPS       float64
	RateLimitBurst     int
	OpenAPISpec        []byte // raw OpenAPI YAML, served at /openapi.yaml
}

type api struct {
	logger      *slog.Logger
	service     TodoService
	ready       ReadinessChecker
	openAPISpec []byte
}

// apiVersion is the URL prefix for the versioned business API. Versioning lets
// us ship breaking changes as /v2 later WITHOUT breaking existing /v1 clients.
const apiVersion = "/v1"

// NewRouter wires dependencies, registers routes, and applies the middleware
// chain. Business endpoints live under /v1; health + docs are unversioned
// (operational endpoints don't need versioning).
//
// Middleware order (outermost first):
//
//	recover -> secureHeaders -> cors -> requestID -> logging -> rateLimit -> mux
func NewRouter(d Deps) http.Handler {
	a := &api{logger: d.Logger, service: d.Service, ready: d.Ready, openAPISpec: d.OpenAPISpec}

	mux := http.NewServeMux()

	// Operational + docs routes (unversioned).
	mux.HandleFunc("GET /healthz", a.handleHealthz)
	mux.HandleFunc("GET /readyz", a.handleReadyz)
	mux.HandleFunc("GET /openapi.yaml", a.handleOpenAPISpec)
	mux.HandleFunc("GET /docs", a.handleDocs)

	// Versioned business API (v = "/v1").
	v := apiVersion
	mux.HandleFunc("POST "+v+"/todos", a.handleCreate)
	mux.HandleFunc("GET "+v+"/todos", a.handleList)
	mux.HandleFunc("GET "+v+"/todos/{id}", a.handleGet)
	mux.HandleFunc("PATCH "+v+"/todos/{id}", a.handleUpdate)
	mux.HandleFunc("POST "+v+"/todos/{id}/complete", a.handleComplete)
	mux.HandleFunc("DELETE "+v+"/todos/{id}", a.handleDelete)

	mw := []Middleware{
		recoverPanic(d.Logger),
		secureHeaders,
		cors(d.CORSAllowedOrigins),
		requestID,
		logging(d.Logger),
	}
	if d.RateLimitRPS > 0 {
		mw = append(mw, rateLimit(d.RateLimitRPS, d.RateLimitBurst))
	}
	return chain(mux, mw...)
}
