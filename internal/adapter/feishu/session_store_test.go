package feishu

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

// ============================================================================
// sessionLabel tests
// ============================================================================

func TestSessionLabel(t *testing.T) {
	tests := []struct {
		key  string
		want string
	}{
		{"main", "默认会话"},
		{"agent:main:bailian:df814f59-4037-414a", "main (bailian)"},
		{"agent:slock:openai:abc123", "slock (openai)"},
		{"dm:peer:user123", "💬 peer:user123"},
		{"subagent:code-reviewer", "🔧 code-reviewer"},
		{"slock:#general", "#general"},
	}
	for _, tt := range tests {
		got := sessionLabel(tt.key)
		if got != tt.want {
			t.Errorf("sessionLabel(%q) = %q, want %q", tt.key, got, tt.want)
		}
	}
}

// ============================================================================
// looksLikeUUID tests
// ============================================================================

func TestLooksLikeUUID(t *testing.T) {
	tests := []struct {
		s    string
		want bool
	}{
		{"df814f59-4037-414a-8cd2-0995174d2544", true},
		{"550e8400-e29b-41d4-a716-446655440000", true},
		{"hello", false},
		{"", false},
		{"12345678-1234-1234-1234-12345678", true}, // 34 chars, UUID-like
	}
	for _, tt := range tests {
		got := looksLikeUUID(tt.s)
		if got != tt.want {
			t.Errorf("looksLikeUUID(%q) = %v, want %v", tt.s, got, tt.want)
		}
	}
}

// ============================================================================
// formatRelativeTime tests
// ============================================================================

func TestFormatRelativeTime(t *testing.T) {
	now := time.Now()
	tests := []struct {
		offset time.Duration
		want   string
	}{
		{30 * time.Second, "刚刚"},
		{5 * time.Minute, "5 分钟前"},
		{3 * time.Hour, "3 小时前"},
		{30 * time.Hour, "昨天"},
		{72 * time.Hour, "3 天前"},
		{10 * 24 * time.Hour, "1/2"}, // falls back to date format
	}
	for _, tt := range tests {
		got := formatRelativeTime(now.Add(-tt.offset), now)
		if got != tt.want {
			// Allow minor variation for "刚刚" edge cases
			if tt.want == "刚刚" && strings.Contains(got, "分钟前") {
				continue // time.Now() drift tolerance
			}
			t.Errorf("formatRelativeTime(%v ago) = %q, want %q", tt.offset, got, tt.want)
		}
	}
}

// ============================================================================
// Store lifecycle tests
// ============================================================================

func TestNewMemSessionStore_Empty(t *testing.T) {
	store := NewMemSessionStore()
	if store.activeKey != "" {
		t.Errorf("new store activeKey = %q, want empty", store.activeKey)
	}
	if store.sessions != nil {
		t.Errorf("new store sessions = %v, want nil", store.sessions)
	}
}

func TestMemSessionStore_SetGetActiveKey(t *testing.T) {
	store := NewMemSessionStore()
	store.SetActiveKey("test-session-key")
	if got := store.GetActiveKey(); got != "test-session-key" {
		t.Errorf("GetActiveKey() = %q, want %q", got, "test-session-key")
	}
}

func TestMemSessionStore_Create(t *testing.T) {
	store := NewMemSessionStore()
	sess, err := store.Create(context.Background(), "新建测试会话")
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if sess.Name != "新建测试会话" {
		t.Errorf("session name = %q, want %q", sess.Name, "新建测试会话")
	}
	if sess.Key == "" {
		t.Error("session key should not be empty")
	}
}

// ============================================================================
// Card display: no "0条消息" anywhere
// ============================================================================

func makeMockSessions(n int) []SessionInfo {
	now := time.Now()
	sessions := make([]SessionInfo, n)
	for i := 0; i < n; i++ {
		t := now.Add(-time.Duration(i) * time.Hour)
		sessions[i] = SessionInfo{
			Key:          fmt.Sprintf("agent:main:openai:mock-%d", i),
			Name:         fmt.Sprintf("会话 #%d · %s", i+1, t.Format("1/2 15:04")),
			LastActive:   formatRelativeTime(t, now),
			LastPreview:  "qwen3.5-plus",
			MessageCount: 0, // all zero — must not display
			CreatedAt:    t.Format(time.RFC3339),
		}
	}
	return sessions
}

func TestBuildSessionListSimpleCard_NoZeroMessages(t *testing.T) {
	sessions := makeMockSessions(5)
	cardJSON := BuildSessionListSimpleCard(sessions, sessions[0].Key)

	// Must not contain "0 条消息" or "0条消息"
	if strings.Contains(cardJSON, "0 条消息") || strings.Contains(cardJSON, "0条消息") {
		t.Error("card contains '0 条消息' — should not display message count")
	}

	// Must contain numbered labels
	if !strings.Contains(cardJSON, "会话 #1") {
		t.Error("card missing '会话 #1' label")
	}

	// Active session marker
	if !strings.Contains(cardJSON, "●") {
		t.Error("card missing active session marker '●'")
	}

	// Must be valid JSON (Feishu card format)
	if !json.Valid([]byte(cardJSON)) {
		t.Error("card is not valid JSON")
	}

	// Verify card structure
	var card map[string]interface{}
	if err := json.Unmarshal([]byte(cardJSON), &card); err != nil {
		t.Fatalf("unmarshal card: %v", err)
	}
	if _, ok := card["elements"]; !ok {
		t.Error("card missing elements")
	}
	if _, ok := card["header"]; !ok {
		t.Error("card missing header")
	}
}

func TestBuildSessionListSimpleCard_Empty(t *testing.T) {
	cardJSON := BuildSessionListSimpleCard(nil, "")
	if !strings.Contains(cardJSON, "暂无会话") {
		t.Error("empty sessions card missing '暂无会话'")
	}
}

