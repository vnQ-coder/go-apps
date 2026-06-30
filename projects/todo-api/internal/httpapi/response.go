package httpapi

import (
	"encoding/json"
	"log/slog"
	"net/http"
)

// This file centralizes how we write JSON so every handler returns the SAME
// response/error shape. Ad-hoc json.Marshal in each handler is how APIs end up
// with three different error formats.

// writeJSON serializes v as JSON with the given status code. We encode straight
// to the ResponseWriter (streaming) — less allocation than building a []byte.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if v == nil {
		return
	}
	if err := json.NewEncoder(w).Encode(v); err != nil {
		// Headers/status already sent — can't change the response now; just log.
		slog.Error("encode response failed", "err", err)
	}
}

// apiError is the single error envelope the whole API returns. A stable shape is
// part of the contract: clients parse error.code programmatically and show
// error.message to humans.
//
// JS: like always returning `{ error: { code, message, requestId } }` from an
// Express error handler.
type apiError struct {
	Error errorBody `json:"error"`
}

type errorBody struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	RequestID string `json:"request_id,omitempty"`
}

func writeError(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	writeJSON(w, status, apiError{Error: errorBody{
		Code:      code,
		Message:   message,
		RequestID: requestIDFrom(r.Context()),
	}})
}
