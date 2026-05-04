// Package openclaw defines the OpenClaw client interface and provides
// a mock implementation for Phase 1 testing.
//
// Interface:
//
//	OpenClawClient.Forward(ctx, instanceURL, history, message) → response
//
// The mock implementation simulates an OpenClaw instance's response
// without requiring real OpenClaw infrastructure.
package openclaw

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"gateway/internal/session"
)

// OpenClawClient forwards messages to an OpenClaw instance and returns the response.
type OpenClawClient interface {
	// Forward sends a user message with history context to an OpenClaw instance.
	// instanceURL is the base URL of the target instance (e.g. "http://openclaw-1:8080").
	// history provides session context for the AI to understand previous conversation.
	// message is the current user message.
	//
	// Returns the AI's response content, or an error if forwarding fails.
	Forward(ctx context.Context, instanceURL string, history []session.Message, message string) (*Response, error)
}

// Response is the parsed reply from an OpenClaw instance.
type Response struct {
	Content    string    `json:"content"`
	TokenCount int       `json:"token_count"`
	InstanceID string    `json:"instance_id"`
	Time       time.Time `json:"time"`
}

// ============================================================================
// Mock implementation
// ============================================================================

// MockClient simulates an OpenClaw instance for Phase 1 testing.
// It records all forwarded messages and returns predictable responses.
type MockClient struct {
	mu            sync.Mutex
	messages      []ForwardedMessage // recorded history
	responseMode  string             // controls response behavior
	customContent string             // content for custom mode
	shouldError   error              // non-nil → Forward returns this error
}

// ForwardedMessage records a message that was forwarded via the mock.
type ForwardedMessage struct {
	InstanceURL string
	UserMessage string
	HistoryLen  int
	Time        time.Time
}

// NewMockClient creates a new MockClient in "echo" mode.
func NewMockClient() *MockClient {
	return &MockClient{
		responseMode: "echo",
	}
}

// SetResponseMode controls mock behavior:
//
//	"echo"  → returns "Echo: <user message>" (default)
//	"fixed" → returns customContent
//	"error" → returns shouldError
func (m *MockClient) SetResponseMode(mode, content string, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.responseMode = mode
	m.customContent = content
	m.shouldError = err
}

// Forward records the call and returns a simulated response.
func (m *MockClient) Forward(ctx context.Context, instanceURL string, history []session.Message, message string) (*Response, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	// Record the call.
	m.messages = append(m.messages, ForwardedMessage{
		InstanceURL: instanceURL,
		UserMessage: message,
		HistoryLen:  len(history),
		Time:        time.Now(),
	})

	// Check error mode.
	if m.shouldError != nil {
		return nil, m.shouldError
	}

	// Build response.
	var content string
	switch m.responseMode {
	case "fixed":
		content = m.customContent
	case "echo":
		fallthrough
	default:
		content = "Echo: " + message
	}

	return &Response{
		Content:    content,
		TokenCount: session.EstimateTokens(content),
		InstanceID: instanceURL,
		Time:       time.Now(),
	}, nil
}

// LastMessage returns the most recently forwarded message.
func (m *MockClient) LastMessage() *ForwardedMessage {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.messages) == 0 {
		return nil
	}
	last := m.messages[len(m.messages)-1]
	return &last
}

// MessageCount returns the number of forwarded messages.
func (m *MockClient) MessageCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.messages)
}

// Messages returns all recorded forwarded messages.
func (m *MockClient) Messages() []ForwardedMessage {
	m.mu.Lock()
	defer m.mu.Unlock()
	result := make([]ForwardedMessage, len(m.messages))
	copy(result, m.messages)
	return result
}

// ============================================================================
// JSON helpers
// ============================================================================

// MarshalResponse marshals a Response to JSON.
func MarshalResponse(r *Response) (json.RawMessage, error) {
	b, err := json.Marshal(r)
	if err != nil {
		return nil, fmt.Errorf("marshal response: %w", err)
	}
	return json.RawMessage(b), nil
}

// UnmarshalResponse parses a JSON response body.
func UnmarshalResponse(raw []byte) (*Response, error) {
	var r Response
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, fmt.Errorf("unmarshal response: %w", err)
	}
	return &r, nil
}
