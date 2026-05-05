package feishu

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"

	larkcore "github.com/larksuite/oapi-sdk-go/v3/core"
	"github.com/larksuite/oapi-sdk-go/v3/event/dispatcher"
	larkim "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"
	"github.com/larksuite/oapi-sdk-go/v3/ws"
)

// SDKWSClient wraps the Lark Go SDK WS client.
type SDKWSClient struct {
	appID     string
	appSecret string
	client    *ws.Client

	onMessage   func(ctx context.Context, userID, content, sessionID string)
	onCommand   func(ctx context.Context, userID, cmd, args string)
	onCardAction func(ctx context.Context, cb *FeishuCardCallback)
}

// NewSDKWSClient creates a WS client using the official Lark Go SDK.
func NewSDKWSClient(appID, appSecret string) *SDKWSClient {
	return &SDKWSClient{appID: appID, appSecret: appSecret}
}

// SendMessage sends an interactive card message to a user via Feishu REST API.
func (c *SDKWSClient) SendMessage(ctx context.Context, userID, content string) error {
	return c.sendMessage(ctx, userID, "interactive", content)
}

// SendTextMessage sends a plain text message to a user via Feishu REST API.
// The text is wrapped in the Feishu text content format {"text":"..."}.
func (c *SDKWSClient) SendTextMessage(ctx context.Context, userID, text string) error {
	content, _ := json.Marshal(map[string]string{"text": text})
	return c.sendMessage(ctx, userID, "text", string(content))
}

// sendMessage is the shared low-level send that all message types use.
func (c *SDKWSClient) sendMessage(ctx context.Context, userID, msgType, content string) error {
	token, err := c.getAccessToken()
	if err != nil {
		return fmt.Errorf("token: %w", err)
	}

	body, _ := json.Marshal(map[string]interface{}{
		"receive_id": userID,
		"msg_type":   msgType,
		"content":    content,
	})

	req, _ := http.NewRequestWithContext(ctx, "POST",
		"https://open.feishu.cn/open-apis/im/v1/messages?receive_id_type=open_id",
		bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("send: %w", err)
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(resp.Body)
	log.Printf("[sdk-ws] send-%s: user=%s status=%d body=%s", msgType, userID, resp.StatusCode, truncateForLog(string(respBody), 100))
	return nil
}

// getAccessToken returns a tenant access token.
func (c *SDKWSClient) getAccessToken() (string, error) {
	body, _ := json.Marshal(map[string]string{
		"app_id":     c.appID,
		"app_secret": c.appSecret,
	})

	resp, err := http.Post(
		"https://open.feishu.cn/open-apis/auth/v3/tenant_access_token/internal",
		"application/json",
		bytes.NewReader(body),
	)
	if err != nil {
		return "", fmt.Errorf("token request: %w", err)
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(resp.Body)
	var result struct {
		Code              int    `json:"code"`
		TenantAccessToken string `json:"tenant_access_token"`
	}
	if err := json.Unmarshal(respBody, &result); err != nil {
		return "", err
	}
	if result.Code != 0 {
		return "", fmt.Errorf("token error: code=%d", result.Code)
	}
	return result.TenantAccessToken, nil
}

// SetHandlers registers callbacks.
func (c *SDKWSClient) SetHandlers(
	onMsg func(ctx context.Context, userID, content, sessionID string),
	onCmd func(ctx context.Context, userID, cmd, args string),
	onCard func(ctx context.Context, cb *FeishuCardCallback),
) {
	c.onMessage = onMsg
	c.onCommand = onCmd
	c.onCardAction = onCard
}

// Start connects to Feishu WS and blocks until context is cancelled.
func (c *SDKWSClient) Start(ctx context.Context) error {
	handler := dispatcher.NewEventDispatcher("", "")
	handler.OnP2MessageReceiveV1(func(ctx context.Context, event *larkim.P2MessageReceiveV1) error {
		return c.handleMessage(ctx, event)
	})

	c.client = ws.NewClient(c.appID, c.appSecret,
		ws.WithEventHandler(handler),
		ws.WithLogLevel(larkcore.LogLevelInfo),
	)

	log.Println("[sdk-ws] starting Feishu WebSocket client...")
	return c.client.Start(ctx)
}

func (c *SDKWSClient) handleMessage(ctx context.Context, event *larkim.P2MessageReceiveV1) error {
	if event == nil || event.Event == nil || event.Event.Message == nil {
		return nil
	}

	msg := event.Event.Message
	content := ""
	if msg.Content != nil {
		// Parse content JSON to extract text
		var contentJSON struct {
			Text string `json:"text"`
		}
		if err := json.Unmarshal([]byte(*msg.Content), &contentJSON); err == nil {
			content = contentJSON.Text
		}
	}

	senderID := ""
	if event.Event.Sender != nil && event.Event.Sender.SenderId != nil {
		senderID = *event.Event.Sender.SenderId.OpenId
	}

	if senderID == "" || content == "" {
		return nil
	}

	log.Printf("[sdk-ws] message: user=%s text=%s", senderID, content)

	// Check for command prefix
	if cmd, args := parseCommand(content); cmd != "" {
		if c.onCommand != nil {
			c.onCommand(ctx, senderID, cmd, args)
		}
		return nil
	}

	// Forward as regular message
	if c.onMessage != nil {
		c.onMessage(ctx, senderID, content, "")
	}
	return nil
}
