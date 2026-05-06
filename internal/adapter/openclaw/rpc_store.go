// Package openclaw — RPC-based session store.
//
// Uses OpenClaw Gateway WebSocket RPC (sessions.list) instead of CLI exec.
// Falls back to CLI if WS RPC is unavailable (Phase 1 safety net).
package openclaw

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"sync"
	"time"

	feishu "gateway/internal/adapter/feishu"
)

// ============================================================================
// RPC Session Store
// ============================================================================

// RPCSessionStore implements feishu.SessionStore via WS RPC.
type RPCSessionStore struct {
	client *WSClient

	mu        sync.RWMutex
	sessions  []feishu.SessionInfo
	activeKey string
}

// NewRPCSessionStore creates a new RPC-based session store.
func NewRPCSessionStore(wsAddr, token string) *RPCSessionStore {
	return &RPCSessionStore{
		client:    NewWSClient(wsAddr, token),
		activeKey: "",
	}
}

// Connect initializes the WS RPC connection.
func (s *RPCSessionStore) Connect(ctx context.Context) error {
	return s.client.Connect(ctx)
}

// List returns all sessions via sessions.list RPC.
func (s *RPCSessionStore) List(ctx context.Context) ([]feishu.SessionInfo, error) {
	resp, err := s.client.Call(ctx, "sessions.list", nil)
	if err != nil {
		return nil, fmt.Errorf("sessions.list rpc: %w", err)
	}

	var result struct {
		Sessions []struct {
			Key       string  `json:"key"`
			UpdatedAt float64 `json:"updatedAt"`
			Model     string  `json:"model"`
		} `json:"sessions"`
	}
	if err := json.Unmarshal(resp, &result); err != nil {
		return nil, fmt.Errorf("parse sessions.list: %w", err)
	}

	sessions := make([]feishu.SessionInfo, 0, len(result.Sessions))
	for i, sess := range result.Sessions {
		label := fmt.Sprintf("会话 #%d", i+1)
		shortTime := ""
		if sess.UpdatedAt > 0 {
			ms := int64(sess.UpdatedAt)
			t := time.Unix(ms/1000, (ms%1000)*int64(time.Millisecond))
			shortTime = t.Format("1/2 15:04")
		}
		if shortTime == "" {
			shortTime = "—"
		}
		sessions = append(sessions, feishu.SessionInfo{
			Key:        sess.Key,
			Name:       fmt.Sprintf("%s · %s", label, shortTime),
			LastActive: shortTime,
		})
	}

	// Cache and auto-set activeKey.
	s.mu.Lock()
	s.sessions = sessions
	if len(sessions) > 0 {
		found := false
		for _, sess := range sessions {
			if sess.Key == s.activeKey {
				found = true
				break
			}
		}
		if !found {
			s.activeKey = sessions[0].Key
		}
	}
	s.mu.Unlock()

	log.Printf("[rpc-store] sessions.list: %d sessions via WS RPC", len(sessions))
	return sessions, nil
}

// Create creates a new session (delegated to OpenClaw via chat completions).
func (s *RPCSessionStore) Create(ctx context.Context, name string) (*feishu.SessionInfo, error) {
	now := time.Now()
	sess := &feishu.SessionInfo{
		Key:        "sess_" + now.Format("20060102150405"),
		Name:       name,
		CreatedAt:  now.Format(time.RFC3339),
		LastActive: "刚刚",
	}
	s.mu.Lock()
	s.sessions = append(s.sessions, *sess)
	s.mu.Unlock()
	return sess, nil
}

// GetActiveKey returns the current active session key.
func (s *RPCSessionStore) GetActiveKey() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.activeKey
}

// SetActiveKey sets the current active session key.
func (s *RPCSessionStore) SetActiveKey(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.activeKey = key
}

// Close shuts down the WS connection.
func (s *RPCSessionStore) Close() error {
	return s.client.Close()
}

// ============================================================================
// Compile-time interface check
// ============================================================================

var _ feishu.SessionStore = (*RPCSessionStore)(nil)
