package middleware

import (
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"time"
)

// Metrics holds counters and gauges for Prometheus exposition.
// All methods are safe for concurrent use.
type Metrics struct {
	// Counters (monotonically increasing)
	httpRequestsTotal    atomic.Int64
	httpRequestsByStatus [6]atomic.Int64 // indexed by status class: 0=info, 1=2xx, 2=3xx, 3=4xx, 4=5xx, 5=other

	// Gauges (point-in-time)
	mu               sync.RWMutex
	sessionsActive   int64
	openclawHealthy  int64 // 1 = all healthy, 0 = some down
	pgHealthy        int64
	redisHealthy     int64

	// Uptime
	startTime time.Time
}

// NewMetrics creates a new Metrics collector.
func NewMetrics() *Metrics {
	return &Metrics{startTime: time.Now()}
}

// RecordRequest increments request counters.
func (m *Metrics) RecordRequest(status int, duration time.Duration) {
	m.httpRequestsTotal.Add(1)
	class := statusClass(status)
	if class < int64(len(m.httpRequestsByStatus)) {
		m.httpRequestsByStatus[class].Add(1)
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

		// Standard Prometheus text format
		fmt.Fprintf(w, "# HELP gateway_http_requests_total Total HTTP requests.\n")
		fmt.Fprintf(w, "# TYPE gateway_http_requests_total counter\n")
		fmt.Fprintf(w, "gateway_http_requests_total %d\n", m.httpRequestsTotal.Load())

		fmt.Fprintf(w, "# HELP gateway_http_requests_by_status HTTP requests by status class.\n")
		fmt.Fprintf(w, "# TYPE gateway_http_requests_by_status counter\n")
		for i, label := range []string{"info", "2xx", "3xx", "4xx", "5xx", "other"} {
			fmt.Fprintf(w, "gateway_http_requests_by_status{status=\"%s\"} %d\n", label, m.httpRequestsByStatus[i].Load())
		}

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
		start := time.Now()
		wrapped := &responseWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(wrapped, r)
		m.RecordRequest(wrapped.status, time.Since(start))
	})
}

func statusClass(status int) int64 {
	switch {
	case status < 200:
		return 0 // info (1xx)
	case status < 300:
		return 1 // 2xx
	case status < 400:
		return 2 // 3xx
	case status < 500:
		return 3 // 4xx
	case status < 600:
		return 4 // 5xx
	default:
		return 5
	}
}
