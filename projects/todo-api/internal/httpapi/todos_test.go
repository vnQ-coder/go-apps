package httpapi

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/muhammadjamil/todo-api/internal/todo"
)

// fakeService implements httpapi.TodoService so we can test handlers (status
// codes, JSON shape, error mapping) without the real service or a database.
type fakeService struct {
	createFn func(context.Context, todo.CreateInput) (*todo.Todo, error)
	getFn    func(context.Context, string) (*todo.Todo, error)
}

func (f *fakeService) Create(ctx context.Context, in todo.CreateInput) (*todo.Todo, error) {
	return f.createFn(ctx, in)
}
func (f *fakeService) Get(ctx context.Context, id string) (*todo.Todo, error) {
	return f.getFn(ctx, id)
}
func (f *fakeService) List(context.Context, todo.ListParams) ([]*todo.Todo, error) {
	return nil, nil
}
func (f *fakeService) Update(context.Context, string, todo.UpdateInput) (*todo.Todo, error) {
	return nil, nil
}
func (f *fakeService) Complete(context.Context, string) (*todo.Todo, error) { return nil, nil }
func (f *fakeService) Delete(context.Context, string) error                 { return nil }

func testRouter(svc TodoService) http.Handler {
	return NewRouter(Deps{
		Logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
		Service: svc,
		Ready:   func(context.Context) error { return nil },
	})
}

func TestCreateHandler(t *testing.T) {
	router := testRouter(&fakeService{
		createFn: func(_ context.Context, in todo.CreateInput) (*todo.Todo, error) {
			return &todo.Todo{ID: "t1", Title: in.Title, Status: todo.StatusPending}, nil
		},
	})
	req := httptest.NewRequest(http.MethodPost, "/v1/todos", strings.NewReader(`{"title":"Buy milk"}`))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status: got %d, want 201; body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"id":"t1"`) {
		t.Errorf("body: %s", rec.Body.String())
	}
}

func TestCreateHandlerValidation(t *testing.T) {
	router := testRouter(&fakeService{
		createFn: func(context.Context, todo.CreateInput) (*todo.Todo, error) {
			return nil, todo.ErrEmptyTitle
		},
	})
	req := httptest.NewRequest(http.MethodPost, "/v1/todos", strings.NewReader(`{"title":""}`))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status: got %d, want 400", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"validation"`) {
		t.Errorf("expected validation envelope: %s", rec.Body.String())
	}
}

func TestCreateHandlerBadJSON(t *testing.T) {
	router := testRouter(&fakeService{})
	req := httptest.NewRequest(http.MethodPost, "/v1/todos", strings.NewReader(`{bad`))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status: got %d, want 400", rec.Code)
	}
}

func TestGetHandlerNotFound(t *testing.T) {
	router := testRouter(&fakeService{
		getFn: func(context.Context, string) (*todo.Todo, error) { return nil, todo.ErrNotFound },
	})
	req := httptest.NewRequest(http.MethodGet, "/v1/todos/missing", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Errorf("status: got %d, want 404", rec.Code)
	}
}

func TestHealthz(t *testing.T) {
	router := testRouter(&fakeService{})
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("healthz: got %d, want 200", rec.Code)
	}
}
