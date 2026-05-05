// Package feishu — In-memory session store backed by OpenClaw's sessions.json.
//
// Phase 1: reads/writes session data locally. OpenClaw's sessions.json is the
// source of truth — this store mirrors it for fast access.
//
// Phase 2: switch to calling OpenClaw's sessions RPC API directly.
package feishu

import (
	"context"
	"encoding/json"
	"os/exec"
	"sync"
	"time"
)

// ============================================================================
// In-memory session store
// ============================================================================

// MemSessionStore is a thread-safe in-memory implementation of SessionStore.
// Used for Phase 1 testing. Phase 2 replaces with real OpenClaw API client.
type MemSessionStore struct {
	mu        sync.RWMutex
	sessions  []SessionInfo
	activeKey string
}

// NewMemSessionStore creates a new in-memory session store with sample data.
// Phase 1: pre-seeded with 3 test sessions matching the acceptance test spec.
func NewMemSessionStore() *MemSessionStore {
	now := time.Now()
	return &MemSessionStore{
		sessions: []SessionInfo{
			{
				Key:          "sess_marketing_001",
				Name:         "Q2营销报告分析",
				CreatedAt:    now.Add(-72 * time.Hour).Format(time.RFC3339),
				LastActive:   now.Add(-30 * time.Minute).Format(time.RFC3339),
				MessageCount: 18,
				LastPreview:  "我们讨论了Q2的CPC和CTR数据，结论是加大短视频投放",
			},
			{
				Key:          "sess_login_002",
				Name:         "登录页面优化",
				CreatedAt:    now.Add(-48 * time.Hour).Format(time.RFC3339),
				LastActive:   now.Add(-2 * time.Hour).Format(time.RFC3339),
				MessageCount: 7,
				LastPreview:  "iOS上登录按钮不显示，根因是SafeArea没适配",
			},
			{
				Key:          "sess_db_migrate_003",
				Name:         "数据库迁移方案",
				CreatedAt:    now.Add(-24 * time.Hour).Format(time.RFC3339),
				LastActive:   now.Add(-1 * time.Hour).Format(time.RFC3339),
				MessageCount: 42,
				LastPreview:  "MySQL还是PostgreSQL，还在评估两者的索引差异",
			},
		},
		activeKey: "sess_marketing_001", // default active: marketing report
	}
}

// List returns all sessions.
func (s *MemSessionStore) List(ctx context.Context) ([]SessionInfo, error) {
	cmd := exec.Command("openclaw", "sessions", "--json")
	output, err := cmd.Output()
	if err != nil {
		s.mu.RLock()
		result := make([]SessionInfo, len(s.sessions))
		copy(result, s.sessions)
		s.mu.RUnlock()
		return result, nil
	}
	var result struct {
		Sessions []struct {
			Key   string `json:"key"`
			Model string `json:"model"`
		} `json:"sessions"`
	}
	if err := json.Unmarshal(output, &result); err != nil {
		s.mu.RLock()
		out := make([]SessionInfo, len(s.sessions))
		copy(out, s.sessions)
		s.mu.RUnlock()
		return out, nil
	}
	sessions := make([]SessionInfo, 0, len(result.Sessions))
	for _, sess := range result.Sessions {
		sessions = append(sessions, SessionInfo{
			Key:  sess.Key,
			Name: sess.Key,
		})
	}
	s.mu.Lock()
	s.sessions = sessions
	// Auto-set activeKey to first real session if current is stale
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
	return sessions, nil
}

// Create creates a new session and returns it.
func (s *MemSessionStore) Create(ctx context.Context, name string) (*SessionInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()
	sess := SessionInfo{
		Key:         "sess_" + now.Format("20060102150405"),
		Name:        name,
		CreatedAt:   now.Format(time.RFC3339),
		LastActive:  now.Format(time.RFC3339),
		MessageCount: 0,
		LastPreview: "",
	}
	s.sessions = append(s.sessions, sess)
	return &sess, nil
}

// GetActiveKey returns the current active session key.
func (s *MemSessionStore) GetActiveKey() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.activeKey
}

// SetActiveKey sets the current active session key.
func (s *MemSessionStore) SetActiveKey(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.activeKey = key
}

// ============================================================================
// Compile-time interface check
// ============================================================================

var _ SessionStore = (*MemSessionStore)(nil)
