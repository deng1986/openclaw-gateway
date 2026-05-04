package storage

import (
	"context"
	"fmt"
	"time"

	"github.com/go-redis/redis/v8"
)

// RedisStore provides Redis-backed route binding cache.
// Used as a fast read-through cache with PG as the source of truth.
type RedisStore struct {
	client *redis.Client
	ttl    time.Duration
}

// NewRedisStore creates a new RedisStore.
func NewRedisStore(client *redis.Client, ttl time.Duration) *RedisStore {
	if ttl <= 0 {
		ttl = 24 * time.Hour // default: session bindings persist for 24h
	}
	return &RedisStore{client: client, ttl: ttl}
}

// CacheRouteBinding caches a session→instance binding with SETNX (atomic).
// Uses configurable TTL so stale bindings expire naturally.
// Returns true if the key was set (first writer), false if already exists.
func (s *RedisStore) CacheRouteBinding(ctx context.Context, sessionID, instanceID string) (bool, error) {
	key := bindingKey(sessionID)
	ok, err := s.client.SetNX(ctx, key, instanceID, s.ttl).Result()
	if err != nil {
		return false, fmt.Errorf("redis: cache binding: %w", err)
	}
	return ok, nil
}

// LookupBinding retrieves a cached binding from Redis.
// Returns empty string if not found.
func (s *RedisStore) LookupBinding(ctx context.Context, sessionID string) (string, error) {
	key := bindingKey(sessionID)
	val, err := s.client.Get(ctx, key).Result()
	if err == redis.Nil {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("redis: lookup binding: %w", err)
	}
	return val, nil
}

// SetRouteBinding overwrites the cached binding (SET, not SETNX).
// Used during re-bind to eliminate the stale cache window @Wang identified.
// Unlike CacheRouteBinding (SETNX for first-writer-wins), this always overwrites.
func (s *RedisStore) SetRouteBinding(ctx context.Context, sessionID, instanceID string) error {
	key := bindingKey(sessionID)
	if err := s.client.Set(ctx, key, instanceID, s.ttl).Err(); err != nil {
		return fmt.Errorf("redis: set binding: %w", err)
	}
	return nil
}

// DeleteBinding removes a cached binding.
func (s *RedisStore) DeleteBinding(ctx context.Context, sessionID string) error {
	key := bindingKey(sessionID)
	if err := s.client.Del(ctx, key).Err(); err != nil {
		return fmt.Errorf("redis: delete binding: %w", err)
	}
	return nil
}

// Ping checks Redis connectivity for health probes.
func (s *RedisStore) Ping(ctx context.Context) error {
	return s.client.Ping(ctx).Err()
}

func bindingKey(sessionID string) string {
	return "route:" + sessionID
}
