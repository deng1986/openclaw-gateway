package storage

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v4"
	"github.com/jackc/pgx/v4/pgxpool"
)

// RouteStoreImpl implements RouteStore using PG as source-of-truth + Redis as cache.
// Bind is atomic via PG INSERT ... ON CONFLICT DO NOTHING with Redis SETNX.
type RouteStoreImpl struct {
	pg    *pgxpool.Pool
	redis *RedisStore
}

// NewRouteStore creates a combined PG+Redis route store.
func NewRouteStore(pg *pgxpool.Pool, redis *RedisStore) *RouteStoreImpl {
	return &RouteStoreImpl{pg: pg, redis: redis}
}

// Bind atomically binds a session to an instance.
// PG: INSERT ... ON CONFLICT DO UPDATE — first writer inserts, re-bind updates failover_seq.
// Redis: SET (overwrite) — always reflects current PG state, avoids stale cache on re-bind.
// See @Wang's re-bind staleness analysis: SETNX would reject re-bind updates, causing route loops.
func (s *RouteStoreImpl) Bind(ctx context.Context, sessionID, instanceID string) (bool, error) {
	tag, err := s.pg.Exec(ctx,
		`INSERT INTO route_bindings (session_id, instance_id, failover_seq)
		 VALUES ($1, $2, 0)
		 ON CONFLICT (session_id) DO UPDATE
		 SET instance_id = $2,
		     failover_seq = route_bindings.failover_seq + 1,
		     bound_at = NOW()`,
		sessionID, instanceID,
	)
	if err != nil {
		return false, fmt.Errorf("route_store: bind: %w", err)
	}

	// Always overwrite Redis cache (SET, not SETNX).
	// PG is the source of truth; Redis must mirror it regardless of first-writer semantics.
	if err := s.redis.SetRouteBinding(ctx, sessionID, instanceID); err != nil {
		// Redis failure is non-fatal — PG is source of truth.
	}

	return tag.RowsAffected() > 0, nil
}

// Lookup returns the instance ID bound to a session.
// Checks Redis cache first, falls back to PG on miss.
func (s *RouteStoreImpl) Lookup(ctx context.Context, sessionID string) (string, error) {
	// Check Redis cache first.
	instanceID, err := s.redis.LookupBinding(ctx, sessionID)
	if err != nil {
		// Redis error is non-fatal; fall through to PG.
	}
	if instanceID != "" {
		return instanceID, nil
	}

	// Cache miss — query PG.
	err = s.pg.QueryRow(ctx,
		`SELECT instance_id FROM route_bindings WHERE session_id = $1`,
		sessionID,
	).Scan(&instanceID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", nil // not bound
		}
		return "", fmt.Errorf("route_store: lookup: %w", err)
	}

	// Backfill Redis cache.
	if instanceID != "" {
		s.redis.CacheRouteBinding(ctx, sessionID, instanceID) // best-effort
	}

	return instanceID, nil
}

// Unbind removes the binding for a session from both PG and Redis.
func (s *RouteStoreImpl) Unbind(ctx context.Context, sessionID string) error {
	if _, err := s.pg.Exec(ctx,
		`DELETE FROM route_bindings WHERE session_id = $1`,
		sessionID,
	); err != nil {
		return fmt.Errorf("route_store: unbind pg: %w", err)
	}

	if err := s.redis.DeleteBinding(ctx, sessionID); err != nil {
		// Non-fatal: PG is source of truth.
	}

	return nil
}

// ListBindings returns all current route bindings (for /debug/route-table).
func (s *RouteStoreImpl) ListBindings(ctx context.Context) (map[string]string, error) {
	rows, err := s.pg.Query(ctx,
		`SELECT session_id, instance_id FROM route_bindings ORDER BY bound_at DESC`,
	)
	if err != nil {
		return nil, fmt.Errorf("route_store: list bindings: %w", err)
	}
	defer rows.Close()

	bindings := make(map[string]string)
	for rows.Next() {
		var sessionID, instanceID string
		if err := rows.Scan(&sessionID, &instanceID); err != nil {
			return nil, fmt.Errorf("route_store: scan binding: %w", err)
		}
		bindings[sessionID] = instanceID
	}
	return bindings, nil
}
