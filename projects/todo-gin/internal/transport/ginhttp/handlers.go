// Package ginhttp is the HTTP transport implemented with the Gin framework.
// It is the ONLY place that imports gin — the domain/service/repo stay
// framework-agnostic, which is exactly why we could port them from the stdlib
// version without changes. Swapping frameworks touches only this package.
package ginhttp

import (
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/muhammadjamil/todo-gin/internal/realtime"
	"github.com/muhammadjamil/todo-gin/internal/todo"
)

// Handlers holds the dependencies the route handlers need. Methods on *Handlers
// are the Gin handler functions.
type Handlers struct {
	svc         TodoService
	hub         *realtime.Hub
	ready       ReadinessChecker
	log         *slog.Logger
	openAPISpec []byte
}

// --- request DTOs (with Gin binding tags) ---------------------------------
//
// Gin uses go-playground/validator under the hood: `binding:"required"` and
// friends validate the SHAPE of the request before our code runs. The DOMAIN
// still enforces business rules — binding tags are a cheap first gate, not a
// replacement for domain validation.

type createTodoRequest struct {
	Title       string     `json:"title"       binding:"required,max=200"`
	Description string     `json:"description"`
	Priority    string     `json:"priority"    binding:"omitempty,oneof=low medium high"`
	Tags        []string   `json:"tags"`
	DueDate     *time.Time `json:"due_date"`
}

type updateTodoRequest struct {
	Title       *string    `json:"title"       binding:"omitempty,max=200"`
	Description *string    `json:"description"`
	Priority    *string    `json:"priority"    binding:"omitempty,oneof=low medium high"`
	Tags        *[]string  `json:"tags"`
	DueDate     *time.Time `json:"due_date"`
	ClearDue    bool       `json:"clear_due"`
}

// --- handlers -------------------------------------------------------------

func (h *Handlers) create(c *gin.Context) {
	var req createTodoRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, http.StatusBadRequest, "invalid_request", "malformed or invalid request body")
		return
	}
	t, err := h.svc.Create(c.Request.Context(), todo.CreateInput{
		Title:       req.Title,
		Description: req.Description,
		Priority:    todo.Priority(req.Priority),
		Tags:        req.Tags,
		DueDate:     req.DueDate,
	})
	if err != nil {
		h.respondDomainError(c, err)
		return
	}
	c.JSON(http.StatusCreated, t)
}

func (h *Handlers) list(c *gin.Context) {
	res, err := h.svc.List(c.Request.Context(), todo.ListParams{
		Status:   todo.Status(c.Query("status")),
		Priority: todo.Priority(c.Query("priority")),
		Limit:    atoiDefault(c.Query("limit"), 20),
		Offset:   atoiDefault(c.Query("offset"), 0),
	})
	if err != nil {
		h.respondDomainError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"todos": res})
}

func (h *Handlers) get(c *gin.Context) {
	t, err := h.svc.Get(c.Request.Context(), c.Param("id"))
	if err != nil {
		h.respondDomainError(c, err)
		return
	}
	c.JSON(http.StatusOK, t)
}

func (h *Handlers) update(c *gin.Context) {
	var req updateTodoRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, http.StatusBadRequest, "invalid_request", "malformed or invalid request body")
		return
	}
	in := todo.UpdateInput{
		Title:       req.Title,
		Description: req.Description,
		Tags:        req.Tags,
		DueDate:     req.DueDate,
		ClearDue:    req.ClearDue,
	}
	if req.Priority != nil {
		p := todo.Priority(*req.Priority)
		in.Priority = &p
	}
	t, err := h.svc.Update(c.Request.Context(), c.Param("id"), in)
	if err != nil {
		h.respondDomainError(c, err)
		return
	}
	c.JSON(http.StatusOK, t)
}

func (h *Handlers) complete(c *gin.Context) {
	t, err := h.svc.Complete(c.Request.Context(), c.Param("id"))
	if err != nil {
		h.respondDomainError(c, err)
		return
	}
	c.JSON(http.StatusOK, t)
}

func (h *Handlers) delete(c *gin.Context) {
	if err := h.svc.Delete(c.Request.Context(), c.Param("id")); err != nil {
		h.respondDomainError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// wsTodos upgrades the connection to a WebSocket and registers it with the hub,
// so the client receives every todo event (created/updated/completed/deleted)
// in real time. Gin's c.Writer/c.Request are the standard http types, so the
// framework-agnostic realtime.Serve works unchanged.
func (h *Handlers) wsTodos(c *gin.Context) {
	if err := realtime.Serve(h.hub, c.Writer, c.Request); err != nil {
		h.log.Error("websocket upgrade failed", "err", err)
	}
}

// --- health + docs --------------------------------------------------------

func (h *Handlers) healthz(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"status": "ok"}) }

func (h *Handlers) readyz(c *gin.Context) {
	ctx, cancel := contextWithTimeout(c, 2*time.Second)
	defer cancel()
	if h.ready != nil {
		if err := h.ready(ctx); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"status": "not_ready"})
			return
		}
	}
	c.JSON(http.StatusOK, gin.H{"status": "ready"})
}

func (h *Handlers) openAPI(c *gin.Context) {
	if h.openAPISpec == nil {
		respondError(c, http.StatusNotFound, "not_found", "openapi spec not configured")
		return
	}
	c.Data(http.StatusOK, "application/yaml; charset=utf-8", h.openAPISpec)
}

func (h *Handlers) docs(c *gin.Context) {
	c.Header("Content-Security-Policy",
		"default-src 'self'; script-src 'self' 'unsafe-inline' https://unpkg.com; "+
			"style-src 'self' 'unsafe-inline' https://unpkg.com; img-src 'self' data: https:; connect-src 'self'")
	c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(swaggerUIHTML))
}

// --- error mapping --------------------------------------------------------

func (h *Handlers) respondDomainError(c *gin.Context, err error) {
	status, code, msg := classifyDomainError(err)
	rid := c.GetString(requestIDKey)
	if status >= http.StatusInternalServerError {
		h.log.Error("request failed", "err", err, "code", code, "request_id", rid)
	} else {
		h.log.Info("request rejected", "err", err, "code", code, "request_id", rid)
	}
	respondError(c, status, code, msg)
}

func classifyDomainError(err error) (int, string, string) {
	switch {
	case errors.Is(err, todo.ErrNotFound):
		return http.StatusNotFound, "not_found", "todo not found"
	case errors.Is(err, todo.ErrInvalidTransition):
		return http.StatusConflict, "invalid_transition", "the todo cannot perform this action in its current state"
	case errors.Is(err, todo.ErrEmptyTitle),
		errors.Is(err, todo.ErrTitleTooLong),
		errors.Is(err, todo.ErrInvalidPriority),
		errors.Is(err, todo.ErrInvalidStatus):
		return http.StatusBadRequest, "validation", "request validation failed"
	default:
		return http.StatusInternalServerError, "internal", "internal server error"
	}
}
