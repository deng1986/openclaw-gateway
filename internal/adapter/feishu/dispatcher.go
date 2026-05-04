// Package feishu — Event dispatcher for WebSocket events.
//
// The dispatcher reads events from a WebSocket EventSource (@Li's wsclient.go)
// and routes them to the appropriate handlers:
//
//	im.message.receive_v1 → text message handler → sendMessage pipeline
//	card.action.trigger   → card action handler   → existing callback handler
//
// This bridges the WebSocket transport layer with the business logic layer,
// enabling both card and command interaction modes over the long connection.
//
// Architecture:
//
//	Feishu WS → WSClient (@Li) → EventDispatcher (this file)
//	                                ├─ text message → server.sendMessage
//	                                └─ card action  → server.dispatchCardAction
package feishu

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
)

// ============================================================================
// Event source interface
// ============================================================================

// EventSource is a source of WebSocket events. WSClient implements this.
// The dispatcher reads from Events() and routes each event to the correct handler.
type EventSource interface {
	Events() <-chan WSEvent
}

// ============================================================================
// Event handler interfaces
// ============================================================================

// TextMessageHandler handles incoming text messages from Feishu users.
// Called for each im.message.receive_v1 event with the parsed message data.
//
//	userID  — Feishu user's open_id or user_id
//	chatID  — conversation identifier
//	content — extracted plain text content
//
// Returns reply text to send back to the user, or an error.
// When an error is returned, the dispatcher logs it and continues processing events.
type TextMessageHandler func(ctx context.Context, userID, chatID, content string) (reply string, err error)

// CardActionHandler handles card.action.trigger events from Feishu WebSocket.
// Called with the parsed FeishuCardCallback extracted from the WS event.
// This is the same callback structure used in the HTTP callback path,
// enabling the handler to be shared between HTTP and WebSocket card events.
type CardActionHandler func(ctx context.Context, cb *FeishuCardCallback) error

// CommandHandler handles text commands (messages starting with /).
// Called when a text message is parsed as a command (e.g. /new, /list).
// The ParsedCommand contains the command type and arguments.
//
//	userID — Feishu user's open_id or user_id
//	chatID — conversation identifier
//	cmd    — parsed command with type and args
//
// Returns reply text to send back to the user, or an error.
// When no CommandHandler is set, commands fall through to TextMessageHandler.
type CommandHandler func(ctx context.Context, userID, chatID string, cmd ParsedCommand) (reply string, err error)

// ============================================================================
// Event dispatcher
// ============================================================================

// EventDispatcher reads WebSocket events and dispatches them to handlers.
//
// Usage:
//
//	dispatcher := NewEventDispatcher(wsClient)
//	dispatcher.OnCommand(func(ctx, userID, chatID string, cmd ParsedCommand) (string, error) {
//	    return server.handleCommand(ctx, userID, chatID, cmd)
//	})
//	dispatcher.OnCardAction(func(ctx, cb *FeishuCardCallback) error {
//	    return server.dispatchCardAction(ctx, cb)
//	})
//	go dispatcher.Start(ctx) // blocks until ctx cancelled
type EventDispatcher struct {
	source      EventSource
	textHandler TextMessageHandler
	cardHandler CardActionHandler
	cmdHandler  CommandHandler
}

// NewEventDispatcher creates a new EventDispatcher that reads from source.
func NewEventDispatcher(source EventSource) *EventDispatcher {
	return &EventDispatcher{source: source}
}

// OnTextMessage sets the handler for text message events.
// Must be called before Start().
func (d *EventDispatcher) OnTextMessage(h TextMessageHandler) {
	d.textHandler = h
}

// OnCardAction sets the handler for card action events.
// Must be called before Start().
func (d *EventDispatcher) OnCardAction(h CardActionHandler) {
	d.cardHandler = h
}

// OnCommand sets the handler for text command events (messages starting with /).
// Must be called before Start().
//
// When set, text messages starting with "/" are parsed as commands and routed here
// instead of to the TextMessageHandler. If not set, all text messages (including
// commands) go to TextMessageHandler for unified handling.
func (d *EventDispatcher) OnCommand(h CommandHandler) {
	d.cmdHandler = h
}

// Start begins the event dispatch loop. Blocks until ctx is cancelled
// or the event source channel is closed.
//
// Each event is dispatched synchronously (no goroutine) to preserve
// message ordering within a chat.
func (d *EventDispatcher) Start(ctx context.Context) error {
	log.Printf("[feishu-dispatcher] starting event loop")
	for {
		select {
		case <-ctx.Done():
			log.Printf("[feishu-dispatcher] context cancelled, stopping")
			return ctx.Err()
		case event, ok := <-d.source.Events():
			if !ok {
				log.Printf("[feishu-dispatcher] event source closed")
				return nil
			}
			d.dispatch(ctx, event)
		}
	}
}

