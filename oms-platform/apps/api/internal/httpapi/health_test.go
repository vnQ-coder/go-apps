package httpapi

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func newTestRouter() http.Handler {
	return testRouter(&fakeOrders{}) // shared helper from orders_test.go
}

func TestRoutes(t *testing.T) {
	cases := []struct {
		name       string
		method     string
		path       string
		wantStatus int
		wantBody   string // substring; "" = skip body check
	}{
		{"healthz ok", http.MethodGet, "/healthz", http.StatusOK, `"status":"ok"`},
		{"readyz ok", http.MethodGet, "/readyz", http.StatusOK, `"status":"ready"`},
		{"version ok", http.MethodGet, "/version", http.StatusOK, `"version":"v-test"`},
		{"healthz rejects POST", http.MethodPost, "/healthz", http.StatusMethodNotAllowed, ""},
		{"unknown path 404", http.MethodGet, "/nope", http.StatusNotFound, ""},
	}

	router := newTestRouter()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, nil)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Errorf("status: got %d, want %d", rec.Code, tc.wantStatus)
			}
			if tc.wantBody != "" && !strings.Contains(rec.Body.String(), tc.wantBody) {
				t.Errorf("body: got %q, want substring %q", rec.Body.String(), tc.wantBody)
			}
		})
	}
}

// TestRequestIDHeader proves the requestID middleware always sets a response
// X-Request-ID, and honors an inbound one when supplied.
func TestRequestIDHeader(t *testing.T) {
	router := newTestRouter()

	// generated when absent
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Header().Get("X-Request-ID") == "" {
		t.Error("expected a generated X-Request-ID, got empty")
	}

	// honored when provided
	req2 := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	req2.Header.Set("X-Request-ID", "abc-123")
	rec2 := httptest.NewRecorder()
	router.ServeHTTP(rec2, req2)
	if got := rec2.Header().Get("X-Request-ID"); got != "abc-123" {
		t.Errorf("X-Request-ID: got %q, want %q", got, "abc-123")
	}
}

// TestPanicRecovery proves a panicking handler becomes a clean 500, not a crash.
func TestPanicRecovery(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	boom := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic("boom")
	})
	// Wrap the panicking handler in just the recovery + requestID middleware.
	h := chain(boom, recoverPanic(logger), requestID)

	req := httptest.NewRequest(http.MethodGet, "/boom", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req) // must NOT propagate the panic

	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status: got %d, want %d", rec.Code, http.StatusInternalServerError)
	}
	if !strings.Contains(rec.Body.String(), `"internal"`) {
		t.Errorf("body: got %q, want internal error envelope", rec.Body.String())
	}
}
