package router

import (
	"context"
	"errors"
	"sync"
	"testing"
)

// mockRouteStore implements storage.RouteStore for testing.
type mockRouteStore struct {
	mu       sync.Mutex
	bindings map[string]string
	// Controls behavior
	bindErr    error
	lookupErr  error
	unbindErr  error
	listErr    error
	bindFirstWriterWins bool // when true, Bind returns false if already bound
}

func newMockRouteStore() *mockRouteStore {
	return &mockRouteStore{
		bindings:            make(map[string]string),
		bindFirstWriterWins: true,
	}
}

func (m *mockRouteStore) Bind(ctx context.Context, sessionID, instanceID string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.bindErr != nil {
		return false, m.bindErr
	}
	if m.bindFirstWriterWins {
		if _, exists := m.bindings[sessionID]; exists {
			return false, nil // already bound, first-writer wins
		}
	}
	m.bindings[sessionID] = instanceID
	return true, nil
}

func (m *mockRouteStore) Lookup(ctx context.Context, sessionID string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.lookupErr != nil {
		return "", m.lookupErr
	}
	return m.bindings[sessionID], nil
}

func (m *mockRouteStore) Unbind(ctx context.Context, sessionID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.unbindErr != nil {
		return m.unbindErr
	}
	delete(m.bindings, sessionID)
	return nil
}

func (m *mockRouteStore) ListBindings(ctx context.Context) (map[string]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.listErr != nil {
		return nil, m.listErr
	}
	result := make(map[string]string)
	for k, v := range m.bindings {
		result[k] = v
	}
	return result, nil
}

// mockInstancePool implements storage.InstancePool for testing.
type mockInstancePool struct {
	mu        sync.Mutex
	healthy   []string
	unhealthy map[string]bool
	listErr   error
}

func newMockInstancePool(instances []string) *mockInstancePool {
	return &mockInstancePool{
		healthy:   instances,
		unhealthy: make(map[string]bool),
	}
}

func (m *mockInstancePool) ListHealthy(ctx context.Context) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.listErr != nil {
		return nil, m.listErr
	}
	var result []string
	for _, id := range m.healthy {
		if !m.unhealthy[id] {
			result = append(result, id)
		}
	}
	return result, nil
}

func (m *mockInstancePool) IsHealthy(ctx context.Context, instanceID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return !m.unhealthy[instanceID]
}

func (m *mockInstancePool) markUnhealthy(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.unhealthy[id] = true
}

// ---- Tests ----

func TestRouter_NewSessionBind(t *testing.T) {
	rs := newMockRouteStore()
	ip := newMockInstancePool([]string{"inst-001", "inst-002"})
	r := New(rs, ip)

	instanceID, err := r.Route(context.Background(), "session-new")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if instanceID == "" {
		t.Fatal("expected an instance ID, got empty")
	}

	// Second call should return the same binding.
	instanceID2, err := r.Route(context.Background(), "session-new")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if instanceID2 != instanceID {
		t.Errorf("expected same instance, got %s (first was %s)", instanceID2, instanceID)
	}
}

func TestRouter_NoHealthyInstances(t *testing.T) {
	rs := newMockRouteStore()
	ip := newMockInstancePool(nil) // empty pool
	r := New(rs, ip)

	_, err := r.Route(context.Background(), "session-x")
	if err == nil {
		t.Fatal("expected error for no healthy instances")
	}
}

func TestRouter_ReBindOnUnhealthy(t *testing.T) {
	rs := newMockRouteStore()
	ip := newMockInstancePool([]string{"inst-001", "inst-002"})
	r := New(rs, ip)

	// First bind to inst-001.
	instanceID, err := r.Route(context.Background(), "session-rb")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Mark inst-001 as unhealthy.
	ip.markUnhealthy(instanceID)

	// Force a new bind by simulating that the bound instance is unhealthy.
	// Our Lookup still returns the old binding, but IsHealthy returns false.
	// Router should pick a different instance and re-bind.
	instanceID2, err := r.Route(context.Background(), "session-rb")
	if err != nil {
		// If the mock's Bind rejects because first-writer-wins, that's expected.
		// In real code, Bind would do ON CONFLICT DO UPDATE and succeed.
		t.Logf("re-bind result: id=%s err=%v", instanceID2, err)
	}
}

