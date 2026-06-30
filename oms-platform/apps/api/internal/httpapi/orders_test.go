package httpapi

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/muhammadjamil/oms/internal/inventory"
	"github.com/muhammadjamil/oms/internal/order"
)

// fakeOrders implements the httpapi.OrderService interface so we can test
// handlers without the real service or a database. The handler test cares only
// about HTTP behavior: status codes, JSON shape, error mapping.
type fakeOrders struct {
	placeFn  func(context.Context, order.PlaceOrderInput) (*order.Order, error)
	getFn    func(context.Context, string) (*order.Order, error)
	cancelFn func(context.Context, string) (*order.Order, error)
	listFn   func(context.Context, order.ListParams) (order.ListResult, error)
}

func (f *fakeOrders) PlaceOrder(ctx context.Context, in order.PlaceOrderInput) (*order.Order, error) {
	return f.placeFn(ctx, in)
}
func (f *fakeOrders) GetOrder(ctx context.Context, id string) (*order.Order, error) {
	return f.getFn(ctx, id)
}
func (f *fakeOrders) CancelOrder(ctx context.Context, id string) (*order.Order, error) {
	return f.cancelFn(ctx, id)
}
func (f *fakeOrders) ListOrders(ctx context.Context, p order.ListParams) (order.ListResult, error) {
	if f.listFn != nil {
		return f.listFn(ctx, p)
	}
	return order.ListResult{}, nil
}

func testRouter(orders OrderService) http.Handler {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return NewRouter(Deps{
		Logger:  logger,
		Version: "v-test",
		Orders:  orders,
		Ready:   func(context.Context) error { return nil },
	})
}

func TestPlaceOrderHandler(t *testing.T) {
	orders := &fakeOrders{
		placeFn: func(_ context.Context, in order.PlaceOrderInput) (*order.Order, error) {
			return &order.Order{ID: "ord-1", CustomerID: in.CustomerID, Status: order.StatusPending, TotalCents: 3000}, nil
		},
	}
	router := testRouter(orders)

	body := `{"customer_id":"cust-1","items":[{"sku":"BOOK-1","quantity":2,"unit_price_cents":1500}]}`
	req := httptest.NewRequest(http.MethodPost, "/orders", strings.NewReader(body))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status: got %d, want 201; body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"id":"ord-1"`) {
		t.Errorf("body: got %s", rec.Body.String())
	}
}

func TestPlaceOrderHandlerValidation(t *testing.T) {
	orders := &fakeOrders{
		placeFn: func(context.Context, order.PlaceOrderInput) (*order.Order, error) {
			return nil, order.ErrNoItems // service rejects
		},
	}
	router := testRouter(orders)

	req := httptest.NewRequest(http.MethodPost, "/orders", strings.NewReader(`{"customer_id":"c","items":[]}`))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status: got %d, want 400; body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"validation"`) {
		t.Errorf("expected validation error envelope, got %s", rec.Body.String())
	}
}

func TestPlaceOrderHandlerBadJSON(t *testing.T) {
	router := testRouter(&fakeOrders{})
	req := httptest.NewRequest(http.MethodPost, "/orders", strings.NewReader(`{bad`))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status: got %d, want 400", rec.Code)
	}
}

func TestPlaceOrderHandlerInsufficientStock(t *testing.T) {
	orders := &fakeOrders{
		placeFn: func(context.Context, order.PlaceOrderInput) (*order.Order, error) {
			return nil, inventory.ErrInsufficientStock // bubbled from the saga
		},
	}
	router := testRouter(orders)
	req := httptest.NewRequest(http.MethodPost, "/orders",
		strings.NewReader(`{"customer_id":"c","items":[{"sku":"X","quantity":1,"unit_price_cents":1}]}`))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("status: got %d, want 409; body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"insufficient_stock"`) {
		t.Errorf("expected insufficient_stock envelope, got %s", rec.Body.String())
	}
}

func TestGetOrderHandlerNotFound(t *testing.T) {
	orders := &fakeOrders{
		getFn: func(context.Context, string) (*order.Order, error) { return nil, order.ErrNotFound },
	}
	router := testRouter(orders)
	req := httptest.NewRequest(http.MethodGet, "/orders/missing", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Errorf("status: got %d, want 404", rec.Code)
	}
}
