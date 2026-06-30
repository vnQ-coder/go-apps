// Topic 09: Handler -> Service -> Repository (layered architecture).
//
// WHAT: The classic three-layer split, mirroring the OMS api:
//   - Repository: owns data access (here: an in-memory map). Knows storage.
//   - Service:    owns business rules. Knows the repo only through an INTERFACE.
//   - Handler:    owns HTTP concerns (decode, status codes, JSON). Knows the
//     service only.
//     Each layer depends on the one below via an interface it DEFINES for itself.
//
// WHY: Separation of concerns. You can swap the in-memory repo for Postgres
//
//	without touching the service, and test the service with a fake repo. HTTP
//	details never leak into business logic.
//
// ANALOGY: A restaurant. The waiter (handler) takes your order and brings food,
//
//	never cooking. The chef (service) applies recipes/rules, never going to the
//	farm. The pantry (repository) just stores and fetches ingredients. Each
//	trusts the next through a clear contract.
//
// KEY GO IDIOM: "Accept interfaces, return structs", and define the interface
//
//	at the CONSUMER. The service declares the OrderRepository interface it
//	needs; the concrete memoryRepo satisfies it implicitly (no "implements"
//	keyword). This is dependency inversion, Go-style.
//
// JS: In TS you'd write `interface OrderRepository { ... }` and
//
//	`class OrderService implements ...`. Go has no `implements` — a type
//	satisfies an interface just by having the right methods (structural typing,
//	like TS's duck typing but enforced at compile time across packages).
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
)

// ---------- Domain model ----------
type Order struct {
	ID       string  `json:"id"`
	Customer string  `json:"customer"`
	Total    float64 `json:"total"`
}

// Sentinel error the layers agree on. errors.Is lets callers detect it without
// string matching.
var ErrNotFound = errors.New("order not found")

// ---------- Repository layer ----------
// The interface is declared near its CONSUMER (the service) below. The concrete
// implementation lives here.
//
// memoryRepo is a thread-safe in-memory store. A real repo would wrap *sql.DB.
type memoryRepo struct {
	mu     sync.RWMutex
	orders map[string]Order
}

func newMemoryRepo() *memoryRepo {
	return &memoryRepo{orders: make(map[string]Order)}
}

func (r *memoryRepo) Save(ctx context.Context, o Order) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.orders[o.ID] = o
	return nil
}

func (r *memoryRepo) FindByID(ctx context.Context, id string) (Order, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	o, ok := r.orders[id]
	if !ok {
		return Order{}, ErrNotFound
	}
	return o, nil
}

// ---------- Service layer ----------
// OrderRepository is defined HERE, by the consumer, listing only what the
// service needs. memoryRepo satisfies it implicitly.
type OrderRepository interface {
	Save(ctx context.Context, o Order) error
	FindByID(ctx context.Context, id string) (Order, error)
}

// OrderService holds the repo as an INTERFACE, not a concrete type. That's what
// makes it swappable and testable.
type OrderService struct {
	repo OrderRepository
	seq  int // toy ID generator
	mu   sync.Mutex
}

func NewOrderService(repo OrderRepository) *OrderService {
	return &OrderService{repo: repo}
}

// Create applies a business rule (total must be positive) then persists.
func (s *OrderService) Create(ctx context.Context, customer string, total float64) (Order, error) {
	if total <= 0 {
		return Order{}, errors.New("order total must be positive") // business rule
	}
	s.mu.Lock()
	s.seq++
	id := fmt.Sprintf("ORD-%03d", s.seq)
	s.mu.Unlock()

	o := Order{ID: id, Customer: customer, Total: total}
	if err := s.repo.Save(ctx, o); err != nil {
		return Order{}, fmt.Errorf("saving order: %w", err)
	}
	return o, nil
}

func (s *OrderService) Get(ctx context.Context, id string) (Order, error) {
	return s.repo.FindByID(ctx, id)
}

// ---------- Handler layer ----------
// OrderHandler holds only the service. It translates HTTP <-> service calls and
// owns status codes + JSON. No business rules, no storage knowledge.
type OrderHandler struct {
	svc *OrderService
}

func (h *OrderHandler) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /orders", h.create)
	mux.HandleFunc("GET /orders/{id}", h.get)
	return mux
}

func (h *OrderHandler) create(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Customer string  `json:"customer"`
		Total    float64 `json:"total"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad json"})
		return
	}
	o, err := h.svc.Create(r.Context(), body.Customer, body.Total)
	if err != nil {
		// A business-rule violation maps to 422 Unprocessable Entity.
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, o)
}

func (h *OrderHandler) get(w http.ResponseWriter, r *http.Request) {
	o, err := h.svc.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		// Translate the domain error into the right HTTP status. This mapping is
		// the handler's job — the service stays HTTP-agnostic.
		if errors.Is(err, ErrNotFound) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
			return
		}
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal"})
		return
	}
	writeJSON(w, http.StatusOK, o)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func main() {
	// Compose the layers at the "edge" (this is your wiring / main). Each layer
	// receives its dependency via constructor — explicit dependency injection.
	repo := newMemoryRepo()
	svc := NewOrderService(repo)
	handler := &OrderHandler{svc: svc}

	srv := httptest.NewServer(handler.routes())
	defer srv.Close()

	// 1) Create a valid order -> 201, returns the assigned ID.
	created := do(srv.URL, "POST", "/orders", `{"customer":"Ada","total":42}`)
	fmt.Println("create valid   :", created)

	// 2) Fetch it back by ID -> 200. (Parse the ID out of the create response.)
	var made Order
	_ = json.Unmarshal([]byte(strings.SplitN(created, "body=", 2)[1]), &made)
	fmt.Println("get existing   :", do(srv.URL, "GET", "/orders/"+made.ID, ""))

	// 3) Business rule violation: total <= 0 -> 422.
	fmt.Println("create invalid :", do(srv.URL, "POST", "/orders", `{"customer":"Zed","total":0}`))

	// 4) Unknown ID -> 404 (domain ErrNotFound mapped by the handler).
	fmt.Println("get missing    :", do(srv.URL, "GET", "/orders/NOPE", ""))

	fmt.Println("done")
}

// do performs an HTTP request and returns a compact "status=.. body=.." string.
func do(base, method, path, body string) string {
	var rdr io.Reader
	if body != "" {
		rdr = strings.NewReader(body)
	}
	req, _ := http.NewRequest(method, base+path, rdr)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "error: " + err.Error()
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return fmt.Sprintf("status=%d body=%s", resp.StatusCode, strings.TrimSpace(string(b)))
}
