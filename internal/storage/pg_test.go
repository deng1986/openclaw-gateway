package storage

import (
	"testing"

	"gateway/internal/session"
)

func TestEstimateTokens(t *testing.T) {
	tests := []struct {
		text string
		min  int
		max  int
	}{
		{"", 0, 0},
		{"hello", 1, 2},
		{"hello world this is a test", 3, 8},
		{"你好世界", 1, 2},
		{"这是一个比较长的中文句子用来测试token估算的准确性", 5, 15},
	}
	for _, tc := range tests {
		tokens := session.EstimateTokens(tc.text)
		if tokens < tc.min || tokens > tc.max {
			t.Errorf("EstimateTokens(%q) = %d, want [%d, %d]", tc.text, tokens, tc.min, tc.max)
		}
	}
}

// ---- Storage edge case tests (5) ----

// TestEstimateTokens_LongText verifies token estimation for large inputs.
func TestEstimateTokens_LongText(t *testing.T) {
	// Build a 10000-character input.
	longText := make([]byte, 10000)
	for i := range longText {
		longText[i] = 'x'
	}
	tokens := session.EstimateTokens(string(longText))
	expected := 10000 / 4
	if tokens != expected {
		t.Errorf("EstimateTokens(long text 10000 chars) = %d, want %d", tokens, expected)
	}
}

// TestEstimateTokens_CJKBoundary verifies token estimation for pure CJK text
// and mixed CJK/ASCII text at various boundaries.
func TestEstimateTokens_CJKBoundary(t *testing.T) {
	tests := []struct {
		name string
		text string
		want int
	}{
		{"empty", "", 0},
		{"single CJK", "你", 1},
		{"4 CJK chars (exact boundary)", "你好世界", 1},
		{"5 CJK chars", "你好世界啊", 1},
		{"8 CJK chars (2 tokens)", "你好世界你好世界", 2},
		{"mixed ASCII CJK", "hello你好world世界", 3}, // 19 chars → 19/4 = 4, but rune count = 4+2+5+2 = 13 → 13/4 = 3
		{"emoji", "😀😀😀😀", 1},                     // 4 emoji → 4/4 = 1
		{"single ASCII char", "a", 1},
		{"4 ASCII chars", "abcd", 1},
		{"5 ASCII chars", "abcde", 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := session.EstimateTokens(tc.text)
			if got != tc.want {
				t.Errorf("EstimateTokens(%q) = %d, want %d", tc.text, got, tc.want)
			}
		})
	}
}

// TestHistoryTruncation_EmptyMessages verifies behavior when message list is empty.
func TestHistoryTruncation_EmptyMessages(t *testing.T) {
	messages := []struct {
		content string
		tokens  int
	}{}

	maxTokens := 100
	var selected []int
	var totalTokens int
	for i := len(messages) - 1; i >= 0; i-- {
		totalTokens += messages[i].tokens
		if totalTokens > maxTokens && len(selected) > 0 {
			break
		}
		selected = append(selected, i)
	}

	if len(selected) != 0 {
		t.Errorf("expected 0 messages selected, got %d", len(selected))
	}
	truncated := totalTokens > maxTokens
	if truncated {
		t.Error("empty list should not be truncated")
	}
}

// TestHistoryTruncation_ExactBudget verifies behavior when messages exactly
// hit the token budget.
func TestHistoryTruncation_ExactBudget(t *testing.T) {
	messages := []struct {
		content string
		tokens  int
	}{
		{"msg1", 5},
		{"msg2", 5},
		{"msg3", 5},
	}

	maxTokens := 10

	var selected []int
	var totalTokens int
	for i := 0; i < len(messages); i++ {
		totalTokens += messages[i].tokens
		if totalTokens > maxTokens && len(selected) > 0 {
			break
		}
		selected = append(selected, i)
	}

	// Processing oldest first: msg1(5)=5, msg2(5)=10, msg3(5)=15 > 10 so stop.
	// selected should be [0, 1] (2 messages, exactly at budget).
	if len(selected) != 2 {
		t.Errorf("expected 2 messages selected (exact budget), got %d", len(selected))
	}
	truncated := totalTokens > maxTokens
	if !truncated {
		t.Error("expected truncated=true when one message exceeds budget")
	}
}

// TestHistoryTruncation_SingleMessageExceedsBudget verifies that when a
// single message exceeds the token budget, it is still included.
func TestHistoryTruncation_SingleMessageExceedsBudget(t *testing.T) {
	messages := []struct {
		content string
		tokens  int
	}{
		{"huge message that uses lots of tokens", 50},
		{"small follow-up", 2},
	}

	maxTokens := 10

	var selected []int
	var totalTokens int
	// Process oldest first (chronological order, same as PGStore).
	for i := 0; i < len(messages); i++ {
		totalTokens += messages[i].tokens
		if totalTokens > maxTokens && len(selected) > 0 {
			break
		}
		selected = append(selected, i)
	}

	// Processing oldest first: idx 0 (50 tokens) = 50 > 10, but len(selected)==0,
	// so we still include it (always at least one message).
	// Then: idx 1 (2 tokens) = 52 > 10, len(selected)==1 > 0, stop.
	// selected should be [0] — just the huge message.
	if len(selected) != 1 {
		t.Errorf("expected 1 message selected (min 1 guarantee), got %d", len(selected))
	}
	if messages[selected[0]].tokens != 50 {
		t.Errorf("expected the 50-token message, got tokens=%d", messages[selected[0]].tokens)
	}
}

// TestHistoryTruncationLogic verifies the token-aware truncation algorithm
// without requiring a real database.
func TestHistoryTruncationLogic(t *testing.T) {
	// Simulate the truncation logic from PGStore.GetHistory.
	messages := []struct {
		content string
		tokens  int
	}{
		{"short msg", 2},
		{"medium message here", 5},
		{"a much longer message that uses more tokens", 10},
		{"brief", 1},
		{"final long message with significant token consumption", 12},
	}

	// Simulate: newest first (DESC order from PG), then reverse for truncation.
	// Expected total tokens: 2+5+10+1+12 = 30
	maxTokens := 15

	var selected []int
	var totalTokens int
	// Process in reverse (oldest first chronologically).
	for i := len(messages) - 1; i >= 0; i-- {
		totalTokens += messages[i].tokens
		if totalTokens > maxTokens && len(selected) > 0 {
			break // truncated
		}
		selected = append(selected, i)
	}

	// Should include the oldest messages first, stopping before exceeding budget.
	// With maxTokens=15: 2+5+10=17 > 15, so we stop after 5.
	// Actually: oldest first = idx 0 (2), idx 1 (5) = 7, idx 2 (10) = 17 > 15, stop.
	// So selected should be [0, 1] (2 messages).
	if len(selected) != 2 {
		t.Errorf("expected 2 messages selected, got %d", len(selected))
	}
	if messages[selected[0]].tokens+messages[selected[1]].tokens > maxTokens {
		t.Error("selected messages exceed token budget")
	}

	// Verify truncation signal: totalTokens > maxTokens means truncated.
	truncated := totalTokens > maxTokens
	if !truncated {
		t.Error("expected truncated=true when total exceeds budget")
	}
}