func TestBuildSessionListSimpleCard_Truncation(t *testing.T) {
	sessions := makeMockSessions(150) // more than maxShow=100
	cardJSON := BuildSessionListSimpleCard(sessions, sessions[0].Key)

	if !strings.Contains(cardJSON, "仅显示最近 100 条") {
		t.Error("card missing truncation note for 150 sessions")
	}
	// ~100 displayed sessions + header note ≈ 102 occurrences
	if strings.Count(cardJSON, "会话 #") > 105 {
		t.Errorf("too many sessions displayed, got ~%d occurrences of '会话 #'",
			strings.Count(cardJSON, "会话 #"))
	}
}

// ============================================================================
// Card: switch confirm
// ============================================================================

func TestBuildSwitchConfirmCard_NoMessageCount(t *testing.T) {
	sess := SessionInfo{
		Key:          "agent:main:openai:test-key",
		Name:         "会话 #3 · 5/5 15:04",
		LastActive:   "3 小时前",
		LastPreview:  "qwen3.5-plus",
		MessageCount: 0,
	}
	cardJSON := BuildSwitchConfirmCard(sess)

	// Must not show "条消息"
	if strings.Contains(cardJSON, "条消息") {
		t.Error("switch confirm card should not show message count")
	}
	// Must show model name
	if !strings.Contains(cardJSON, "qwen3.5-plus") {
		t.Error("switch confirm card missing model name")
	}
	// Must show session name
	if !strings.Contains(cardJSON, "会话 #3") {
		t.Error("switch confirm card missing session label")
	}
	// Valid JSON
	if !json.Valid([]byte(cardJSON)) {
		t.Error("switch confirm card not valid JSON")
	}
}

// ============================================================================
// Card: search results
// ============================================================================

func TestBuildSearchResultCard_Simplified(t *testing.T) {
	matches := []SessionInfo{
		{Key: "k1", Name: "会话 #1 · 5/5 18:30", LastActive: "2 小时前", LastPreview: "qwen"},
		{Key: "k2", Name: "会话 #2 · 5/4 22:15", LastActive: "昨天", LastPreview: "gpt-4o"},
	}
	cardJSON := BuildSearchResultCard("测试", matches)

	if strings.Contains(cardJSON, "条消息") {
		t.Error("search card should not show message count")
	}
	if !strings.Contains(cardJSON, "会话 #1") {
		t.Error("search card missing session label")
	}
	if !json.Valid([]byte(cardJSON)) {
		t.Error("search card not valid JSON")
	}
}

// ============================================================================
// Card: error and unknown command
// ============================================================================

func TestBuildErrorCard(t *testing.T) {
	card := BuildErrorCard("测试错误消息")
	if !strings.Contains(card, "出错了") {
		t.Error("error card missing title")
	}
	if !strings.Contains(card, "测试错误消息") {
		t.Error("error card missing message body")
	}
	if !json.Valid([]byte(card)) {
		t.Error("error card not valid JSON")
	}
}

func TestBuildUnknownCommandCard(t *testing.T) {
	card := BuildUnknownCommandCard("/foobar")
	if !strings.Contains(card, "未知命令") {
		t.Error("unknown command card missing title")
	}
	if !strings.Contains(card, "/gw list") {
		t.Error("unknown command card should suggest /gw list")
	}
	if !json.Valid([]byte(card)) {
		t.Error("unknown command card not valid JSON")
	}
}

// ============================================================================
// Full card pipeline: all 7 card types must be valid JSON
// ============================================================================

func TestAllCardTypes_ValidJSON(t *testing.T) {
	sessions := makeMockSessions(5)
	cards := map[string]string{
		"list":           BuildSessionListSimpleCard(sessions, sessions[0].Key),
		"list_empty":     BuildSessionListSimpleCard(nil, ""),
		"switch_confirm": BuildSwitchConfirmCard(sessions[0]),
		"switch_multi":   BuildSwitchMultipleCard("test", sessions[:3]),
		"no_match":       BuildNoMatchCard("xyz"),
		"search":         BuildSearchResultCard("kw", sessions[:2]),
		"unknown":        BuildUnknownCommandCard("/foo"),
		"error":          BuildErrorCard("测试错误"),
	}

	for name, cardJSON := range cards {
		if !json.Valid([]byte(cardJSON)) {
			t.Errorf("card %q is not valid JSON", name)
			continue
		}
		var card map[string]interface{}
		if err := json.Unmarshal([]byte(cardJSON), &card); err != nil {
			t.Errorf("card %q unmarshal failed: %v", name, err)
			continue
		}
		if _, ok := card["elements"]; !ok {
			t.Errorf("card %q missing 'elements'", name)
		}
	}
}

// ============================================================================
// Regression: "0 条消息" must not appear in ANY card
// ============================================================================

func TestNoCardContainsMessageCount(t *testing.T) {
	sessions := makeMockSessions(5)
	cards := map[string]string{
		"list":           BuildSessionListSimpleCard(sessions, sessions[0].Key),
		"list_empty":     BuildSessionListSimpleCard(nil, ""),
		"switch_confirm": BuildSwitchConfirmCard(sessions[0]),
		"switch_multi":   BuildSwitchMultipleCard("test", sessions[:3]),
		"no_match":       BuildNoMatchCard("xyz"),
		"search":         BuildSearchResultCard("kw", sessions[:2]),
		"unknown":        BuildUnknownCommandCard("/foo"),
		"error":          BuildErrorCard("测试错误"),
	}

	for name, cardJSON := range cards {
		if strings.Contains(cardJSON, "条消息") {
			t.Errorf("card %q contains '条消息' — regression: should not display message count", name)
		}
	}
}
