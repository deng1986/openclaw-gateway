package feishu

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// Feishu WS event subscription endpoints.
const (
	wsEventURL   = "wss://open.feishu.cn/open-apis/event/v1/ws"
	wsURLRESTAPI = "https://open.feishu.cn/open-apis/event/v1/ws/url"
)

// WSClient connects to Feishu via WebSocket for real-time events.
// This avoids the need for a public callback URL — Gateway initiates
// an outbound WS connection and Feishu pushes events over it.
//
// Supported events: text messages, card.action.trigger, url_verification.
type WSClient struct {
	appID     string
	appSecret string

	mu      sync.Mutex
	conn    *websocket.Conn
	running bool
	stopCh  chan struct{}

	// Handlers
	onMessage    func(ctx context.Context, userID, content, sessionID string)
	onCardAction func(ctx context.Context, cb *FeishuCardCallback)
	onCommand    func(ctx context.Context, userID, cmd, args string)
}

// NewWSClient creates a WebSocket client for Feishu event subscription.
// appSecret can be empty for mock/testing mode.
func NewWSClient(appID, appSecret string) *WSClient {
	return &WSClient{
		appID:     appID,
		appSecret: appSecret,
		stopCh:    make(chan struct{}),
	}
}

// SetHandlers registers callbacks for incoming events.
func (c *WSClient) SetHandlers(
	onMessage func(ctx context.Context, userID, content, sessionID string),
	onCardAction func(ctx context.Context, cb *FeishuCardCallback),
	onCommand func(ctx context.Context, userID, cmd, args string),
) {
	c.onMessage = onMessage
	c.onCardAction = onCardAction
	c.onCommand = onCommand
}

// Start connects to Feishu WS and begins event processing.
// Blocks until Stop() is called or connection fails.
//
// Connection flow:
//  1. POST /auth/v3/tenant_access_token/internal → tenant_access_token
//  2. POST /event/v1/ws/url → dynamic WebSocket URL
//  3. Dial the dynamic URL → read event loop
func (c *WSClient) Start() error {
	c.mu.Lock()
	if c.running {
		c.mu.Unlock()
		return fmt.Errorf("wsclient already running")
	}
	c.running = true
	c.mu.Unlock()

	defer func() {
		c.mu.Lock()
		c.running = false
		c.mu.Unlock()
	}()

	// Step 1: get tenant_access_token.
	var authHeader http.Header
	if c.appSecret != "" {
		token, err := c.getAccessToken()
		if err != nil {
			return fmt.Errorf("get access token: %w", err)
		}
		authHeader = http.Header{}
		authHeader.Set("Authorization", "Bearer "+token)
	}

	dialer := websocket.DefaultDialer

	for {
		select {
		case <-c.stopCh:
			return nil
		default:
		}

		// Step 2: get the dynamic WebSocket URL from Feishu REST API.
		wsURL, err := c.getWSUrl(authHeader)
		if err != nil {
			log.Printf("[feishu-ws] get WS URL failed: %v, retrying in 5s...", err)
			select {
			case <-c.stopCh:
				return nil
			case <-time.After(5 * time.Second):
			}
			continue
		}

		// Step 3: dial the dynamic URL (auth is embedded in URL params).
		log.Printf("[feishu-ws] dialing: %s", wsURL)
		conn, _, err := dialer.Dial(wsURL, nil)
		if err != nil {
			log.Printf("[feishu-ws] connect failed: %v, retrying in 5s...", err)
			select {
			case <-c.stopCh:
				return nil
			case <-time.After(5 * time.Second):
			}
			continue
		}

		c.mu.Lock()
		c.conn = conn
		c.mu.Unlock()

		log.Println("[feishu-ws] connected")
		c.readLoop(conn)

		c.mu.Lock()
		c.conn = nil
		c.mu.Unlock()

		log.Println("[feishu-ws] disconnected, reconnecting in 5s...")
		select {
		case <-c.stopCh:
			return nil
		case <-time.After(5 * time.Second):
		}
	}
}

// Stop gracefully shuts down the WebSocket client.
func (c *WSClient) Stop() {
	close(c.stopCh)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn != nil {
		c.conn.Close()
	}
}

// readLoop reads events from the WebSocket connection.
func (c *WSClient) readLoop(conn *websocket.Conn) {
	for {
		var raw json.RawMessage
		if err := conn.ReadJSON(&raw); err != nil {
			log.Printf("[feishu-ws] read error: %v", err)
			return
		}

		c.dispatch(raw)
	}
}

