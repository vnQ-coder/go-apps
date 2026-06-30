// Package httpapi is the HTTP ADAPTER. It owns routing, request decoding,
// response encoding, middleware, and the mapping from domain errors to HTTP
// status codes. Handlers are deliberately THIN: parse input, call the service,
// translate the result. No business logic lives here.
package httpapi

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/muhammadjamil/auth-service/internal/auth"
)

// errorBody is our UNIFORM error envelope. Every error response — validation,
// auth failure, server error — has the same JSON shape, so clients can rely on
// one structure. Crucially, we NEVER put internal error details here: the
// message is a safe, client-facing string. Leaking "pq: duplicate key ... at
// users_email_unique" would expose schema internals.
//
// JS: like a global Express error handler that always res.json({ error: {...} }).
type errorBody struct {
	Error struct {
		Code    string `json:"code"`    // stable machine-readable code
		Message string `json:"message"` // safe human-readable message
	} `json:"error"`
}

// writeJSON encodes v as JSON with the given status. Centralizing this keeps
// content-type + encoding consistent everywhere.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if v == nil {
		return
	}
	if err := json.NewEncoder(w).Encode(v); err != nil {
		// The header/status is already sent, so we can't change the response;
		// just log. (slog default logger; request-scoped logger isn't here.)
		slog.Error("httpapi: encoding response", "err", err)
	}
}

// writeError emits the uniform envelope with a safe message + machine code.
func writeError(w http.ResponseWriter, status int, code, message string) {
	var body errorBody
	body.Error.Code = code
	body.Error.Message = message
	writeJSON(w, status, body)
}

// errorResponse maps a domain error to (status, code, message). This is the ONE
// place the translation lives, so every handler reports errors consistently and
// no raw error ever reaches the client. Unknown errors collapse to a generic
// 500 — we log the real cause server-side but tell the client nothing specific.
func errorResponse(w http.ResponseWriter, logger *slog.Logger, err error) {
	switch {
	case errors.Is(err, auth.ErrEmailTaken):
		writeError(w, http.StatusConflict, "email_taken", "email already registered")
	case errors.Is(err, auth.ErrInvalidCredentials):
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "invalid email or password")
	case errors.Is(err, auth.ErrInvalidEmail):
		writeError(w, http.StatusBadRequest, "invalid_email", "invalid email address")
	case errors.Is(err, auth.ErrWeakPassword):
		writeError(w, http.StatusBadRequest, "weak_password",
			"password must be 10-128 chars with upper, lower, and a digit")
	case errors.Is(err, auth.ErrUserNotFound):
		writeError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
	case errors.Is(err, auth.ErrTokenExpired):
		writeError(w, http.StatusUnauthorized, "token_expired", "token is expired")
	case errors.Is(err, auth.ErrTokenRevoked):
		writeError(w, http.StatusUnauthorized, "token_revoked", "token is revoked")
	case errors.Is(err, auth.ErrTokenInvalid):
		writeError(w, http.StatusUnauthorized, "token_invalid", "token is invalid")
	default:
		// Unknown/internal: log the real error, return an opaque 500.
		logger.Error("httpapi: unhandled error", "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal server error")
	}
}
