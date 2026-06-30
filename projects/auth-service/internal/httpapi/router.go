package httpapi

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/muhammadjamil/auth-service/internal/auth"
)

// AuthService is the consumer-owned interface describing exactly the auth
// use-cases the HTTP layer invokes. Declaring it HERE (not in the auth package)
// follows "the consumer owns the interface": httpapi depends on a small, exact
// contract, and handler tests can supply a fake without a DB or real JWT secret.
// The concrete *auth.Service satisfies it.
type AuthService interface {
	Register(ctx context.Context, email, password string) (auth.User, error)
	Login(ctx context.Context, email, password string) (auth.TokenPair, error)
	Refresh(ctx context.Context, refreshPlaintext string) (auth.TokenPair, error)
	Logout(ctx context.Context, refreshPlaintext string) error
	Me(ctx context.Context, userID string) (auth.User, error)
	VerifyAccessToken(token string) (string, error)
}

// Pinger is the readiness dependency: anything that can ping the DB.
type Pinger interface {
	Ping(ctx context.Context) error
}

// Server bundles the dependencies the HTTP layer needs and exposes Handler().
type Server struct {
	svc    AuthService
	pinger Pinger
	logger *slog.Logger
}

// NewServer constructs the HTTP server wrapper. pinger may be nil (then /readyz
// always reports ready); logger defaults to slog.Default() if nil.
func NewServer(svc AuthService, pinger Pinger, logger *slog.Logger) *Server {
	if logger == nil {
		logger = slog.Default()
	}
	return &Server{svc: svc, pinger: pinger, logger: logger}
}

// Handler builds the fully-wired http.Handler: routes + global middleware.
//
// We use Go 1.22+'s method-aware ServeMux patterns ("POST /auth/register"), so
// the stdlib router handles method + path matching with NO third-party
// framework — the modern idiomatic way (no gorilla/chi needed).
//
// JS: equivalent to an Express Router with app.post('/auth/register', ...) plus
// app.use(...) for the global middleware.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	// Public auth endpoints.
	mux.HandleFunc("POST /auth/register", s.handleRegister)
	mux.HandleFunc("POST /auth/login", s.handleLogin)
	mux.HandleFunc("POST /auth/refresh", s.handleRefresh)
	mux.HandleFunc("POST /auth/logout", s.handleLogout)

	// Protected: wrap ONLY /me with the auth middleware.
	mux.Handle("GET /me", s.authMiddleware(http.HandlerFunc(s.handleMe)))

	// Health/readiness probes (no auth).
	mux.HandleFunc("GET /healthz", s.handleHealthz)
	mux.HandleFunc("GET /readyz", s.handleReadyz)

	// Global middleware, outermost first: request-id → logging → recovery.
	return chain(mux,
		requestIDMiddleware,
		loggingMiddleware(s.logger),
		recoveryMiddleware,
	)
}

// handleHealthz is a liveness probe: "is the process up?" Always 200 if we can
// answer at all. It does NOT touch the database.
func (s *Server) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// handleReadyz is a readiness probe: "can we serve traffic?" It pings the DB,
// so orchestrators can decide whether to route requests to this instance.
func (s *Server) handleReadyz(w http.ResponseWriter, r *http.Request) {
	if s.pinger == nil {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
		return
	}
	if err := s.pinger.Ping(r.Context()); err != nil {
		s.logger.Warn("readiness check failed", "err", err)
		writeError(w, http.StatusServiceUnavailable, "not_ready", "database not reachable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}
