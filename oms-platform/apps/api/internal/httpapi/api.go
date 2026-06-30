// Package httpapi owns the HTTP layer: router, middleware, handlers, and the
// JSON response format. It depends on services via interfaces, not concrete
// types, so it stays decoupled from persistence.
package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"golang.org/x/time/rate"

	"github.com/muhammadjamil/oms/internal/inventory"
	"github.com/muhammadjamil/oms/internal/order"
)

// OrderService is the slice of the order use-cases the HTTP layer needs.
// Declaring a narrow interface at the consumer keeps handlers testable and
// documents exactly what HTTP depends on.
type OrderService interface {
	PlaceOrder(ctx context.Context, in order.PlaceOrderInput) (*order.Order, error)
	GetOrder(ctx context.Context, id string) (*order.Order, error)
	CancelOrder(ctx context.Context, id string) (*order.Order, error)
	ListOrders(ctx context.Context, p order.ListParams) (order.ListResult, error)
}

// InventoryReader is the read-only inventory view the dashboard needs. Narrow
// interface at the consumer, as everywhere else.
type InventoryReader interface {
	List(ctx context.Context) ([]inventory.Stock, error)
}

// ReadinessChecker reports whether dependencies are usable right now.
type ReadinessChecker func(ctx context.Context) error

// Deps is the dependency bundle for the router. A struct (instead of an
// ever-growing parameter list) is the idiomatic way to pass many, partly-
// optional dependencies: callers set only what they need, and adding a new one
// later doesn't break every call site. Optional fields may be zero/nil.
type Deps struct {
	Logger         *slog.Logger
	Version        string
	Orders         OrderService
	Inventory      InventoryReader // optional; enables GET /inventory
	Ready          ReadinessChecker
	PaymentWebhook http.Handler // optional

	// Auth enables API-key authentication + scope authorization. When nil (e.g.
	// local dev with no API_KEYS), auth is DISABLED and all routes are open.
	// Production fail-fast (config) guarantees keys are present, so Auth is set.
	Auth Authenticator

	// Observability / hardening (all optional). NOTE: /metrics is intentionally
	// NOT exposed here — it lives on the loopback admin server (see main). Only
	// the per-request MetricsMiddleware runs on the public router.
	MetricsMiddleware func(http.Handler) http.Handler // wraps all requests, if set
	RateLimitPerSec   float64                         // 0 => disabled
	RateLimitBurst    int
}

// API holds handler dependencies.
type API struct {
	logger    *slog.Logger
	version   string
	orders    OrderService
	inventory InventoryReader
	ready     ReadinessChecker
}

// NewRouter wires dependencies, registers routes, and applies middleware.
//
// Middleware order (outermost first): recover -> requestID -> metrics -> log ->
// rateLimit -> timeout. Recover is outermost so it catches panics from
// everything; rateLimit sits inside logging so rejected requests are still
// logged/counted.
func NewRouter(d Deps) http.Handler {
	api := &API{logger: d.Logger, version: d.Version, orders: d.Orders, inventory: d.Inventory, ready: d.Ready}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", api.handleHealthz)
	mux.HandleFunc("GET /readyz", api.handleReadyz)
	mux.HandleFunc("GET /version", api.handleVersion)
	mux.HandleFunc("GET /inventory", api.handleListInventory)

	mux.HandleFunc("GET /orders", api.handleListOrders)
	mux.HandleFunc("POST /orders", api.handlePlaceOrder)
	mux.HandleFunc("GET /orders/{id}", api.handleGetOrder)
	mux.HandleFunc("POST /orders/{id}/cancel", api.handleCancelOrder)

	if d.PaymentWebhook != nil {
		mux.Handle("POST /webhooks/payment", d.PaymentWebhook)
	}

	// Metrics must be INNERMOST (wrapping the mux directly). Why: requestID and
	// http.TimeoutHandler each CLONE the *http.Request (via r.WithContext), and
	// r.Pattern (the matched route) is set on the innermost clone the mux
	// routes. A metrics middleware placed above the timeout layer would read its
	// own pre-routing copy, where Pattern is still empty -> "unmatched" labels.
	// Placing it directly around the mux means no clone sits between them.
	// Tradeoff: requests rejected by the rate limiter (429) or timeout (503)
	// never reach here, so they aren't counted in http_requests_total — those
	// are observed via logs/their own paths. Accurate route labels win here.
	var inner http.Handler = mux
	if d.MetricsMiddleware != nil {
		inner = d.MetricsMiddleware(inner)
	}

	// Outer chain (outermost first):
	//   recover -> requestID -> [authenticate -> authorize] -> log -> rateLimit
	//   -> timeout -> [metrics -> mux].
	// Auth runs early (after requestID so 401s are traceable) and before logging
	// so the access log and the per-client rate limiter can see the principal.
	mw := []Middleware{recoverPanic(d.Logger), requestID}
	if d.Auth != nil {
		mw = append(mw, authenticate(d.Auth), authorize(d.Logger))
	}
	mw = append(mw, logging(d.Logger))
	if d.RateLimitPerSec > 0 {
		mw = append(mw, rateLimit(rate.Limit(d.RateLimitPerSec), d.RateLimitBurst))
	}
	mw = append(mw, timeout(15*time.Second))

	return chain(inner, mw...)
}
