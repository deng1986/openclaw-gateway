// Package openclaw — Forward client: sends messages to OpenClaw HTTP API.
//
// Uses OpenClaw's OpenAI-compatible HTTP API:
//
//	POST /v1/chat/completions
//	with x-openclaw-session-key header for session context
//
// This is the standard interface documented in OpenClaw's gateway docs.
// No plugin hooks needed — just HTTP.
package openclaw

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"time"
)

// ============================================================================
// Forward client
// ============================================================================

// ForwardClient sends messages to an OpenClaw instance via HTTP API.
type ForwardClient struct {
	baseURL    string
	authToken  string // Bearer token for OpenClaw gateway auth
	httpClient *http.Client
}

// NewForwardClient creates a new forward client.
// authToken is the OpenClaw gateway token (OPENCLAW_GATEWAY_TOKEN).
func NewForwardClient(baseURL, authToken string) *ForwardClient {
	return &ForwardClient{
		baseURL:   baseURL,
		authToken: authToken,
		httpClient: &http.Client{
			Timeout: 60 * time.Second, // AI inference can be slow
		},
	}
}

// ChatRequest is the OpenAI-compatible chat completion request.
type ChatRequest struct {
	Model    string        `json:"model"`
	Messages []ChatMessage `json:"messages"`
	Stream   bool          `json:"stream"`
}

// ChatMessage is a single message in the chat completion request.
type ChatMessage struct {
	Role    string `json:"role"`    // "user" or "assistant"
	Content string `json:"content"`
}

// ChatResponse is the OpenAI-compatible chat completion response.
type ChatResponse struct {
	Choices []struct {
		Message ChatMessage `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
		Code    string `json:"code"`
	} `json:"error,omitempty"`
}

// Forward sends a user message to OpenClaw with the given session key.
// sessionKey is passed via x-openclaw-session-key header.
// Returns the assistant's reply text.
func (c *ForwardClient) Forward(ctx context.Context, sessionKey, message string) (string, error) {
	reqBody := ChatRequest{
		Model: "openclaw:default",
		Messages: []ChatMessage{
			{Role: "user", Content: message},
		},
		Stream: false,
	}

	bodyBytes, err := json.Marshal(reqBody)
	if err != nil {
		return "", fmt.Errorf("marshal request: %w", err)
	}

	url := c.baseURL + "/v1/chat/completions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(bodyBytes))
	if err != nil {
		return "", fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-openclaw-session-key", sessionKey)
	if c.authToken != "" {
		req.Header.Set("Authorization", "Bearer "+c.authToken)
	}

	log.Printf("[openclaw-forward] POST %s session=%s len=%d", url, sessionKey, len(message))

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("http request: %w", err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("read response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("openclaw returned %d: %s", resp.StatusCode, string(respBytes))
	}

	var chatResp ChatResponse
	if err := json.Unmarshal(respBytes, &chatResp); err != nil {
		return "", fmt.Errorf("unmarshal response: %w", err)
	}

	if chatResp.Error != nil {
		return "", fmt.Errorf("openclaw error: %s (code=%s)", chatResp.Error.Message, chatResp.Error.Code)
	}

	if len(chatResp.Choices) == 0 {
		return "", fmt.Errorf("openclaw returned no choices")
	}

	reply := chatResp.Choices[0].Message.Content
	log.Printf("[openclaw-forward] reply len=%d", len(reply))
	return reply, nil
}

// HealthCheck checks if OpenClaw is reachable.
func (c *ForwardClient) HealthCheck(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/v1/health", nil)
	if err != nil {
		return err
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("health check returned %d", resp.StatusCode)
	}
	return nil
}