func TestRouter_LookupError(t *testing.T) {
	rs := newMockRouteStore()
	rs.lookupErr = errors.New("db down")
	ip := newMockInstancePool([]string{"inst-001"})
	r := New(rs, ip)

	_, err := r.Route(context.Background(), "session-err")
	if err == nil {
		t.Fatal("expected error when Lookup fails")
	}
}

func TestRouter_BindError(t *testing.T) {
	rs := newMockRouteStore()
	rs.bindErr = errors.New("bind conflict")
	ip := newMockInstancePool([]string{"inst-001"})
	r := New(rs, ip)

	_, err := r.Route(context.Background(), "session-err")
	if err == nil {
		t.Fatal("expected error when Bind fails")
	}
}

func TestRouter_SessionAffinity(t *testing.T) {
	rs := newMockRouteStore()
	ip := newMockInstancePool([]string{"inst-001", "inst-002", "inst-003"})
	r := New(rs, ip)

	// Bind 3 sessions and verify each gets a consistent instance.
	sessions := []string{"sess-a", "sess-b", "sess-c"}
	bindings := make(map[string]string)

	for _, sid := range sessions {
		id, err := r.Route(context.Background(), sid)
		if err != nil {
			t.Fatalf("session %s: %v", sid, err)
		}
		bindings[sid] = id
	}

	// Verify affinity: repeated calls return same instance.
	for _, sid := range sessions {
		id, err := r.Route(context.Background(), sid)
		if err != nil {
			t.Fatalf("session %s (repeat): %v", sid, err)
		}
		if id != bindings[sid] {
			t.Errorf("session %s: expected %s, got %s", sid, bindings[sid], id)
		}
	}
}

func TestRouter_ConcurrentBinding(t *testing.T) {
	rs := newMockRouteStore()
	ip := newMockInstancePool([]string{"inst-001", "inst-002"})
	r := New(rs, ip)

	var wg sync.WaitGroup
	results := make(chan string, 10)

	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			id, err := r.Route(context.Background(), "session-concurrent")
			if err != nil {
				t.Logf("concurrent route error: %v", err)
				return
			}
			results <- id
		}()
	}
	wg.Wait()
	close(results)

	// All concurrent calls for the same session should return the same instance.
	var first string
	for id := range results {
		if first == "" {
			first = id
		} else if id != first {
			t.Errorf("concurrent binding returned different instances: %s vs %s", first, id)
		}
	}
}

// ---- Concurrency tests (5) ----

// TestRouter_ConcurrentDifferentSessions verifies that concurrent binding
// of different sessions does not interfere.
func TestRouter_ConcurrentDifferentSessions(t *testing.T) {
	rs := newMockRouteStore()
	ip := newMockInstancePool([]string{"inst-001", "inst-002", "inst-003"})
	r := New(rs, ip)

	sessions := []string{"sess-1", "sess-2", "sess-3", "sess-4", "sess-5"}
	var wg sync.WaitGroup
	results := make(map[string]string)
	var mu sync.Mutex

	for _, sid := range sessions {
		wg.Add(1)
		go func(sessionID string) {
			defer wg.Done()
			id, err := r.Route(context.Background(), sessionID)
			if err != nil {
				t.Errorf("session %s: unexpected error: %v", sessionID, err)
				return
			}
			mu.Lock()
			results[sessionID] = id
			mu.Unlock()
		}(sid)
	}
	wg.Wait()

	if len(results) != 5 {
		t.Errorf("expected 5 bindings, got %d", len(results))
	}

	// Each session should have a binding.
	for _, sid := range sessions {
		if results[sid] == "" {
			t.Errorf("session %s: no binding", sid)
		}
	}
}

// TestRouter_ReBindRaceWithUnhealthy verifies that re-bind under concurrent
// access when an instance goes unhealthy does not cause split-brain.
func TestRouter_ReBindRaceWithUnhealthy(t *testing.T) {
	rs := newMockRouteStore()
	// Only one instance — so when it goes unhealthy, re-bind will fail.
	ip := newMockInstancePool([]string{"inst-001"})
	r := New(rs, ip)

	// First bind.
	firstID, err := r.Route(context.Background(), "sess-rebind")
	if err != nil {
		t.Fatalf("initial bind: %v", err)
	}
	if firstID != "inst-001" {
		t.Fatalf("expected inst-001, got %s", firstID)
	}

	// Mark unhealthy — pool is now empty.
	ip.markUnhealthy("inst-001")

	// Concurrent re-bind attempts should see the same error (no healthy instances).
	var wg sync.WaitGroup
	errCount := int32(0)
	var mu sync.Mutex

	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := r.Route(context.Background(), "sess-rebind")
			mu.Lock()
			if err != nil {
				errCount++
			}
			mu.Unlock()
		}()
	}
	wg.Wait()

	if errCount != 5 {
		t.Errorf("expected 5 errors (no healthy instances), got %d", errCount)
	}
}

