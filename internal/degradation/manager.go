// Package degradation implements the Gateway degradation state machine.
//
// Levels (L0 = best, L3 = worst):
//
//	L0 — Full: PG + Redis + OpenClaw all healthy
//	L1 — Redis down: route bindings query PG directly, no cache
//	L2 — PG down: no history injection, messages pass through only
//	L3 — Gateway down: Feishu adapter detects /readyz failure, direct-to-OpenClaw
//
// Transitions are driven by /readyz health check results.
// Recovery can skip levels: if both PG and Redis come back, L2→L0 directly.
package degradation

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"sync"
	"sync/atomic"
)

// Level represents the current degradation level.
type Level int32

const (
	LevelFull       Level = 0 // L0: all systems healthy
	LevelRedisDown  Level = 1 // L1: Redis unavailable
	LevelPGDown     Level = 2 // L2: PostgreSQL unavailable
	LevelGatewayDown Level = 3 // L3: Gateway unavailable → direct OpenClaw
)

// String returns the human-readable level name.
func (l Level) String() string {
	switch l {
	case LevelFull:
		return "L0-full"
	case LevelRedisDown:
		return "L1-redis-down"
	case LevelPGDown:
		return "L2-pg-down"
	case LevelGatewayDown:
		return "L3-gateway-down"
	default:
		return fmt.Sprintf("unknown(%d)", l)
	}
}

// Behavior describes what a component should do at a given level.
type Behavior int

const (
	BehaviorNormal  Behavior = iota // operate normally
	BehaviorDegraded                // operate with reduced capability
	BehaviorDisabled                // feature disabled
)

// Manager tracks the current degradation level and applies behavior rules.
// Safe for concurrent use.
type Manager struct {
	mu    sync.RWMutex
	level int32 // atomic access via sync/atomic

	// Component health status (set by /readyz checks)
	pgHealthy       int32 // atomic: 1=ok, 0=down
	redisHealthy    int32
	openclawHealthy int32
}

// NewManager creates a degradation manager at L0 (full).
func NewManager() *Manager {
	m := &Manager{}
	atomic.StoreInt32(&m.level, int32(LevelFull))
	atomic.StoreInt32(&m.pgHealthy, 1)
	atomic.StoreInt32(&m.redisHealthy, 1)
	atomic.StoreInt32(&m.openclawHealthy, 1)
	return m
}

// Level returns the current degradation level.
func (m *Manager) Level() Level {
	return Level(atomic.LoadInt32(&m.level))
}

func (m *Manager) pgOK() bool    { return atomic.LoadInt32(&m.pgHealthy) == 1 }
func (m *Manager) redisOK() bool { return atomic.LoadInt32(&m.redisHealthy) == 1 }
func (m *Manager) openclawOK() bool { return atomic.LoadInt32(&m.openclawHealthy) == 1 }

// UpdateHealth records component health status and recalculates level.
// Called by /readyz health checks.
func (m *Manager) UpdateHealth(pgOK, redisOK, openclawOK bool) Level {
	oldLevel := m.Level()

	val := func(b bool) int32 { if b { return 1 }; return 0 }
	atomic.StoreInt32(&m.pgHealthy, val(pgOK))
	atomic.StoreInt32(&m.redisHealthy, val(redisOK))
	atomic.StoreInt32(&m.openclawHealthy, val(openclawOK))

	newLevel := m.calculateLevel()
	atomic.StoreInt32(&m.level, int32(newLevel))

	if oldLevel != newLevel {
		log.Printf("degradation transition: %s → %s (pg=%v redis=%v openclaw=%v)",
			oldLevel.String(), newLevel.String(), pgOK, redisOK, openclawOK)
	}
	return newLevel
}

// calculateLevel determines the degradation level from storage health only.
// Priority: PG failure > Redis failure > all healthy.
// OpenClaw instance health does NOT affect Gateway degradation level —
// it only affects message forwarding error handling. L3 (GatewayDown) is
// triggered externally when the Feishu adapter can't reach Gateway's /readyz.
func (m *Manager) calculateLevel() Level {
	if atomic.LoadInt32(&m.pgHealthy) != 1 {
		return LevelPGDown
	}
	if atomic.LoadInt32(&m.redisHealthy) != 1 {
		return LevelRedisDown
	}
	return LevelFull
}

// SessionBehavior returns the expected behavior for session operations at current level.
func (m *Manager) SessionBehavior() Behavior {
	switch m.Level() {
	case LevelFull, LevelRedisDown:
		return BehaviorNormal
	case LevelPGDown, LevelGatewayDown:
		return BehaviorDisabled
	default:
		return BehaviorDisabled
	}
}

// RouteBehavior returns the expected behavior for route lookups at current level.
func (m *Manager) RouteBehavior() Behavior {
	switch m.Level() {
	case LevelFull:
		return BehaviorNormal // Redis cache + PG source
	case LevelRedisDown:
		return BehaviorDegraded // PG direct only, no cache
	case LevelPGDown, LevelGatewayDown:
		return BehaviorDisabled
	default:
		return BehaviorDisabled
	}
}

// HistoryBehavior returns the expected behavior for history injection at current level.
func (m *Manager) HistoryBehavior() Behavior {
	switch m.Level() {
	case LevelFull, LevelRedisDown:
		return BehaviorNormal // PG still available
	case LevelPGDown:
		return BehaviorDegraded // pass through only, no history
	case LevelGatewayDown:
		return BehaviorDisabled
	default:
		return BehaviorDisabled
	}
}

// CardBehavior returns the expected behavior for Feishu card interactions.
func (m *Manager) CardBehavior() Behavior {
	switch m.Level() {
	case LevelFull, LevelRedisDown:
		return BehaviorNormal
	case LevelPGDown:
		return BehaviorDegraded // limited session list, no history in cards
	case LevelGatewayDown:
		return BehaviorDisabled // cards not sent, direct text mode
	default:
		return BehaviorDisabled
	}
}

// IsDegraded returns true if the Gateway is operating at reduced capacity (L1+).
func (m *Manager) IsDegraded() bool {
	return m.Level() > LevelFull
}

// IsCritical returns true if core data services are unavailable (L2+).
func (m *Manager) IsCritical() bool {
	return m.Level() >= LevelPGDown
}

// HealthSummary returns component health for metrics and /readyz.
func (m *Manager) HealthSummary() (pgOK, redisOK, openclawOK bool) {
	return atomic.LoadInt32(&m.pgHealthy) == 1,
		atomic.LoadInt32(&m.redisHealthy) == 1,
		atomic.LoadInt32(&m.openclawHealthy) == 1
}

// DegradationMiddleware is an HTTP middleware that injects the degradation
// level into the request context for downstream handlers.
func DegradationMiddleware(mgr *Manager) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := context.WithValue(r.Context(), ctxKey{}, mgr)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// FromContext extracts the degradation Manager from the request context.
func FromContext(ctx context.Context) *Manager {
	if mgr, ok := ctx.Value(ctxKey{}).(*Manager); ok {
		return mgr
	}
	return nil
}

type ctxKey struct{}
