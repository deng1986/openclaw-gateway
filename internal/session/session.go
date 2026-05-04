// Package session defines core domain models for the Gateway.
package session

import "time"

// Session represents a user conversation session.
type Session struct {
	ID        string    `json:"id"`
	UserID    string    `json:"user_id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Message represents a single message within a session.
type Message struct {
	ID         string    `json:"id"`
	SessionID  string    `json:"session_id"`
	UserID     string    `json:"user_id"`
	Role       string    `json:"role"` // "user" or "assistant"
	Content    string    `json:"content"`
	TokenCount int       `json:"token_count"`
	CreatedAt  time.Time `json:"created_at"`
}

// EstimateTokens provides a rough token count (character count / 4).
// Phase 3 can replace this with a proper tokenizer.
func EstimateTokens(text string) int {
	if len(text) == 0 {
		return 0
	}
	// Rough estimate: ~4 characters per token for mixed Chinese/English text
	count := len([]rune(text)) / 4
	if count < 1 {
		return 1
	}
	return count
}
