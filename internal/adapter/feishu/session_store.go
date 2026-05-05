// Package feishu — In-memory session store backed by OpenClaw's sessions.json.
//
// Phase 1: reads session metadata from `openclaw sessions --json` CLI.
// This is the richest available data source — sessions.json has no names/previews.
//
// Phase 2: switch to calling OpenClaw's sessions RPC API directly.
package feishu

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// ============================================================================
// In-memory session store
// ============================================================================

// MemSessionStore is a thread-safe in-memory implementation of SessionStore.
type MemSessionStore struct {
	mu        sync.RWMutex
	sessions  []SessionInfo
	activeKey string
}

// NewMemSessionStore creates a new in-memory session store.
// Sessions are loaded lazily on first List() call from OpenClaw CLI.
func NewMemSessionStore() *MemSessionStore {
	return &MemSessionStore{
		sessions:  nil,
		activeKey: "",
	}
}

// List returns all sessions from OpenClaw CLI.
// On first call, loads real data; caches in memory for subsequent calls.
func (s *MemSessionStore) List(ctx context.Context) ([]SessionInfo, error) {
	cmd := exec.Command("openclaw", "sessions", "--json")
	output, err := cmd.Output()
	if err != nil {
		// Fall back to cached sessions if CLI fails.
		s.mu.RLock()
		result := make([]SessionInfo, len(s.sessions))
		copy(result, s.sessions)
		s.mu.RUnlock()
		return result, nil
	}

	// openclaw sessions --json outputs:
	// {"sessions":[{"key":"main","updatedAt":1714910400000,"model":"qwen3.5-plus",...}]}
	var result struct {
		Sessions []struct {
			Key           string  `json:"key"`
			Model         string  `json:"model"`
			ModelProvider string  `json:"modelProvider"`
			UpdatedAt     float64 `json:"updatedAt"` // Unix ms, may be null/0
			TotalTokens   float64 `json:"totalTokens"`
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
	now := time.Now()
	for i, sess := range result.Sessions {
		// Sequential numbered label: "会话 #1", "会话 #2", ...
		label := fmt.Sprintf("会话 #%d", i+1)

		lastActive := ""
		shortTime := ""
		if sess.UpdatedAt > 0 {
			ms := int64(sess.UpdatedAt)
			t := time.Unix(ms/1000, (ms%1000)*int64(time.Millisecond))
			lastActive = formatRelativeTime(t, now)
			shortTime = t.Format("1/2 15:04")
		}
		if shortTime == "" {
			shortTime = "—"
		}

		// Preview: show model if available (for internal reference, not displayed by default).
		preview := ""
		if sess.Model != "" {
			preview = sess.Model
		}

		sessions = append(sessions, SessionInfo{
			Key:          sess.Key,
			Name:         fmt.Sprintf("%s · %s", label, shortTime),
			CreatedAt:    "",
			LastActive:   lastActive,
			MessageCount: 0,
			LastPreview:  preview,
		})
	}

	s.mu.Lock()
	s.sessions = sessions
	// Auto-set activeKey to first real session if current is stale.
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
		Key:          "sess_" + now.Format("20060102150405"),
		Name:         name,
		CreatedAt:    now.Format(time.RFC3339),
		LastActive:   "刚刚",
		MessageCount: 0,
		LastPreview:  "",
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
// Session key → human-readable label
// ============================================================================

// sessionLabel derives a human-readable display name from a session key.
// Handles common OpenClaw session key patterns.
func sessionLabel(key string) string {
	switch {
	case key == "main":
		return "默认会话"

	case strings.HasPrefix(key, "agent:"):
		// agent:<agentId>:<provider>:<rest...>
		parts := strings.SplitN(key, ":", 4)
		agentID := ""
		provider := ""
		if len(parts) >= 2 {
			agentID = parts[1]
		}
		if len(parts) >= 3 {
			provider = parts[2]
		}
		if agentID != "" && provider != "" {
			return fmt.Sprintf("%s (%s)", agentID, provider)
		}
		if agentID != "" {
			return agentID
		}
		return key

	case strings.HasPrefix(key, "dm:"):
		// dm:<peerId>
		parts := strings.SplitN(key, ":", 2)
		if len(parts) >= 2 && parts[1] != "" {
			return "💬 " + parts[1]
		}
		return key

	case strings.HasPrefix(key, "subagent:"):
		parts := strings.SplitN(key, ":", 2)
		label := "subagent"
		if len(parts) >= 2 && parts[1] != "" {
			label = parts[1]
		}
		return "🔧 " + label

	case strings.Contains(key, "#"):
		// Channel-style: slock:#general
		parts := strings.SplitN(key, "#", 2)
		if len(parts) >= 2 {
			return "#" + parts[1]
		}
		return key

	default:
		// Generic: use last meaningful segment
		if strings.Contains(key, ":") {
			parts := strings.Split(key, ":")
			// Try the last segment that isn't a UUID
			for i := len(parts) - 1; i >= 0; i-- {
				seg := parts[i]
				if !looksLikeUUID(seg) && seg != "" {
					return seg
				}
			}
		}
		return key
	}
}

// looksLikeUUID checks if a string looks like a UUID (8-4-4-4-12 hex).
func looksLikeUUID(s string) bool {
	return len(s) >= 32 && len(s) <= 36 &&
		strings.Count(s, "-") >= 3 &&
		len(s) > 20
}

// formatRelativeTime formats a timestamp as a human-readable relative time.
func formatRelativeTime(t, now time.Time) string {
	diff := now.Sub(t)
	switch {
	case diff < time.Minute:
		return "刚刚"
	case diff < time.Hour:
		return fmt.Sprintf("%d 分钟前", int(diff.Minutes()))
	case diff < 24*time.Hour:
		return fmt.Sprintf("%d 小时前", int(diff.Hours()))
	case diff < 48*time.Hour:
		return "昨天"
	case diff < 7*24*time.Hour:
		return fmt.Sprintf("%d 天前", int(diff.Hours()/24))
	default:
		return t.Format("1/2")
	}
}

// ============================================================================
// Compile-time interface check
// ============================================================================

var _ SessionStore = (*MemSessionStore)(nil)