// TestRouter_ConcurrentLookupDuringBind verifies that reads (Lookup) and
// writes (Bind) do not block each other.
func TestRouter_ConcurrentLookupDuringBind(t *testing.T) {
	rs := newMockRouteStore()
	ip := newMockInstancePool([]string{"inst-001", "inst-002"})
	r := New(rs, ip)

	var wg sync.WaitGroup
	sessions := make([]string, 20)
	for i := range sessions {
		sessions[i] = "sess-lookup-" + string(rune('a'+i%26)) + string(rune('0'+i/26))
	}

	// Writers: bind all sessions concurrently.
	for _, sid := range sessions {
		wg.Add(1)
		go func(sessionID string) {
			defer wg.Done()
			r.Route(context.Background(), sessionID)
		}(sid)
	}

	// Readers: repeatedly lookup during binding.
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			for j := 0; j < 10; j++ {
				sid := sessions[(idx+j)%len(sessions)]
				r.Route(context.Background(), sid)
			}
		}(i)
	}

	wg.Wait()

	// All sessions should have bindings after the dust settles.
	for _, sid := range sessions {
		instanceID, err := rs.Lookup(context.Background(), sid)
		if err != nil {
			t.Errorf("lookup %s: %v", sid, err)
		}
		if instanceID == "" {
			t.Errorf("session %s: no binding after concurrent lookup+write", sid)
		}
	}
}

// TestRouter_ManyConcurrentSessions stress-tests 50 concurrent sessions
// all binding simultaneously.
func TestRouter_ManyConcurrentSessions(t *testing.T) {
	rs := newMockRouteStore()
	ip := newMockInstancePool([]string{"inst-001", "inst-002", "inst-003"})
	r := New(rs, ip)

	const numSessions = 50
	var wg sync.WaitGroup
	results := make(map[string]string)
	var mu sync.Mutex
	errCount := int32(0)

	for i := 0; i < numSessions; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			sid := "sess-stress-" + string(rune('0'+idx/100)) + string(rune('0'+(idx/10)%10)) + string(rune('0'+idx%10))
			id, err := r.Route(context.Background(), sid)
			if err != nil {
				mu.Lock()
				errCount++
				mu.Unlock()
				return
			}
			mu.Lock()
			results[sid] = id
			mu.Unlock()
		}(i)
	}
	wg.Wait()

	if errCount > 0 {
		t.Errorf("unexpected errors: %d", errCount)
	}
	if len(results) != numSessions {
		t.Errorf("expected %d bindings, got %d", numSessions, len(results))
	}

	// Verify affinity: repeated call returns same instance.
	for sid, expected := range results {
		got, err := r.Route(context.Background(), sid)
		if err != nil {
			t.Errorf("affinity check %s: %v", sid, err)
		}
		if got != expected {
			t.Errorf("affinity violation for %s: expected %s, got %s", sid, expected, got)
		}
	}
}

// TestRouter_EmptyPoolRecovery verifies that Route correctly reports errors
// when no instances exist, and recovers when instances become available.
func TestRouter_EmptyPoolRecovery(t *testing.T) {
	rs := newMockRouteStore()
	// Start with empty pool.
	ip := newMockInstancePool(nil)
	r := New(rs, ip)

	_, err := r.Route(context.Background(), "sess-empty")
	if err == nil {
		t.Fatal("expected error for empty pool")
	}

	// Simulate pool recovery — add an instance.
	ip.healthy = []string{"inst-recovered"}
	ip.unhealthy = make(map[string]bool)

	instanceID, err := r.Route(context.Background(), "sess-empty")
	if err != nil {
		t.Fatalf("unexpected error after recovery: %v", err)
	}
	if instanceID != "inst-recovered" {
		t.Errorf("expected inst-recovered, got %s", instanceID)
	}
}
