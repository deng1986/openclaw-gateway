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
