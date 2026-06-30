package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/muhammadjamil/oms/internal/inventory"
	"github.com/muhammadjamil/oms/internal/order"
)

// placeOrderRequest is the JSON request body for POST /orders. It is a DTO
// (data transfer object) that is intentionally SEPARATE from order.Order: the
// wire format is a contract with clients and must not be coupled to internal
// fields like Status/TotalCents that the client must never set.
type placeOrderRequest struct {
	CustomerID string       `json:"customer_id"`
	Items      []order.Item `json:"items"`
}

// handlePlaceOrder: POST /orders. Decode -> hand to the service -> map result.
// The handler is THIN: it speaks HTTP/JSON and delegates all logic to the
// service. No business rules live here.
func (a *API) handlePlaceOrder(w http.ResponseWriter, r *http.Request) {
	// Cap the body so a malicious client can't OOM us with a giant payload.
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20) // 1 MiB

	var req placeOrderRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields() // reject typos/unexpected fields explicitly
	if err := dec.Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_json", "malformed request body")
		return
	}

	o, err := a.orders.PlaceOrder(r.Context(), order.PlaceOrderInput{
		CustomerID: req.CustomerID,
		Items:      req.Items,
	})
	if err != nil {
		a.writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, o)
}

// handleListOrders: GET /orders?limit=&offset=&status=. Parses paging/filter
// from the query string (with safe parsing — bad values fall back to defaults
// rather than erroring) and returns a page. The service clamps the bounds.
func (a *API) handleListOrders(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	params := order.ListParams{
		Status: order.Status(q.Get("status")),
		Limit:  atoiDefault(q.Get("limit"), 20),
		Offset: atoiDefault(q.Get("offset"), 0),
	}
	res, err := a.orders.ListOrders(r.Context(), params)
	if err != nil {
		a.writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// handleListInventory: GET /inventory. Returns current stock for every SKU.
func (a *API) handleListInventory(w http.ResponseWriter, r *http.Request) {
	if a.inventory == nil {
		writeError(w, r, http.StatusNotFound, "not_found", "inventory not available")
		return
	}
	stock, err := a.inventory.List(r.Context())
	if err != nil {
		a.writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"inventory": stock})
}

// atoiDefault parses a positive-ish int, returning def on empty/invalid input.
func atoiDefault(s string, def int) int {
	if s == "" {
		return def
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return def
	}
	return n
}

// handleGetOrder: GET /orders/{id}. The {id} wildcard is parsed by the Go 1.22+
// ServeMux via r.PathValue — no third-party router needed.
func (a *API) handleGetOrder(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	o, err := a.orders.GetOrder(r.Context(), id)
	if err != nil {
		a.writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, o)
}

// handleCancelOrder: POST /orders/{id}/cancel.
func (a *API) handleCancelOrder(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	o, err := a.orders.CancelOrder(r.Context(), id)
	if err != nil {
		a.writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, o)
}

// writeDomainError maps DOMAIN errors to HTTP responses. It is the single seam
// between "what went wrong in the business logic" and "what the client sees".
//
// Security: clients receive a FIXED, generic message per code — never err.Error().
// Internal error strings here carry internal identifiers (e.g. a reservation
// UUID) and exact stock levels ("have 100, need 9999"), which are information
// disclosure (an attacker could enumerate inventory). The full detail is logged
// server-side, correlated by request_id, so debuggability is preserved without
// leaking. Unrecognized errors are 500 with no detail.
func (a *API) writeDomainError(w http.ResponseWriter, r *http.Request, err error) {
	status, code, msg := classifyDomainError(err)

	rid := RequestIDFrom(r.Context())
	if status >= http.StatusInternalServerError {
		a.logger.Error("request failed", "err", err, "code", code, "request_id", rid)
	} else {
		// Client errors: keep the detail server-side at a low level for support.
		a.logger.Info("request rejected", "err", err, "code", code, "request_id", rid)
	}

	writeError(w, r, status, code, msg)
}

// classifyDomainError returns (status, machine code, safe client message) for a
// domain error. Messages are intentionally generic — no internal detail.
func classifyDomainError(err error) (int, string, string) {
	switch {
	case errors.Is(err, order.ErrNotFound):
		return http.StatusNotFound, "not_found", "order not found"
	case errors.Is(err, order.ErrConflict):
		return http.StatusConflict, "conflict", "the order was modified concurrently; retry"
	case errors.Is(err, order.ErrInvalidTransition):
		return http.StatusConflict, "invalid_transition", "the order cannot perform this action in its current state"
	case errors.Is(err, inventory.ErrInsufficientStock):
		return http.StatusConflict, "insufficient_stock", "insufficient stock for one or more items"
	case errors.Is(err, inventory.ErrSKUNotFound):
		return http.StatusUnprocessableEntity, "unknown_sku", "one or more items reference an unknown SKU"
	case errors.Is(err, inventory.ErrInvalidQuantity),
		errors.Is(err, order.ErrNoItems),
		errors.Is(err, order.ErrEmptyCustomer),
		errors.Is(err, order.ErrInvalidQuantity),
		errors.Is(err, order.ErrInvalidPrice):
		return http.StatusBadRequest, "validation", "request validation failed"
	default:
		return http.StatusInternalServerError, "internal", "internal server error"
	}
}
