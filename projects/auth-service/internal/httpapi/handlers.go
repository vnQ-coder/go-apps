package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/muhammadjamil/auth-service/internal/auth"
)

// maxBodyBytes caps request bodies. WHY: an unbounded body lets a client stream
// gigabytes and exhaust memory (a trivial DoS). 1 MiB is far more than any of
// our small JSON payloads need.
const maxBodyBytes = 1 << 20 // 1 MiB

// --- request / response DTOs ----------------------------------------------
//
// These are the WIRE types. They carry json tags (the domain types don't).
// Keeping wire types separate from domain types means changing the API shape
// never forces a change to the core, and vice versa.

type registerRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type userResponse struct {
	ID        string `json:"id"`
	Email     string `json:"email"`
	CreatedAt string `json:"created_at"`
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type tokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	TokenType    string `json:"token_type"` // always "Bearer"
	ExpiresIn    int    `json:"expires_in"` // access token TTL in seconds
}

type refreshRequest struct {
	RefreshToken string `json:"refresh_token"`
}

type logoutRequest struct {
	RefreshToken string `json:"refresh_token"`
}

// decodeJSON reads and strictly decodes the request body into dst. Two
// hardening measures:
//   - http.MaxBytesReader caps the size (DoS protection).
//   - DisallowUnknownFields rejects payloads with stray/unexpected keys, which
//     catches client bugs and typo'd field names early instead of silently
//     ignoring them.
//
// JS: roughly Express's express.json({limit:'1mb'}) plus a strict zod schema
// with .strict() to reject unknown keys.
func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("decode body: %w", err)
	}
	// Ensure there's no trailing garbage after the single JSON object.
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return fmt.Errorf("body must contain a single JSON object")
	}
	return nil
}

// handleRegister: POST /auth/register → 201 Created with the new user.
func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	var req registerRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid request body")
		return
	}

	u, err := s.svc.Register(r.Context(), req.Email, req.Password)
	if err != nil {
		errorResponse(w, loggerFrom(r.Context()), err)
		return
	}

	writeJSON(w, http.StatusCreated, toUserResponse(u))
}

// handleLogin: POST /auth/login → 200 with a token pair.
func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid request body")
		return
	}

	pair, err := s.svc.Login(r.Context(), req.Email, req.Password)
	if err != nil {
		errorResponse(w, loggerFrom(r.Context()), err)
		return
	}

	writeJSON(w, http.StatusOK, toTokenResponse(pair))
}

// handleRefresh: POST /auth/refresh → 200 with a NEW token pair (rotation).
func (s *Server) handleRefresh(w http.ResponseWriter, r *http.Request) {
	var req refreshRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid request body")
		return
	}
	if req.RefreshToken == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "refresh_token is required")
		return
	}

	pair, err := s.svc.Refresh(r.Context(), req.RefreshToken)
	if err != nil {
		errorResponse(w, loggerFrom(r.Context()), err)
		return
	}

	writeJSON(w, http.StatusOK, toTokenResponse(pair))
}

// handleLogout: POST /auth/logout → 204 No Content (idempotent revoke).
func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	var req logoutRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid request body")
		return
	}
	if req.RefreshToken == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "refresh_token is required")
		return
	}

	if err := s.svc.Logout(r.Context(), req.RefreshToken); err != nil {
		errorResponse(w, loggerFrom(r.Context()), err)
		return
	}

	writeJSON(w, http.StatusNoContent, nil)
}

// handleMe: GET /me (protected) → 200 with the authenticated user. The user id
// was placed in the context by authMiddleware, so this handler just reads it.
func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	userID, ok := userIDFrom(r.Context())
	if !ok {
		// Should be impossible if the middleware ran; treated as 401.
		writeError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}

	u, err := s.svc.Me(r.Context(), userID)
	if err != nil {
		errorResponse(w, loggerFrom(r.Context()), err)
		return
	}

	writeJSON(w, http.StatusOK, toUserResponse(u))
}

// --- mappers: domain → wire ------------------------------------------------

func toUserResponse(u auth.User) userResponse {
	return userResponse{
		ID:        u.ID,
		Email:     u.Email,
		CreatedAt: u.CreatedAt.UTC().Format("2006-01-02T15:04:05Z07:00"),
	}
}

func toTokenResponse(p auth.TokenPair) tokenResponse {
	return tokenResponse{
		AccessToken:  p.AccessToken,
		RefreshToken: p.RefreshToken,
		TokenType:    "Bearer",
		ExpiresIn:    p.ExpiresIn,
	}
}
