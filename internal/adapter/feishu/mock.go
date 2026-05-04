package feishu

import (
	"context"
	"fmt"
	"strings"
)

// MockAdapter is a mock IMAdapter for local development and testing.
// Simulates Feishu webhook messages without requiring a real Feishu app.
type MockAdapter struct {
	GatewayAvailable bool
	SessionStore     map[string][]string // sessionID → messages (for test verification)
	receivedMessages []string
}

// NewMock creates a MockAdapter with Gateway enabled by default.
func NewMock() *MockAdapter {
	return &MockAdapter{
		GatewayAvailable: true,
		SessionStore:     make(map[string][]string),
		receivedMessages: make([]string, 0),
	}
}

// ParseMessage simulates parsing a feishu-style text command.
// Recognizes: /session new, /session switch <id>, /session list
// All other text is treated as a regular message.
func (m *MockAdapter) ParseMessage(ctx context.Context, raw []byte) (userID, sessionID, content string, err error) {
	text := strings.TrimSpace(string(raw))
	userID = "mock-user-001"

	// Command parsing
	if strings.HasPrefix(text, "/session new") {
		return userID, "", "__cmd_new_session__", nil
	}
	if strings.HasPrefix(text, "/session switch ") {
		sid := strings.TrimPrefix(text, "/session switch ")
		sid = strings.TrimSpace(sid)
		return userID, sid, "__cmd_switch_session__", nil
	}
	if strings.HasPrefix(text, "/session list") {
		return userID, "", "__cmd_list_sessions__", nil
	}

	m.receivedMessages = append(m.receivedMessages, text)
	return userID, "", text, nil
}

// SendMessage records the sent message for test verification.
func (m *MockAdapter) SendMessage(ctx context.Context, userID, content string) error {
	m.receivedMessages = append(m.receivedMessages, fmt.Sprintf("[to:%s] %s", userID, content))
	return nil
}

// IsGatewayAvailable returns the mock availability status.
func (m *MockAdapter) IsGatewayAvailable(ctx context.Context) bool {
	return m.GatewayAvailable
}

// ReceivedMessages returns all messages received by this mock.
func (m *MockAdapter) ReceivedMessages() []string {
	return m.receivedMessages
}
