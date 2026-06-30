package httpapi

import (
	"log/slog"
	"net/http"
)

// Server bundles the dependencies the handlers need and builds the router.
//
// WHY a struct (not free functions): handlers need the service, logger, and DB
// pinger. Hanging them off a struct avoids globals and makes the wiring
// explicit and testable.
type Server struct {
	jobs   JobService
	pinger Pinger
	logger *slog.Logger
}

// NewServer constructs a Server. pinger may be nil in tests that don't exercise
// /readyz.
func NewServer(jobs JobService, pinger Pinger, logger *slog.Logger) *Server {
	if logger == nil {
		logger = slog.Default()
	}
	return &Server{jobs: jobs, pinger: pinger, logger: logger}
}

// Handler builds the fully-wired http.Handler: routes + middleware stack.
//
// We use the stdlib http.ServeMux (Go 1.22+) with method+wildcard patterns, so
// there's NO third-party router. The middleware chain wraps the whole mux.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	// Job endpoints.
	mux.HandleFunc("POST /jobs", s.handleEnqueue)
	mux.HandleFunc("GET /jobs/{id}", s.handleGet)
	mux.HandleFunc("GET /jobs", s.handleList)

	// Health endpoints.
	mux.HandleFunc("GET /healthz", s.handleHealthz)
	mux.HandleFunc("GET /readyz", s.handleReadyz)

	// Wrap with middleware. Order: request-id -> recovery -> logging -> mux.
	// Request-id is outermost so even a panic log carries the id; recovery sits
	// above logging so a recovered request is still logged with its status.
	return chain(mux,
		withRequestID,
		withRecovery(s.logger),
		withLogging(s.logger),
	)
}
