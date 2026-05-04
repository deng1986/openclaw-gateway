package health

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

// ---- Mock implementations ----

// mockHealthChecker implements storage.HealthChecker for testing.
type mockHealthChecker struct {
	pingErr error
}

func (m *mockHealthChecker) Ping(ctx context.Context) error {
	return m.pingErr
}

// mockInstancePool implements storage.InstancePool for testing.
type mockInstancePool struct {
	healthy []string
	listErr error
}

func (m *mockInstancePool) ListHealthy(ctx context.Context) ([]string, error) {
	if m.listErr != nil {
		return nil, m.listErr
	}
	return m.healthy, nil
}

func (m *mockInstancePool) IsHealthy(ctx context.Context, instanceID string) bool {
	for _, id := range m.healthy {
		if id == instanceID {
			return true
		}
	}
	return false
}

// ---- Tests ----

// TestHealthzAlwaysOK verifies /healthz returns 200 regardless of dependency state.
func TestHealthzAlwaysOK(t *testing.T) {
	h := NewHandler(
		&mockHealthChecker{pingErr: errors.New("pg down")},
		&mockHealthChecker{pingErr: errors.New("redis down")},
		&mockInstancePool{healthy: nil},
	)

	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	w := httptest.NewRecorder()
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected 200 for /healthz, got %d", w.Code)
	}

	var resp map[string]string
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if resp["status"] != "ok" {
		t.Errorf("expected status=ok, got %s", resp["status"])
	}
}

// TestReadyzAllHealthy verifies /readyz returns 200 when all dependencies are healthy.
func TestReadyzAllHealthy(t *testing.T) {
	h := NewHandler(
		&mockHealthChecker{pingErr: nil},
		&mockHealthChecker{pingErr: nil},
		&mockInstancePool{healthy: []string{"inst-001", "inst-002"}},
	)

	req := httptest.NewRequest(http.MethodGet, "/readyz", nil)
	w := httptest.NewRecorder()
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected 200 for /readyz (all healthy), got %d", w.Code)
	}

	var resp struct {
		Status string            `json:"status"`
		Checks map[string]string `json:"checks"`
	}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if resp.Status != "ready" {
		t.Errorf("expected status=ready, got %s", resp.Status)
	}
	if resp.Checks["pg"] != "ok" {
		t.Errorf("expected pg=ok, got %s", resp.Checks["pg"])
	}
	if resp.Checks["redis"] != "ok" {
		t.Errorf("expected redis=ok, got %s", resp.Checks["redis"])
	}
	if resp.Checks["openclaw"] != "ok" {
		t.Errorf("expected openclaw=ok, got %s", resp.Checks["openclaw"])
	}
}

// TestReadyzPGUnhealthy verifies /readyz returns 503 when PG is down.
func TestReadyzPGUnhealthy(t *testing.T) {
	h := NewHandler(
		&mockHealthChecker{pingErr: errors.New("connection refused")},
		&mockHealthChecker{pingErr: nil},
		&mockInstancePool{healthy: []string{"inst-001"}},
	)

	req := httptest.NewRequest(http.MethodGet, "/readyz", nil)
	w := httptest.NewRecorder()
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("expected 503 for /readyz (pg down), got %d", w.Code)
	}

	var resp struct {
		Status string            `json:"status"`
		Checks map[string]string `json:"checks"`
	}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if resp.Status != "not_ready" {
		t.Errorf("expected status=not_ready, got %s", resp.Status)
	}
	if resp.Checks["pg"] == "ok" {
		t.Error("expected pg to be unhealthy")
	}
	// Redis should still be healthy.
	if resp.Checks["redis"] != "ok" {
		t.Errorf("expected redis=ok, got %s", resp.Checks["redis"])
	}
}

// TestReadyzAllUnhealthy verifies /readyz returns 503 when all dependencies are down.
func TestReadyzAllUnhealthy(t *testing.T) {
	h := NewHandler(
		&mockHealthChecker{pingErr: errors.New("pg timeout")},
		&mockHealthChecker{pingErr: errors.New("redis timeout")},
		&mockInstancePool{healthy: nil}, // no instances
	)

	req := httptest.NewRequest(http.MethodGet, "/readyz", nil)
	w := httptest.NewRecorder()
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("expected 503 for /readyz (all down), got %d", w.Code)
	}

	var resp struct {
		Status string            `json:"status"`
		Checks map[string]string `json:"checks"`
	}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if resp.Status != "not_ready" {
		t.Errorf("expected status=not_ready, got %s", resp.Status)
	}
	// All checks should indicate unhealthy.
	for _, component := range []string{"pg", "redis", "openclaw"} {
		if resp.Checks[component] == "ok" {
			t.Errorf("expected %s to be unhealthy", component)
		}
	}
}
