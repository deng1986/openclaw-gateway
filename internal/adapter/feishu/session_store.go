// Package feishu — In-memory session store backed by OpenClaw's sessions.json.
//
// Phase 1: reads session metadata from `openclaw sessions --json` CLI
// and first user messages from JSONL transcript files for preview text.
//
// Phase 2: switch to calling OpenClaw's sessions RPC API directly.
package feishu

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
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
		s.mu.RLock()
		result := make([]SessionInfo, len(s.sessions))
		copy(result, s.sessions)
		s.mu.RUnlock()
		return result, nil
	}

	// openclaw sessions --json outputs:
	// {"sessions":[{"key":"main","sessionId":"abc123","updatedAt":1714910400000,"model":"qwen3.5-plus",...}]}
	var result struct {
		Sessions []struct {
			Key           string  `json:"key"`
			SessionId     string  `json:"sessionId"`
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

	// Resolve sessions directory for transcript file access.
	sessionsDir := resolveSessionsDir()

	// Sort by updatedAt descending (newest first).
	sort.Slice(result.Sessions, func(i, j int) bool {
		return result.Sessions[i].UpdatedAt > result.Sessions[j].UpdatedAt
	})

	sessions := make([]SessionInfo, 0, len(result.Sessions))
	now := time.Now()
	for i, sess := range result.Sessions {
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

		// Preview: read first user message from JSONL transcript.
		preview := ""
		preview = readSessionPreview(filepath.Join(sessionsDir, sess.SessionId+".jsonl"))

		transcriptPath := filepath.Join(sessionsDir, sess.SessionId+".jsonl")
		sessions = append(sessions, SessionInfo{
			Key:            sess.Key,
			Name:           fmt.Sprintf("%s · %s", label, shortTime),
			CreatedAt:      "",
			LastActive:     lastActive,
			MessageCount:   0,
			LastPreview:    preview,
			TranscriptPath: transcriptPath,
		})
	}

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
// Transcript preview — reads first user message from JSONL
// ============================================================================

// resolveSessionsDir returns the OpenClaw sessions directory path.
func resolveSessionsDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".openclaw", "agents", "main", "sessions")
}

// readSessionPreview reads the first user message from a session JSONL transcript.
// transcriptPath is the full path to the .jsonl file (from sessions.json sessionFile field).
// Returns the first 60 chars of the message text, or "" if unavailable.
func readSessionPreview(transcriptPath string) string {
	path := transcriptPath
	if path == "" {
		return ""
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	// Increase buffer for potentially long lines.
	scanner.Buffer(make([]byte, 0, 64*1024), 2*1024*1024)

	var best string
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}

		// Parse the JSON line.
		var entry struct {
			Type    string `json:"type"`
			Message struct {
				Role    string `json:"role"`
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		}
		if err := json.Unmarshal(line, &entry); err != nil {
			continue
		}

		// Skip session header line.
		if entry.Type == "session" {
			continue
		}

		// Only interested in user messages.
		if entry.Message.Role != "user" {
			continue
		}

		// Extract text from content (handles both string and array formats).
		text := extractMessageText(entry.Message.Content)
		if text == "" {
			continue
		}

		// Track the longest user message as preview (most informative).
		// No length threshold — even short messages can be meaningful.
		if len([]rune(text)) > len([]rune(best)) {
			best = text
		}
	}

	if best != "" {
		return truncateText(best, 60)
	}
	return ""
}

// extractMessageText extracts human-readable text from OpenClaw message content.
// Content can be a plain string or an array of content blocks like:
// [{"type":"text","text":"hello"},{"type":"tool_use",...}]
func extractMessageText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}

	// Try plain string first.
	var textStr string
	if err := json.Unmarshal(raw, &textStr); err == nil && textStr != "" {
		return textStr
	}

	// Try content block array.
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &blocks); err == nil {
		for _, b := range blocks {
			if b.Type == "text" && b.Text != "" {
				return b.Text
			}
		}
	}

	return ""
}

// ReadSessionPreviewWithKeyword reads the session transcript and returns a preview
// that prioritizes messages containing the keyword. Falls back to the longest message
// if no keyword match is found. Returns truncated text (max 60 chars) or "".
func ReadSessionPreviewWithKeyword(transcriptPath, keyword string) string {
	if transcriptPath == "" {
		return ""
	}
	f, err := os.Open(transcriptPath)
	if err != nil {
		return ""
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 2*1024*1024)

	var bestMatch string    // longest message containing keyword
	var bestOverall string  // longest message overall
	keywordLower := strings.ToLower(keyword)

	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}

		var entry struct {
			Type    string `json:"type"`
			Message struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		}
		if err := json.Unmarshal(line, &entry); err != nil {
			continue
		}
		if entry.Type == "session" || entry.Message.Role != "user" {
			continue
		}

		text := extractMessageText(entry.Message.Content)
		if text == "" {
			continue
		}

		// Track longest overall for fallback.
		if len([]rune(text)) > len([]rune(bestOverall)) {
			bestOverall = text
		}

		// Track longest keyword-containing message.
		if strings.Contains(strings.ToLower(text), keywordLower) {
			if len([]rune(text)) > len([]rune(bestMatch)) {
				bestMatch = text
			}
		}
	}

	if bestMatch != "" {
		return truncateText(bestMatch, 60)
	}
	if bestOverall != "" {
		return truncateText(bestOverall, 60)
	}
	return ""
}
func truncateText(s string, maxLen int) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\n", " "))
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	return string(runes[:maxLen]) + "…"
}

// ============================================================================
// Session key → human-readable label
// ============================================================================

func sessionLabel(key string) string {
	switch {
	case key == "main":
		return "默认会话"

	case strings.HasPrefix(key, "agent:"):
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
		parts := strings.SplitN(key, "#", 2)
		if len(parts) >= 2 {
			return "#" + parts[1]
		}
		return key

	default:
		if strings.Contains(key, ":") {
			parts := strings.Split(key, ":")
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

func looksLikeUUID(s string) bool {
	return len(s) >= 32 && len(s) <= 36 &&
		strings.Count(s, "-") >= 3 &&
		len(s) > 20
}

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
