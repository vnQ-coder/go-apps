package httpapi

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/muhammadjamil/oms/internal/auth"
	"github.com/muhammadjamil/oms/internal/order"
)

// fakeAuth maps tokens to principals; unknown tokens are unauthenticated.
type fakeAuth struct{ keys map[string]auth.Principal }

func (f fakeAuth) Verify(token string) (auth.Principal, error) {
	if p, ok := f.keys[token]; ok {
		return p, nil
	}
	return auth.Principal{}, auth.ErrUnauthenticated
}

func authedRouter() http.Handler {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	orders := &fakeOrders{
		placeFn: func(_ context.Context, in order.PlaceOrderInput) (*order.Order, error) {
			return &order.Order{ID: "ord-1", CustomerID: in.CustomerID, Status: order.StatusPending}, nil
		},
		listFn: func(context.Context, order.ListParams) (order.ListResult, error) {
			return order.ListResult{Limit: 20}, nil
		},
	}
	a := fakeAuth{keys: map[string]auth.Principal{
		"write-tok": {KeyID: "ops", Scopes: []auth.Scope{auth.ScopeRead, auth.ScopeWrite}},
		"read-tok":  {KeyID: "dash", Scopes: []auth.Scope{auth.ScopeRead}},
	}}
	return NewRouter(Deps{
		Logger:  logger,
		Version: "v-test",
		Orders:  orders,
		Ready:   func(context.Context) error { return nil },
		Auth:    a,
	})
}

func req(method, path, token, body string) *http.Request {
	var r *http.Request
	if body != "" {
		r = httptest.NewRequest(method, path, strings.NewReader(body))
	} else {
		r = httptest.NewRequest(method, path, nil)
	}
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	return r
}

func TestAuthMiddleware(t *testing.T) {
	router := authedRouter()
	const orderBody = `{"customer_id":"c","items":[{"sku":"X","quantity":1,"unit_price_cents":1}]}`

	cases := []struct {
		name       string
		method     string
		path       string
		token      string
		body       string
		wantStatus int
	}{
		{"no token on protected read -> 401", http.MethodGet, "/orders", "", "", http.StatusUnauthorized},
		{"bad token -> 401", http.MethodGet, "/orders", "nope", "", http.StatusUnauthorized},
		{"read key on read -> 200", http.MethodGet, "/orders", "read-tok", "", http.StatusOK},
		{"read key on write -> 403", http.MethodPost, "/orders", "read-tok", orderBody, http.StatusForbidden},
		{"write key on write -> 201", http.MethodPost, "/orders", "write-tok", orderBody, http.StatusCreated},
		{"public health needs no token -> 200", http.MethodGet, "/healthz", "", "", http.StatusOK},
		{"public version needs no token -> 200", http.MethodGet, "/version", "", "", http.StatusOK},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req(tc.method, tc.path, tc.token, tc.body))
			if rec.Code != tc.wantStatus {
				t.Errorf("status: got %d, want %d (body=%s)", rec.Code, tc.wantStatus, rec.Body.String())
			}
		})
	}
}

func TestAuthDisabledWhenNil(t *testing.T) {
	// Deps.Auth nil => auth disabled (dev). Protected routes are reachable.
	router := testRouter(&fakeOrders{
		listFn: func(context.Context, order.ListParams) (order.ListResult, error) {
			return order.ListResult{}, nil
		},
	})
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/orders", nil))
	if rec.Code != http.StatusOK {
		t.Errorf("auth-disabled GET /orders: got %d, want 200", rec.Code)
	}
}