// dispatch routes a raw event to the appropriate handler.
func (c *WSClient) dispatch(raw json.RawMessage) {
	// Parse as a general Feishu event envelope.
	var envelope struct {
		Type  string          `json:"type"`
		Event json.RawMessage `json:"event"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		log.Printf("[feishu-ws] invalid event: %v", err)
		return
	}

	switch envelope.Type {
	case "url_verification":
		log.Println("[feishu-ws] url verification received via WS")

	case "event":
		var inner struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal(envelope.Event, &inner); err != nil {
			log.Printf("[feishu-ws] event parse error: %v", err)
			return
		}

		switch inner.Type {
		case "im.message.receive_v1":
			c.handleTextMessage(envelope.Event)
		case "card.action.trigger":
			c.handleCardAction(envelope.Event)
		default:
			log.Printf("[feishu-ws] unhandled event type: %s", inner.Type)
		}

	default:
		log.Printf("[feishu-ws] unhandled envelope type: %s", envelope.Type)
	}
}

// handleTextMessage parses and routes a text message event.
func (c *WSClient) handleTextMessage(event json.RawMessage) {
	var msg struct {
		Message struct {
			MessageID string `json:"message_id"`
			ChatID    string `json:"chat_id"`
			Content   string `json:"content"` // JSON string with text
		} `json:"message"`
		Sender struct {
			SenderID struct {
				UserID string `json:"user_id"`
			} `json:"sender_id"`
		} `json:"sender"`
	}
	if err := json.Unmarshal(event, &msg); err != nil {
		log.Printf("[feishu-ws] text message parse error: %v", err)
		return
	}

	// Parse content (Feishu sends text content as JSON string).
	var content struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal([]byte(msg.Message.Content), &content); err != nil {
		log.Printf("[feishu-ws] content parse error: %v", err)
		return
	}

	userID := msg.Sender.SenderID.UserID
	if userID == "" {
		return
	}

	log.Printf("[feishu-ws] message: user=%s text=%s", userID, content.Text)

	// Check for command prefix
	if cmd, args := parseCommand(content.Text); cmd != "" {
		if c.onCommand != nil {
			c.onCommand(context.Background(), userID, cmd, args)
		}
		return
	}

	// Regular message — route to session handler
	if c.onMessage != nil {
		c.onMessage(context.Background(), userID, content.Text, "")
	}
}

// parseCommand extracts a command from user text.
func parseCommand(text string) (cmd string, args string) {
	if len(text) == 0 || text[0] != '/' {
		return "", ""
	}
	for i := 1; i < len(text); i++ {
		if text[i] == ' ' {
			return text[:i], text[i+1:]
		}
	}
	return text, ""
}

// handleCardAction parses and routes a card.action.trigger event.
func (c *WSClient) handleCardAction(event json.RawMessage) {
	cb, err := ParseCardCallback(event)
	if err != nil {
		log.Printf("[feishu-ws] card action parse error: %v", err)
		return
	}

	log.Printf("[feishu-ws] card action: user=%s action=%s",
		cb.UserID, cb.Action)

	if c.onCardAction != nil {
		c.onCardAction(context.Background(), cb)
	}
}

// getAccessToken obtains a tenant access token from Feishu API.
func (c *WSClient) getAccessToken() (string, error) {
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
		Msg               string `json:"msg"`
		TenantAccessToken string `json:"tenant_access_token"`
		Expire            int    `json:"expire"`
	}
	if err := json.Unmarshal(respBody, &result); err != nil {
		return "", fmt.Errorf("token response parse: %w", err)
	}

	if result.Code != 0 {
		return "", fmt.Errorf("token error: code=%d msg=%s", result.Code, result.Msg)
	}

	log.Printf("[feishu-ws] access token obtained, expires in %ds", result.Expire)
	return result.TenantAccessToken, nil
}

// getWSUrl obtains the dynamic WebSocket URL from Feishu REST API.
//
//	POST /open-apis/event/v1/ws/url
//	Authorization: Bearer <tenant_access_token>
//
//	Response: {"code":0, "data":{"url":"wss://..."}}
func (c *WSClient) getWSUrl(authHeader http.Header) (string, error) {
	req, err := http.NewRequest(http.MethodPost, wsURLRESTAPI, nil)
	if err != nil {
		return "", fmt.Errorf("create WS URL request: %w", err)
	}
	req.Header = authHeader

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("WS URL request: %w", err)
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(resp.Body)

	var result struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data struct {
			URL string `json:"url"`
		} `json:"data"`
	}
	if err := json.Unmarshal(respBody, &result); err != nil {
		return "", fmt.Errorf("parse WS URL response: %w", err)
	}

	if result.Code != 0 {
		return "", fmt.Errorf("WS URL error: code=%d msg=%s", result.Code, result.Msg)
	}

	if result.Data.URL == "" {
		return "", fmt.Errorf("WS URL response empty")
	}

	return result.Data.URL, nil
}
