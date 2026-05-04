// Package feishu implements the Feishu (Lark) IM adapter.
// It provides the IMAdapter interface and a mock implementation for testing.
package feishu

import (
	"context"
	"net/http"
	"os"
)

// IMAdapter is the interface that all IM platform adapters must implement.
// Future platforms (WeChat Work, DingTalk) implement this same interface.
type IMAdapter interface {
	// ParseMessage extracts a user message from a raw IM webhook payload.
	// Returns the user ID, optional session ID, and message content.
	ParseMessage(ctx context.Context, raw []byte) (userID, sessionID, content string, err error)

	// SendMessage sends a reply back to the IM platform.
	SendMessage(ctx context.Context, userID, content string) error

	// IsGatewayAvailable checks whether the Gateway /readyz endpoint is healthy.
	// Returns true if the Gateway is ready to handle requests with session capability.
	IsGatewayAvailable(ctx context.Context) bool
}

// FeishuAdapter implements IMAdapter for Feishu (Lark) platform.
// Phase 1: parses feishu command-style messages (/session new, /session switch <id>, /session list).
type FeishuAdapter struct {
	gatewayURL     string
	featureEnabled bool
	httpClient     *http.Client
}

// New creates a new FeishuAdapter.
func New(gatewayURL string) *FeishuAdapter {
	return &FeishuAdapter{
		gatewayURL:     gatewayURL,
		featureEnabled: os.Getenv("FEATURE_GATEWAY_ENABLED") != "false",
		httpClient:     &http.Client{},
	}
}

// ParseMessage parses a Feishu webhook payload.
// Extracts user_id, session_id (from command if present), and content.
// Phase 1: simple text-based parsing. Phase 2: can upgrade to structured Feishu card interactions.
func (a *FeishuAdapter) ParseMessage(ctx context.Context, raw []byte) (userID, sessionID, content string, err error) {
	// Phase 1: placeholder — real implementation parses Feishu webhook JSON.
	// Expected Feishu webhook format:
	// {
	//   "sender": {"id": "user_xxx"},
	//   "message": {"content": "{\"text\":\"hello\"}"}
	// }
	//
	// Commands are parsed from the text content:
	//   /session new         → create new session
	//   /session switch <id> → switch to session
	//   /session list        → list sessions
	_ = ctx
	_ = raw
	return "", "", "", nil
}

// SendMessage sends a reply via Feishu webhook reply API.
func (a *FeishuAdapter) SendMessage(ctx context.Context, userID, content string) error {
	_ = ctx
	_ = userID
	_ = content
	return nil
}

// IsGatewayAvailable checks Gateway /readyz endpoint.
// Returns true if the Gateway is healthy and FEATURE_GATEWAY_ENABLED is true.
// This implements the Zero Blast Radius design: Feishu defaults to direct OpenClaw,
// Gateway is an opt-in enhancement.
func (a *FeishuAdapter) IsGatewayAvailable(ctx context.Context) bool {
	if !a.featureEnabled {
		return false
	}
	// Phase 1: placeholder — real implementation does HTTP GET /readyz.
	_ = ctx
	return a.featureEnabled
}
