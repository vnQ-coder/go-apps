package httpapi

import (
	"context"
	"net/http"
	"time"
)

// handleHealthz is the LIVENESS probe: "is the process alive?" It stays dumb (no
// dependency checks) — liveness failure tells an orchestrator to RESTART, so a
// flaky check here causes restart storms.
func (a *api) handleHealthz(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// handleReadyz is the READINESS probe: "can it serve traffic right now?" It
// pings Mongo and returns 503 if the DB is down, so a load balancer stops
// routing here WITHOUT a restart. Bounded by a short timeout so a hung DB can't
// hang the probe.
func (a *api) handleReadyz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if a.ready != nil {
		if err := a.ready(ctx); err != nil {
			a.logger.Warn("readiness check failed", "err", err, "request_id", requestIDFrom(r.Context()))
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "not_ready"})
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}
