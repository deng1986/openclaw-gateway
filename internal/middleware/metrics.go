package middleware

import (
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"time"
)

// Metrics holds counters and gauges for Prometheus exposition.
// Uses sync/atomic functions (not types) for Go 1.16 compatibility.
type Metrics struct {
	httpRequestsTotal       int64 // atomic counter
	httpRequests2xx         int64 // atomic counter
	httpRequests3xx         int64 // atomic counter
	httpRequests4xx         int64 // atomic counter
	httpRequests5xx         int64 // atomic counter
	httpRequestsOther       int64 // atomic counter

	mu              sync.RWMutex
	sessionsActive  int64
	openclawHealthy int64
	pgHealthy       int64
	redisHealthy    int64

	startTime time.Time
}

// NewMetrics creates a new Metrics collector.
func NewMetrics() *Metrics {
	return &Metrics{startTime: time.Now()}
}

// RecordRequest increments request counters.
func (m *Metrics) RecordRequest(status int) {
	atomic.AddInt64(&m.httpRequestsTotal, 1)
	switch {
	case status < 300:
		atomic.AddInt64(&m.httpRequests2xx, 1)
	case status < 400:
		atomic.AddInt64(&m.httpRequests3xx, 1)
	case status < 500:
		atomic.AddInt64(&m.httpRequests4xx, 1)
	case status < 600:
		atomic.AddInt64(&m.httpRequests5xx, 1)
	default:
		atomic.AddInt64(&m.httpRequestsOther, 1)
	}
}

// SetSessionsActive updates the active session gauge.
func (m *Metrics) SetSessionsActive(n int64) {
	m.mu.Lock()
	m.sessionsActive = n
	m.mu.Unlock()
}

// SetHealth updates component health gauges.
func (m *Metrics) SetHealth(pgOK, redisOK, openclawOK bool) {
	m.mu.Lock()
	if pgOK {
		m.pgHealthy = 1
	} else {
		m.pgHealthy = 0
	}
	if redisOK {
		m.redisHealthy = 1
	} else {
		m.redisHealthy = 0
	}
	if openclawOK {
		m.openclawHealthy = 1
	} else {
		m.openclawHealthy = 0
	}
	m.mu.Unlock()
}

// Handler returns an http.Handler that serves Prometheus metrics.
func (m *Metrics) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4")
		m.mu.RLock()
		defer m.mu.RUnlock()

		uptime := time.Since(m.startTime).Seconds()

		fmt.Fprintf(w, "# HELP gateway_http_requests_total Total HTTP requests.\n")
		fmt.Fprintf(w, "# TYPE gateway_http_requests_total counter\n")
		fmt.Fprintf(w, "gateway_http_requests_total %d\n", atomic.LoadInt64(&m.httpRequestsTotal))

		fmt.Fprintf(w, "# HELP gateway_http_requests_by_status HTTP requests by status class.\n")
		fmt.Fprintf(w, "# TYPE gateway_http_requests_by_status counter\n")
		fmt.Fprintf(w, "gateway_http_requests_by_status{status=\"2xx\"} %d\n", atomic.LoadInt64(&m.httpRequests2xx))
		fmt.Fprintf(w, "gateway_http_requests_by_status{status=\"3xx\"} %d\n", atomic.LoadInt64(&m.httpRequests3xx))
		fmt.Fprintf(w, "gateway_http_requests_by_status{status=\"4xx\"} %d\n", atomic.LoadInt64(&m.httpRequests4xx))
		fmt.Fprintf(w, "gateway_http_requests_by_status{status=\"5xx\"} %d\n", atomic.LoadInt64(&m.httpRequests5xx))

		fmt.Fprintf(w, "# HELP gateway_sessions_active Number of active sessions.\n")
		fmt.Fprintf(w, "# TYPE gateway_sessions_active gauge\n")
		fmt.Fprintf(w, "gateway_sessions_active %d\n", m.sessionsActive)

		fmt.Fprintf(w, "# HELP gateway_health Component health status (1=healthy, 0=unhealthy).\n")
		fmt.Fprintf(w, "# TYPE gateway_health gauge\n")
		fmt.Fprintf(w, "gateway_health{component=\"postgres\"} %d\n", m.pgHealthy)
		fmt.Fprintf(w, "gateway_health{component=\"redis\"} %d\n", m.redisHealthy)
		fmt.Fprintf(w, "gateway_health{component=\"openclaw\"} %d\n", m.openclawHealthy)

		fmt.Fprintf(w, "# HELP gateway_uptime_seconds Gateway process uptime in seconds.\n")
		fmt.Fprintf(w, "# TYPE gateway_uptime_seconds gauge\n")
		fmt.Fprintf(w, "gateway_uptime_seconds %.0f\n", uptime)
	})
}

// MetricsMiddleware is an HTTP middleware that records request metrics.
func (m *Metrics) MetricsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		wrapped := &responseWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(wrapped, r)
		m.RecordRequest(wrapped.status)
	})
}
