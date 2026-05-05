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
)

// PollClient fetches Feishu messages via HTTP long polling.
// Gateway calls GET /im/v1/messages periodically (outbound HTTPS, no public URL needed).
// This is Plan B when WebSocket event subscription is not available for the app type.
type PollClient struct {
	appID     string
	appSecret string

	mu      sync.Mutex
	running bool
	stopCh  chan struct{}

	botOpenID string // cached bot open_id
	lastMsgID string // pagination cursor

	onMessage    func(ctx context.Context, userID, content, sessionID string)
	onCardAction func(ctx context.Context, cb *FeishuCardCallback)
	onCommand    func(ctx context.Context, userID, cmd, args string)
}

// NewPollClient creates a polling client.
func NewPollClient(appID, appSecret string) *PollClient {
	return &PollClient{
		appID:     appID,
		appSecret: appSecret,
		stopCh:    make(chan struct{}),
	}
}

// SetHandlers registers callbacks for incoming messages.
func (c *PollClient) SetHandlers(
	onMessage func(ctx context.Context, userID, content, sessionID string),
	onCardAction func(ctx context.Context, cb *FeishuCardCallback),
	onCommand func(ctx context.Context, userID, cmd, args string),
) {
	c.onMessage = onMessage
	c.onCardAction = onCardAction
	c.onCommand = onCommand
}

// Start begins polling. Blocks until Stop() is called.
func (c *PollClient) Start() error {
	c.mu.Lock()
	if c.running {
		c.mu.Unlock()
		return fmt.Errorf("pollclient already running")
	}
	c.running = true
	c.mu.Unlock()

	defer func() {
		c.mu.Lock()
		c.running = false
		c.mu.Unlock()
	}()

	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-c.stopCh:
			return nil
		case <-ticker.C:
			c.poll()
		}
	}
}

// Stop gracefully stops the polling loop.
func (c *PollClient) Stop() {
	close(c.stopCh)
}

// poll fetches new messages from Feishu.
func (c *PollClient) poll() {
	token, err := c.getAccessToken()
	if err != nil {
		log.Printf("[feishu-poll] token error: %v", err)
		return
	}

	// List messages sent to the bot.
	// For a bot, we need to list messages from each chat separately.
	// Start by listing recent conversations, then fetch messages from each.
	url := "https://open.feishu.cn/open-apis/im/v1/messages?receive_id_type=chat_id&page_size=20"
	if c.lastMsgID != "" {
		url += "&page_token=" + c.lastMsgID
	}

	req, _ := http.NewRequest("GET", url, nil)
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		log.Printf("[feishu-poll] request error: %v", err)
		return
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)

	if resp.StatusCode != 200 {
		truncated := body
		if len(truncated) > 100 {
			truncated = truncated[:100]
		}
		log.Printf("[feishu-poll] HTTP %d: %s", resp.StatusCode, string(truncated))
		return
	}

	var result struct {
		Code int `json:"code"`
		Data struct {
			HasMore   bool            `json:"has_more"`
			PageToken string          `json:"page_token"`
			Items     []messageItem   `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		log.Printf("[feishu-poll] parse error: %v", err)
		return
	}

	if result.Code != 0 {
		return
	}

	for _, item := range result.Data.Items {
		c.dispatchMessage(item)
	}

	if result.Data.PageToken != "" {
		c.lastMsgID = result.Data.PageToken
	}
}

type messageItem struct {
	MessageID string `json:"message_id"`
	MsgType   string `json:"msg_type"`
	Body      struct {
		Content string `json:"content"` // JSON string
	} `json:"body"`
	Sender struct {
		ID     string `json:"id"`
		IDType string `json:"id_type"`
	} `json:"sender"`
	CreateTime string `json:"create_time"`
}

func (c *PollClient) dispatchMessage(item messageItem) {
	if item.MsgType != "text" {
		return
	}

	var content struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal([]byte(item.Body.Content), &content); err != nil {
		return
	}

	userID := item.Sender.ID
	if userID == "" || content.Text == "" {
		return
	}

	log.Printf("[feishu-poll] message: user=%s text=%s", userID, content.Text)

	if cmd, args := parseCommand(content.Text); cmd != "" {
		if c.onCommand != nil {
			c.onCommand(context.Background(), userID, cmd, args)
		}
		return
	}

	if c.onMessage != nil {
		c.onMessage(context.Background(), userID, content.Text, "")
	}
}

// getAccessToken reuses the same auth flow as WSClient.
func (c *PollClient) getAccessToken() (string, error) {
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
