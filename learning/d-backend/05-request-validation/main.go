// Topic 05: Request validation before business logic.
//
// WHAT: Decode the request body into a struct, THEN validate it (required
//
//	fields, ranges, formats). On failure, return a structured 400 with a
//	machine-readable list of field errors instead of a vague string.
//
// WHY: Never let invalid data reach your service/repo layer. Validating at the
//
//	edge keeps the core simple and gives clients precise, actionable errors.
//
// ANALOGY: Validation is the bouncer at the door checking IDs. The bar inside
//
//	(your business logic) trusts that everyone past the bouncer is legit, so it
//	doesn't re-check every drink order.
//
// JS: Express devs reach for zod/joi/express-validator. Go's stdlib has no
//
//	validation library, so for learning we write explicit checks — which is
//	exactly what production Go often does too (clear and dependency-free).
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
)

// CreateOrderRequest is the SHAPE we accept from clients. Keep request structs
// separate from domain models so the wire format can change independently.
type CreateOrderRequest struct {
	Customer string  `json:"customer"`
	Email    string  `json:"email"`
	Quantity int     `json:"quantity"`
	Total    float64 `json:"total"`
}

// FieldError is one problem with one field. A slice of these is far more useful
// to a frontend than a single "bad request" string.
type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// Validate returns all problems at once (not just the first). Returning ALL of
// them lets a client fix everything in one round-trip.
func (req CreateOrderRequest) Validate() []FieldError {
	var errs []FieldError
	add := func(field, msg string) { errs = append(errs, FieldError{field, msg}) }

	if strings.TrimSpace(req.Customer) == "" {
		add("customer", "is required")
	}
	if !strings.Contains(req.Email, "@") { // toy email check; real code: net/mail
		add("email", "must be a valid email address")
	}
	if req.Quantity <= 0 {
		add("quantity", "must be greater than 0")
	}
	if req.Total < 0 {
		add("total", "cannot be negative")
	}
	return errs
}

// errorResponse is the JSON envelope we send on a 400.
type errorResponse struct {
	Message string       `json:"message"`
	Errors  []FieldError `json:"errors"`
}

func createOrder(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	// STEP 1: decode. A malformed body is itself a 400.
	var req CreateOrderRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields() // strict: reject unknown keys (see topic 04)
	if err := dec.Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "malformed JSON body", nil)
		return
	}

	// STEP 2: validate. If anything is wrong, bail out BEFORE business logic.
	if problems := req.Validate(); len(problems) > 0 {
		writeErr(w, http.StatusBadRequest, "validation failed", problems)
		return
	}

	// STEP 3: only now do the "real" work. Everything here can assume valid data.
	resp := map[string]any{"status": "created", "customer": req.Customer}
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(resp)
}

func writeErr(w http.ResponseWriter, code int, msg string, fields []FieldError) {
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(errorResponse{Message: msg, Errors: fields})
}

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /orders", createOrder)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	// Case A: a valid request -> 201.
	post(srv.URL+"/orders", `{"customer":"Ada","email":"ada@example.com","quantity":2,"total":40}`)
	// Case B: multiple validation failures -> 400 with a list.
	post(srv.URL+"/orders", `{"customer":"","email":"nope","quantity":0,"total":-5}`)
	// Case C: malformed JSON -> 400 (decode failure).
	post(srv.URL+"/orders", `{not json}`)

	fmt.Println("done")
}

func post(url, body string) {
	resp, err := http.Post(url, "application/json", strings.NewReader(body))
	if err != nil {
		fmt.Println("request error:", err)
		return
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	fmt.Printf("POST %s\n  status=%d body=%s", body, resp.StatusCode, string(out))
}
