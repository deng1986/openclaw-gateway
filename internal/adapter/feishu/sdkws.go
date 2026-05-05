package feishu

import (
	"context"
	"encoding/json"
	"log"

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
		ws.WithDomain("feishu"),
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
