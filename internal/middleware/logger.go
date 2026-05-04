package middleware

import (
	"encoding/json"
	"log"
	"net/http"
	"time"
)

// responseWriter wraps http.ResponseWriter to capture status code and bytes written.
type responseWriter struct {
	http.ResponseWriter
	status       int
	bytesWritten int64
}

func (rw *responseWriter) WriteHeader(status int) {
	rw.status = status
	rw.ResponseWriter.WriteHeader(status)
}

func (rw *responseWriter) Write(b []byte) (int, error) {
	if rw.status == 0 {
		rw.status = http.StatusOK
	}
	n, err := rw.ResponseWriter.Write(b)
	rw.bytesWritten += int64(n)
	return n, err
}

// logEntry is the structured JSON log line for a single request.
type logEntry struct {
	RequestID  string `json:"request_id,omitempty"`
	Method     string `json:"method"`
	Path       string `json:"path"`
	Status     int    `json:"status"`
	DurationMs int64  `json:"duration_ms"`
	Bytes      int64  `json:"bytes"`
	RemoteAddr string `json:"remote_addr,omitempty"`
	UserAgent  string `json:"user_agent,omitempty"`
	Level      string `json:"level"`
}

// StructuredLogger is a middleware that logs each request as structured JSON.
// Uses standard log package for Go 1.16 compatibility.
func StructuredLogger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		wrapped := &responseWriter{ResponseWriter: w, status: http.StatusOK}

		next.ServeHTTP(wrapped, r)

		requestID := r.Header.Get("X-Request-ID")
		if requestID == "" {
			if id := r.Context().Value("request_id"); id != nil {
				if s, ok := id.(string); ok {
					requestID = s
				}
			}
		}

		level := "info"
		if wrapped.status >= 500 {
			level = "error"
		} else if wrapped.status >= 400 {
			level = "warn"
		}

		entry := logEntry{
			RequestID:  requestID,
			Method:     r.Method,
			Path:       r.URL.Path,
			Status:     wrapped.status,
			DurationMs: time.Since(start).Milliseconds(),
			Bytes:      wrapped.bytesWritten,
			RemoteAddr: r.RemoteAddr,
			UserAgent:  r.UserAgent(),
			Level:      level,
		}

		b, _ := json.Marshal(entry)
		log.Println(string(b))
	})
}
