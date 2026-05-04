// Package health provides liveness and readiness probes.
//
// Two endpoints with distinct semantics:
//   - /healthz → liveness: process is alive (no dependency checks)
//   - /readyz  → readiness: PG + Redis + OpenClaw instances are reachable
//
// K8s uses /healthz for liveness probe (won't kill a pod just because DB is down).
// Feishu adapter uses /readyz to decide whether to route through Gateway or fall back to direct.
package health

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"gateway/internal/storage"
)

// Handler serves /healthz and /readyz.
type Handler struct {
	pg           storage.HealthChecker
	redis        storage.HealthChecker
	instancePool storage.InstancePool
}

// NewHandler creates a health check handler.
func NewHandler(pg, redis storage.HealthChecker, pool storage.InstancePool) *Handler {
	return &Handler{pg: pg, redis: redis, instancePool: pool}
}

// RegisterRoutes registers health check endpoints on the given mux.
// The mux should be a standalone debug/internal router (not the main API router).
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/healthz", h.healthz)
	mux.HandleFunc("/readyz", h.readyz)
}

// healthz returns 200 if the process is alive.
func (h *Handler) healthz(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

// readyz checks downstream dependencies and returns 200 if all are healthy, 503 otherwise.
func (h *Handler) readyz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	checks := make(map[string]string)

	if err := h.pg.Ping(ctx); err != nil {
		checks["pg"] = "unhealthy: " + err.Error()
	} else {
		checks["pg"] = "ok"
	}

	if err := h.redis.Ping(ctx); err != nil {
		checks["redis"] = "unhealthy: " + err.Error()
	} else {
		checks["redis"] = "ok"
	}

	// Check at least one OpenClaw instance is reachable.
	healthy, err := h.instancePool.ListHealthy(ctx)
	if err != nil || len(healthy) == 0 {
		checks["openclaw"] = "unhealthy: no instances available"
	} else {
		checks["openclaw"] = "ok"
	}

	allOk := true
	for _, v := range checks {
		if v != "ok" {
			allOk = false
			break
		}
	}

	w.Header().Set("Content-Type", "application/json")
	if allOk {
		w.WriteHeader(http.StatusOK)
	} else {
		w.WriteHeader(http.StatusServiceUnavailable)
	}
	json.NewEncoder(w).Encode(map[string]interface{}{
		"status": statusString(allOk),
		"checks": checks,
	})
}

func statusString(ok bool) string {
	if ok {
		return "ready"
	}
	return "not_ready"
}
