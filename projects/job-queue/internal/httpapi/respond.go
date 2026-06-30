// Package httpapi is the HTTP adapter: router, thin handlers, middleware, and a
// uniform JSON envelope. It depends on the domain (job.Service) but the domain
// knows nothing about HTTP.
//
// JS: this is your Express/Fastify layer — routes + middleware — except the
// "controllers" (handlers) do nothing but parse, call the service, and format.
package httpapi

import (
	"encoding/json"
	"log/slog"
	"net/http"
)

// envelope is the uniform response shape for EVERY endpoint.
//
//	{ "data": {...} }            on success
//	{ "error": { "message" } }  on failure
//
// WHY a single envelope: clients learn one shape. Success and failure are
// distinguishable without guessing, and we can add fields (request_id, etc.)
// in one place later.
type envelope struct {
	Data  any       `json:"data,omitempty"`
	Error *apiError `json:"error,omitempty"`
}

type apiError struct {
	Message string `json:"message"`
}

// respondJSON writes v as the `data` field with the given status.
func respondJSON(w http.ResponseWriter, status int, v any) {
	writeJSON(w, status, envelope{Data: v})
}

// respondError writes an error envelope. The caller chooses the status code and
// a client-safe message (never raw internal error strings for 5xx).
func respondError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, envelope{Error: &apiError{Message: msg}})
}

func writeJSON(w http.ResponseWriter, status int, v envelope) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		// The header/status are already sent, so we can't change the response;
		// just record that serialization failed.
		slog.Error("httpapi: encode response failed", "error", err)
	}
}
