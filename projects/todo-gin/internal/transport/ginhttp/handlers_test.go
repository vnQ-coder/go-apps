package ginhttp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/muhammadjamil/todo-gin/internal/todo"
)

// fakeService is an in-memory TodoService double. Because the handlers depend on
// the TodoService INTERFACE (not *todo.Service), we can test routing, binding,
// status codes, and error mapping with zero Mongo and zero network.
type fakeService struct {
	createFn func(context.Context, todo.CreateInput) (*todo.Todo, error)
	getFn    func(context.Context, string) (*todo.Todo, error)
}

func (f fakeService) Create(ctx context.Context, in todo.CreateInput) (*todo.Todo, error) {
	return f.createFn(ctx, in)
}
func (f fakeService) Get(ctx context.Context, id string) (*todo.Todo, error) { return f.getFn(ctx, id) }
func (f fakeService) List(context.Context, todo.ListParams) ([]*todo.Todo, error) {
	return nil, nil
}
func (f fakeService) Update(context.Context, string, todo.UpdateInput) (*todo.Todo, error) {
	return nil, nil
}
func (f fakeService) Complete(context.Context, string) (*todo.Todo, error) { return nil, nil }
func (f fakeService) Delete(context.Context, string) error                 { return nil }

func newTestRouter(svc TodoService) http.Handler {
	return NewRouter(Deps{
		Service:        svc,
		RateLimitRPS:   1000, // generous so tests never hit 429
		RateLimitBurst: 1000,
		CORSOrigins:    []string{"*"},
	})
}

func TestCreate(t *testing.T) {
	tests := []struct {
		name       string
		body       string
		svc        fakeService
		wantStatus int
		wantCode   string // error code when failing; "" when success
	}{
		{
			name: "valid",
			body: `{"title":"buy milk","priority":"high"}`,
			svc: fakeService{createFn: func(_ context.Context, in todo.CreateInput) (*todo.Todo, error) {
				return &todo.Todo{ID: "t1", Title: in.Title, Priority: in.Priority, Status: todo.StatusPending}, nil
			}},
			wantStatus: http.StatusCreated,
		},
		{
			name:       "missing title fails binding",
			body:       `{"priority":"high"}`,
			svc:        fakeService{},
			wantStatus: http.StatusBadRequest,
			wantCode:   "invalid_request",
		},
		{
			name:       "invalid priority fails binding",
			body:       `{"title":"x","priority":"urgent"}`,
			svc:        fakeService{},
			wantStatus: http.StatusBadRequest,
			wantCode:   "invalid_request",
		},
		{
			name: "domain rejects empty title -> validation",
			body: `{"title":"   "}`,
			svc: fakeService{createFn: func(context.Context, todo.CreateInput) (*todo.Todo, error) {
				return nil, todo.ErrEmptyTitle
			}},
			wantStatus: http.StatusBadRequest,
			wantCode:   "validation",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := newTestRouter(tc.svc)
			req := httptest.NewRequest(http.MethodPost, "/v1/todos", strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)

			if w.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (body: %s)", w.Code, tc.wantStatus, w.Body.String())
			}
			if tc.wantCode != "" {
				var env errorEnvelope
				if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
					t.Fatalf("decode error envelope: %v", err)
				}
				if env.Error.Code != tc.wantCode {
					t.Fatalf("error code = %q, want %q", env.Error.Code, tc.wantCode)
				}
			}
		})
	}
}

func TestGetNotFound(t *testing.T) {
	svc := fakeService{getFn: func(context.Context, string) (*todo.Todo, error) {
		return nil, todo.ErrNotFound
	}}
	r := newTestRouter(svc)
	req := httptest.NewRequest(http.MethodGet, "/v1/todos/missing", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", w.Code)
	}
	var env errorEnvelope
	_ = json.Unmarshal(w.Body.Bytes(), &env)
	if env.Error.Code != "not_found" {
		t.Fatalf("code = %q, want not_found", env.Error.Code)
	}
}

func TestVersioningRejectsUnversionedPath(t *testing.T) {
	r := newTestRouter(fakeService{})
	req := httptest.NewRequest(http.MethodGet, "/todos", nil) // missing /v1
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 for unversioned path", w.Code)
	}
}

func TestSecurityHeadersAndRequestID(t *testing.T) {
	r := newTestRouter(fakeService{})
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if got := w.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q, want nosniff", got)
	}
	if w.Header().Get("X-Request-ID") == "" {
		t.Error("expected X-Request-ID header to be set")
	}
}
