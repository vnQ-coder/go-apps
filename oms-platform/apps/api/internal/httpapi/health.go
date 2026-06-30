package httpapi

import (
	"context"
	"net/http"
	"time"
)

// handleHealthz is the LIVENESS probe: "is this process alive?" It stays dumb —
// no dependency checks. Liveness failure => orchestrator RESTARTS the pod, so a
// flaky check here causes restart storms.
func (a *API) handleHealthz(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// handleReadyz is the READINESS probe: "can it serve traffic right now?" It
// actually pings the DB; if that fails we return 503 so the load balancer stops
// routing to this instance WITHOUT the orchestrator restarting it. We bound the
// check with a short timeout so a hung DB can't hang the probe itself.
func (a *API) handleReadyz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()

	if a.ready != nil {
		if err := a.ready(ctx); err != nil {
			a.logger.Warn("readiness check failed", "err", err, "request_id", RequestIDFrom(r.Context()))
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "not_ready"})
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}

// handleVersion reports the build version so you can confirm which build runs
// in a given environment.
func (a *API) handleVersion(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"version": a.version})
}
