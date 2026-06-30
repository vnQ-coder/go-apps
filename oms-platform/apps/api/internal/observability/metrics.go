// Package observability holds cross-cutting telemetry: metrics (here), and the
// home for tracing/profiling wiring. Metrics answer "how is the service
// behaving in aggregate?" — request rates, error rates, latency distributions —
// which logs (per-event) can't show at a glance.
package observability

import (
	"net/http"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Metrics bundles the Prometheus collectors for HTTP traffic. We use our OWN
// registry (not the global default) so tests can construct independent Metrics
// without "duplicate collector" panics from re-registration.
type Metrics struct {
	registry  *prometheus.Registry
	requests  *prometheus.CounterVec
	durations *prometheus.HistogramVec
}

// NewMetrics constructs and registers the collectors.
func NewMetrics() *Metrics {
	reg := prometheus.NewRegistry()

	requests := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "http_requests_total",
		Help: "Total HTTP requests by method, route and status code.",
	}, []string{"method", "route", "status"})

	durations := prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name: "http_request_duration_seconds",
		Help: "HTTP request latency distribution.",
		// Buckets tuned for a typical API: sub-ms to a couple seconds. The
		// histogram lets Prometheus compute p50/p95/p99 latency.
		Buckets: []float64{0.001, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5},
	}, []string{"method", "route", "status"})

	reg.MustRegister(requests, durations)
	// Also expose Go runtime + process metrics (GC, goroutines, memory, FDs).
	reg.MustRegister(prometheus.NewGoCollector(), prometheus.NewProcessCollector(prometheus.ProcessCollectorOpts{}))

	return &Metrics{registry: reg, requests: requests, durations: durations}
}

// ExposeHandler returns the /metrics HTTP handler for Prometheus to scrape.
func (m *Metrics) ExposeHandler() http.Handler {
	return promhttp.HandlerFor(m.registry, promhttp.HandlerOpts{})
}

// Middleware records each request's count and latency. It is a standard
// func(http.Handler) http.Handler so it slots into the existing chain.
//
// IMPORTANT: we label by ROUTE PATTERN (e.g. "/orders/{id}"), not the raw path
// (e.g. "/orders/abc-123"). Labeling by raw path would create unbounded label
// cardinality (one series per order id) and blow up Prometheus memory. Using
// r.Pattern (Go 1.22+) gives the matched route template instead.
func (m *Metrics) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusCapture{ResponseWriter: w, status: http.StatusOK}

		next.ServeHTTP(rec, r)

		route := r.Pattern // matched route template; "" for unmatched
		if route == "" {
			route = "unmatched"
		}
		status := strconv.Itoa(rec.status)
		m.requests.WithLabelValues(r.Method, route, status).Inc()
		m.durations.WithLabelValues(r.Method, route, status).Observe(time.Since(start).Seconds())
	})
}

// statusCapture records the status code (the ResponseWriter hides it otherwise).
type statusCapture struct {
	http.ResponseWriter
	status int
}

func (s *statusCapture) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}
