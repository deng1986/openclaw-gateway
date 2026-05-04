// Package router implements session-to-instance routing.
// Session affinity: all messages for a session route to the same OpenClaw instance.
// First-writer-wins binding, passive health detection in Phase 1.
package router

import (
	"context"
	"fmt"
	"math/rand"

	"gateway/internal/storage"
)

// Router handles session→instance routing with affinity.
type Router struct {
	routeStore   storage.RouteStore
	instancePool storage.InstancePool
}

// New creates a new Router.
func New(rs storage.RouteStore, ip storage.InstancePool) *Router {
	return &Router{
		routeStore:   rs,
		instancePool: ip,
	}
}

// Route resolves a session ID to an instance ID.
// For an existing session: returns the bound instance.
// For a new session: picks a healthy instance and binds it atomically.
// Returns the instance ID or an error if no healthy instance is available.
func (r *Router) Route(ctx context.Context, sessionID string) (string, error) {
	// Check if already bound.
	instanceID, err := r.routeStore.Lookup(ctx, sessionID)
	if err != nil {
		return "", fmt.Errorf("router: lookup: %w", err)
	}
	if instanceID != "" {
		// Verify the bound instance is still healthy.
		if r.instancePool.IsHealthy(ctx, instanceID) {
			return instanceID, nil
		}
		// Instance is unhealthy — trigger re-bind below.
	}

	// New session or re-bind: pick a healthy instance.
	healthy, err := r.instancePool.ListHealthy(ctx)
	if err != nil {
		return "", fmt.Errorf("router: list healthy: %w", err)
	}
	if len(healthy) == 0 {
		return "", fmt.Errorf("router: no healthy instances available")
	}

	// Phase 1: random selection (simpler than least-connections, sufficient for 100 instances).
	picked := healthy[rand.Intn(len(healthy))]

	// Atomic bind — first writer wins.
	ok, err := r.routeStore.Bind(ctx, sessionID, picked)
	if err != nil {
		return "", fmt.Errorf("router: bind: %w", err)
	}
	if !ok {
		// Another request won the race — return the existing binding.
		return r.routeStore.Lookup(ctx, sessionID)
	}

	return picked, nil
}

// MarkUnhealthy records an instance as unhealthy (passive detection).
func (r *Router) MarkUnhealthy(instanceID string) {
	if p, ok := r.instancePool.(*storage.StaticInstancePool); ok {
		p.MarkUnhealthy(instanceID)
	}
}
