package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/muhammadjamil/job-queue/internal/job"
)

// maxBodyBytes caps request bodies to defend against memory-exhaustion from a
// malicious or buggy client sending a giant payload.
const maxBodyBytes = 1 << 20 // 1 MiB.

// JobService is the slice of job.Service the HTTP layer needs. Depending on an
// interface (not the concrete *Service) keeps handlers easy to unit-test with a
// fake.
//
// JS: like typing your controller against an `interface JobService` so tests
// can inject a stub.
type JobService interface {
	Enqueue(ctx context.Context, p job.EnqueueParams) (job.Job, error)
	Get(ctx context.Context, id string) (job.Job, error)
	List(ctx context.Context, status job.Status, limit int) ([]job.Job, error)
}

// Pinger is the readiness dependency (the DB pool). Defined narrowly so /readyz
// can be tested without a real pool.
type Pinger interface {
	Ping(ctx context.Context) error
}

// enqueueRequest is the POST /jobs body.
type enqueueRequest struct {
	Type    string          `json:"type"`
	Payload json.RawMessage `json:"payload"`
}

// handleEnqueue: POST /jobs -> 202 Accepted with the created job.
//
// WHY 202 (not 201): the work is ACCEPTED for asynchronous processing, not
// completed. 202 is the honest status for "queued, will run later."
func (s *Server) handleEnqueue(w http.ResponseWriter, r *http.Request) {
	var req enqueueRequest
	if err := decodeJSON(w, r, &req); err != nil {
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}

	j, err := s.jobs.Enqueue(r.Context(), job.EnqueueParams{
		Type:    req.Type,
		Payload: req.Payload,
	})
	if err != nil {
		switch {
		case errors.Is(err, job.ErrInvalidType):
			respondError(w, http.StatusBadRequest, "field 'type' is required")
		case errors.Is(err, job.ErrEmptyPayload):
			respondError(w, http.StatusBadRequest, "field 'payload' is required")
		default:
			s.logger.Error("enqueue failed", "error", err)
			respondError(w, http.StatusInternalServerError, "could not enqueue job")
		}
		return
	}
	respondJSON(w, http.StatusAccepted, j)
}

// handleGet: GET /jobs/{id} -> 200 with the job, or 404.
func (s *Server) handleGet(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id") // Go 1.22+ path wildcard, no router library needed.
	j, err := s.jobs.Get(r.Context(), id)
	if err != nil {
		if errors.Is(err, job.ErrNotFound) {
			respondError(w, http.StatusNotFound, "job not found")
			return
		}
		s.logger.Error("get failed", "error", err, "id", id)
		respondError(w, http.StatusInternalServerError, "could not fetch job")
		return
	}
	respondJSON(w, http.StatusOK, j)
}

// handleList: GET /jobs?status=&limit= -> 200 with a list.
func (s *Server) handleList(w http.ResponseWriter, r *http.Request) {
	status := job.Status(r.URL.Query().Get("status"))

	limit := 100
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			respondError(w, http.StatusBadRequest, "invalid 'limit'")
			return
		}
		limit = n
	}

	jobs, err := s.jobs.List(r.Context(), status, limit)
	if err != nil {
		if errors.Is(err, job.ErrInvalidStatus) {
			respondError(w, http.StatusBadRequest, "invalid 'status'")
			return
		}
		s.logger.Error("list failed", "error", err)
		respondError(w, http.StatusInternalServerError, "could not list jobs")
		return
	}
	// Never return a null JSON array — make it [] when empty.
	if jobs == nil {
		jobs = []job.Job{}
	}
	respondJSON(w, http.StatusOK, jobs)
}

// handleHealthz: liveness. Always 200 if the process is up.
func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	respondJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// handleReadyz: readiness. 200 only if the DB responds, else 503.
//
// WHY split liveness vs readiness: an orchestrator restarts on liveness failure
// but only stops routing traffic on readiness failure. A DB blip shouldn't
// trigger a pod restart loop.
func (s *Server) handleReadyz(w http.ResponseWriter, r *http.Request) {
	if s.pinger == nil {
		respondError(w, http.StatusServiceUnavailable, "no database configured")
		return
	}
	if err := s.pinger.Ping(r.Context()); err != nil {
		s.logger.Warn("readyz: db ping failed", "error", err)
		respondError(w, http.StatusServiceUnavailable, "database not ready")
		return
	}
	respondJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}

// decodeJSON enforces the body cap and rejects unknown fields, so typos in
// client payloads fail loudly instead of being silently dropped.
func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return errors.New("invalid JSON body: " + err.Error())
	}
	// Reject trailing garbage after the JSON value (e.g. two objects).
	if dec.More() {
		return errors.New("request body must contain a single JSON object")
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF && err != nil {
		return errors.New("request body must contain a single JSON object")
	}
	return nil
}