// dispatch routes an event to the correct handler based on its type.
func (d *EventDispatcher) dispatch(ctx context.Context, event WSEvent) {
	switch event.Type {
	case EventMessageReceived:
		d.handleTextMessage(ctx, event)
	case EventCardActionTrigger:
		d.handleCardAction(ctx, event)
	case EventURLVerification:
		// URL verification on WS is rare (usually HTTP).
		// Log and ignore — the WS connection is already authenticated.
		log.Printf("[feishu-dispatcher] received url_verification on WS (ignored)")
	default:
		log.Printf("[feishu-dispatcher] unknown event type: %s", event.Type)
	}
}

// handleTextMessage processes an im.message.receive_v1 event.
// Routes commands (messages starting with /) to CommandHandler if set,
// otherwise all messages go to TextMessageHandler.
func (d *EventDispatcher) handleTextMessage(ctx context.Context, event WSEvent) {
	msg, err := ParseTextMessage(event.Data)
	if err != nil {
		log.Printf("[feishu-dispatcher] parse text message: %v", err)
		return
	}

	log.Printf("[feishu-dispatcher] text message from=%s chat=%s content=%s",
		msg.UserID, msg.ChatID, truncateForLog(msg.Content, 80))

	// Check for command mode: messages starting with / are parsed as commands.
	// When a CommandHandler is set, commands are routed there instead of
	// to the TextMessageHandler, enabling separate command vs chat handling.
	cmd := ParseCommand(msg.Content)
	if cmd.IsCommand && d.cmdHandler != nil {
		reply, err := d.cmdHandler(ctx, msg.UserID, msg.ChatID, cmd)
		if err != nil {
			log.Printf("[feishu-dispatcher] command handler error: %v", err)
			return
		}
		if reply != "" {
			log.Printf("[feishu-dispatcher] command handler returned reply (len=%d)", len(reply))
		}
		return
	}

	if d.textHandler == nil {
		log.Printf("[feishu-dispatcher] no text message handler set, ignoring")
		return
	}

	reply, err := d.textHandler(ctx, msg.UserID, msg.ChatID, msg.Content)
	if err != nil {
		log.Printf("[feishu-dispatcher] text handler error: %v", err)
		return
	}

	if reply != "" {
		log.Printf("[feishu-dispatcher] text handler returned reply (len=%d)", len(reply))
		// Phase 2: send the reply text via Feishu SendMessage API or WS.
	}
}

// handleCardAction processes a card.action.trigger event.
func (d *EventDispatcher) handleCardAction(ctx context.Context, event WSEvent) {
	cb, err := parseWSCardAction(event.Data)
	if err != nil {
		log.Printf("[feishu-dispatcher] parse card action: %v", err)
		return
	}

	log.Printf("[feishu-dispatcher] card action user=%s action=%s session=%s",
		cb.UserID, cb.Action, cb.Value.SessionID)

	if d.cardHandler == nil {
		log.Printf("[feishu-dispatcher] no card action handler set, ignoring")
		return
	}

	if err := d.cardHandler(ctx, cb); err != nil {
		log.Printf("[feishu-dispatcher] card handler error: %v", err)
	}
}

// ============================================================================
// WebSocket card action parsing
// ============================================================================

// parseWSCardAction parses a card.action.trigger event from WebSocket event Data.
//
// The WS event format may differ from the HTTP callback format.
// Feishu WebSocket card events can arrive in two formats:
//
//	Format A (same as HTTP callback):
//	  {"user_id":"...", "open_id":"...", "action":{"value":"{...}"}}
//
//	Format B (WS-specific nested structure):
//	  {"operator":{"open_id":"...","user_id":"..."},"action":{"value":"{...}"}}
//
// We try Format A first, then fall back to Format B.
func parseWSCardAction(data json.RawMessage) (*FeishuCardCallback, error) {
	// Attempt 1: same format as HTTP callback body.
	// If ParseCardCallback succeeds and has a UserID, return it.
	// Action may be empty (valid no-op callback) or non-empty.
	// If UserID is missing, we fall through to Format B (WS nested).
	// This handles the case where Format B data has a nested action value
	// that ParseCardCallback partially parses (extracts action from value JSON)
	// but misses the operator-level user_id.
	cb, err := ParseCardCallback(data)
	if err == nil && cb.UserID != "" {
		return cb, nil
	}

	// Attempt 2: WS-specific nested format.
	var wsPayload struct {
		Operator struct {
			OpenID string `json:"open_id"`
			UserID string `json:"user_id"`
		} `json:"operator"`
		Action struct {
			Value string `json:"value"`
		} `json:"action"`
		ActionID string `json:"action_id"`
	}
	if err := json.Unmarshal(data, &wsPayload); err != nil {
		return nil, fmt.Errorf("parse ws card action: %w", err)
	}

	userID := wsPayload.Operator.UserID
	if userID == "" {
		userID = wsPayload.Operator.OpenID
	}
	if userID == "" {
		return nil, fmt.Errorf("parse ws card action: no user_id or open_id")
	}

	var val CardActionValue
	if err := json.Unmarshal([]byte(wsPayload.Action.Value), &val); err != nil {
		return nil, fmt.Errorf("parse ws card action value: %w", err)
	}

	return &FeishuCardCallback{
		ActionID: wsPayload.ActionID,
		UserID:   userID,
		Action:   val.Action,
		Value:    val,
	}, nil
}
