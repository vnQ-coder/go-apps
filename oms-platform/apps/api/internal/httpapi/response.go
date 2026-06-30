package httpapi

import (
	"encoding/json"
	"log/slog"
	"net/http"
)

// This file centralizes how we write JSON. Every handler uses these helpers
// so response shape, headers, and error format are CONSISTENT across the API.
// Inconsistent ad-hoc json.Marshal calls in each handler is a classic mess.

// writeJSON serializes v as JSON with the given status code.
// We encode straight to the ResponseWriter (streaming) rather than building a
// []byte first — less allocation, and the standard idiom.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		// Headers/status are already sent, so we can't change the response now.
		// Best we can do is log; the client will see a truncated body.
		slog.Error("failed to encode JSON response", "err", err)
	}
}

// apiError is the single error envelope the whole API returns. A stable error
// shape is part of your public contract: clients parse `error.code`
// programmatically and show `error.message` to humans.
type apiError struct {
	Error errorBody `json:"error"`
}

type errorBody struct {
	Code      string `json:"code"`                 // stable machine string, e.g. "validation"
	Message   string `json:"message"`              // human-readable
	RequestID string `json:"request_id,omitempty"` // for support/correlation
}

// writeError writes a consistent JSON error and attaches the request ID so a
// user can quote it and you can grep your logs for that exact request.
func writeError(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	writeJSON(w, status, apiError{Error: errorBody{
		Code:      code,
		Message:   message,
		RequestID: RequestIDFrom(r.Context()),
	}})
}
