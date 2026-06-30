package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/muhammadjamil/todo-api/internal/todo"
)

// createRequest is the JSON body for POST /todos. A DTO kept SEPARATE from
// todo.Todo so the wire contract never couples to internal fields (clients must
// not set Status/timestamps).
type createRequest struct {
	Title       string        `json:"title"`
	Description string        `json:"description"`
	Priority    todo.Priority `json:"priority"`
	Tags        []string      `json:"tags"`
	DueDate     *time.Time    `json:"due_date"`
}

func (a *api) handleCreate(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20) // cap body at 1 MiB
	var req createRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_json", "malformed request body")
		return
	}
	t, err := a.service.Create(r.Context(), todo.CreateInput{
		Title:       req.Title,
		Description: req.Description,
		Priority:    req.Priority,
		Tags:        req.Tags,
		DueDate:     req.DueDate,
	})
	if err != nil {
		a.writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, t)
}

func (a *api) handleList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	p := todo.ListParams{
		Status:   todo.Status(q.Get("status")),
		Priority: todo.Priority(q.Get("priority")),
		Limit:    atoiDefault(q.Get("limit"), 20),
		Offset:   atoiDefault(q.Get("offset"), 0),
	}
	items, err := a.service.List(r.Context(), p)
	if err != nil {
		a.writeDomainError(w, r, err)
		return
	}
	// Always return an array (never null) for an empty result — friendlier to
	// clients. JS: like returning [] instead of null from a list endpoint.
	if items == nil {
		items = []*todo.Todo{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"todos": items, "limit": p.Limit, "offset": p.Offset})
}

func (a *api) handleGet(w http.ResponseWriter, r *http.Request) {
	t, err := a.service.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		a.writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

// updateRequest is a PARTIAL (PATCH) body: pointers distinguish "not provided"
// (nil) from "set to empty". clear_due explicitly removes the due date.
type updateRequest struct {
	Title       *string        `json:"title"`
	Description *string        `json:"description"`
	Priority    *todo.Priority `json:"priority"`
	Tags        *[]string      `json:"tags"`
	DueDate     *time.Time     `json:"due_date"`
	ClearDue    bool           `json:"clear_due"`
}

func (a *api) handleUpdate(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var req updateRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_json", "malformed request body")
		return
	}
	t, err := a.service.Update(r.Context(), r.PathValue("id"), todo.UpdateInput{
		Title:       req.Title,
		Description: req.Description,
		Priority:    req.Priority,
		Tags:        req.Tags,
		DueDate:     req.DueDate,
		ClearDue:    req.ClearDue,
	})
	if err != nil {
		a.writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

func (a *api) handleComplete(w http.ResponseWriter, r *http.Request) {
	t, err := a.service.Complete(r.Context(), r.PathValue("id"))
	if err != nil {
		a.writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

func (a *api) handleDelete(w http.ResponseWriter, r *http.Request) {
	if err := a.service.Delete(r.Context(), r.PathValue("id")); err != nil {
		a.writeDomainError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent) // 204: success, no body
}

func atoiDefault(s string, def int) int {
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}
	return def
}

// writeDomainError is the single seam mapping DOMAIN errors to HTTP statuses.
// errors.Is keeps it robust to wrapped errors; unknown errors become a 500 with
// no internal detail leaked.
func (a *api) writeDomainError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, todo.ErrNotFound):
		writeError(w, r, http.StatusNotFound, "not_found", "todo not found")
	case errors.Is(err, todo.ErrInvalidTransition):
		writeError(w, r, http.StatusConflict, "invalid_transition", "todo cannot make that status change")
	case errors.Is(err, todo.ErrEmptyTitle),
		errors.Is(err, todo.ErrTitleTooLong),
		errors.Is(err, todo.ErrInvalidStatus),
		errors.Is(err, todo.ErrInvalidPriority):
		writeError(w, r, http.StatusBadRequest, "validation", "request validation failed")
	default:
		a.logger.Error("unhandled error", "err", err, "request_id", requestIDFrom(r.Context()))
		writeError(w, r, http.StatusInternalServerError, "internal", "internal server error")
	}
}
