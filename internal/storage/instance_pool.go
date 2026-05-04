package storage

import (
	"context"
	"sync"
)

// StaticInstancePool implements InstancePool with a static list of instances
// and passive health checking (Phase 1: no active heartbeats).
// Phase 2 will add active health probing.
type StaticInstancePool struct {
	instances []string
	unhealthy map[string]bool
	mu        sync.RWMutex
}

// NewStaticInstancePool creates a pool from a static list of instance IDs.
func NewStaticInstancePool(instances []string) *StaticInstancePool {
	return &StaticInstancePool{
		instances: instances,
		unhealthy: make(map[string]bool),
	}
}

// ListHealthy returns all instance IDs not currently marked unhealthy.
func (p *StaticInstancePool) ListHealthy(ctx context.Context) ([]string, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()

	var healthy []string
	for _, id := range p.instances {
		if !p.unhealthy[id] {
			healthy = append(healthy, id)
		}
	}
	return healthy, nil
}

// IsHealthy checks if a specific instance is currently healthy.
func (p *StaticInstancePool) IsHealthy(ctx context.Context, instanceID string) bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return !p.unhealthy[instanceID]
}

// MarkUnhealthy marks an instance as unhealthy (passive detection).
func (p *StaticInstancePool) MarkUnhealthy(instanceID string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.unhealthy[instanceID] = true
}

// MarkHealthy marks an instance as healthy again.
func (p *StaticInstancePool) MarkHealthy(instanceID string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.unhealthy, instanceID)
}
