// Package storage defines persistence interfaces for the Gateway.
// All interfaces are designed following the Interface Segregation Principle:
// consumers depend only on the methods they need.
package storage

import (
	"context"
	"time"

	"gateway/internal/session"
)

// MessageStore persists and retrieves chat messages within sessions.
type MessageStore interface {
	// SaveMessage persists a new message and returns its ID.
	SaveMessage(ctx context.Context, msg *session.Message) (string, error)

	// GetHistory retrieves session history, truncated by token budget.
	// Messages are returned in chronological order (oldest first).
	// truncated is true when some messages were omitted to fit maxTokens.
	GetHistory(ctx context.Context, sessionID string, maxTokens int) (messages []session.Message, truncated bool, err error)
}

// SessionStore persists and retrieves sessions.
type SessionStore interface {
	// CreateSession creates a new session.
	CreateSession(ctx context.Context, s *session.Session) error

	// GetSession retrieves a session by ID.
	GetSession(ctx context.Context, sessionID string) (*session.Session, error)

	// ListSessions returns all sessions for a user, newest first.
	ListSessions(ctx context.Context, userID string) ([]session.Session, error)

	// DeleteSession removes a session and its associated bindings.
	DeleteSession(ctx context.Context, sessionID string) error
}

// RouteStore manages session-to-instance bindings.
// First-writer-wins semantics: only the first Bind() call for a session succeeds.
type RouteStore interface {
	// Bind atomically binds a session to an instance.
	// Uses PG INSERT ... ON CONFLICT DO NOTHING + Redis SETNX.
	// Returns true if the bind succeeded (first writer), false if already bound.
	Bind(ctx context.Context, sessionID, instanceID string) (bool, error)

	// Lookup returns the instance ID bound to a session, or "" if unbound.
	Lookup(ctx context.Context, sessionID string) (string, error)

	// Unbind removes the binding for a session.
	Unbind(ctx context.Context, sessionID string) error

	// ListBindings returns all current bindings (for debug/observation).
	ListBindings(ctx context.Context) (map[string]string, error)
}

// InstancePool manages the pool of available OpenClaw instances.
// Separate from RouteStore to keep concerns isolated:
// RouteStore = "which session goes where", InstancePool = "what's available".
type InstancePool interface {
	// ListHealthy returns all currently healthy instance IDs.
	ListHealthy(ctx context.Context) ([]string, error)

	// IsHealthy checks if a specific instance is healthy.
	IsHealthy(ctx context.Context, instanceID string) bool
}

// HealthChecker abstracts health status of downstream dependencies.
type HealthChecker interface {
	// Ping checks connectivity to a dependency.
	Ping(ctx context.Context) error
}

// Config holds storage-level configuration.
type StorageConfig struct {
	RouteBindingCacheTTL time.Duration
	MaxTokensPerSession  int
}
