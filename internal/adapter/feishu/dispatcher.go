// Package feishu — Event dispatcher for WebSocket events.
//
// The dispatcher wraps WSClient (@Li's WebSocket connection manager) and
// bridges it with the server's business logic. It registers typed handler
// callbacks and routes events:
//
//	im.message.receive_v1 → text message handler → sendMessage pipeline
//	/command text          → command handler       → session CRUD operations
//	card.action.trigger    → card action handler   → existing callback handler
//
// This enables both card and command interaction modes over the WebSocket
// long connection, without needing a public HTTP callback URL.
//
// Architecture:
//
//	Feishu WS → WSClient (@Li) → EventDispatcher (this file)
//	                                ├─ onMessage  → server.sendMessage
//	                                ├─ onCommand  → server.handleCommand
//	                                └─ onCardAction → server.dispatchCardAction
package feishu

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
)

// ============================================================================
// Event handler interfaces
// ============================================================================

// TextMessageHandler handles incoming text messages from Feishu users.
// Called for each im.message.receive_v1 event with the parsed message data.
//
//	userID    — Feishu user's open_id or user_id
//	content   — extracted plain text content
//	sessionID — reserved for future use (phase 2: extract session from chat)
//
// Returns reply text to send back to the user, or an error.
type TextMessageHandler func(ctx context.Context, userID, content, sessionID string) (reply string, err error)

// CardActionHandler handles card.action.trigger events from Feishu WebSocket.
// Called with the parsed FeishuCardCallback extracted from the WS event.
// This is the same callback structure used in the HTTP callback path,
// enabling the handler to be shared between HTTP and WebSocket card events.
type CardActionHandler func(ctx context.Context, cb *FeishuCardCallback) error

// CommandHandler handles text commands (messages starting with /).
// Called when a text message starts with "/".
//
//	userID — Feishu user's open_id or user_id
//	cmd    — the full command string including leading "/" (e.g. "/new")
//	args   — arguments after the command (e.g. "my session name")
//
// Returns reply text to send back to the user, or an error.
type CommandHandler func(ctx context.Context, userID, cmd, args string) (reply string, err error)

// ============================================================================
// Parsed command types (richer parsing than wsclient's parseCommand)
// ============================================================================

// CommandType identifies a known text command from the user.
type CommandType string

const (
	CmdHelp    CommandType = "help"
	CmdNew     CommandType = "new"
	CmdList    CommandType = "list"
	CmdSwitch  CommandType = "switch"
	CmdDelete  CommandType = "delete"
	CmdStatus  CommandType = "status"
	CmdHistory CommandType = "history"
	CmdUnknown CommandType = ""
)

// ParsedCommand is the result of parsing a text command.
type ParsedCommand struct {
	Type      CommandType
	Args      string // remaining text after the command name
	RawText   string // original full text
	IsCommand bool   // true if the text started with /
}

// ParseCommand parses a text message into a command.
// Supported commands:
//
//	/help                  → help
//	/new [name]            → create a new session
//	/list                  → list sessions
//	/switch <session_id>   → switch active session
//	/delete <session_id>   → delete a session
//	/status                → show current session
//	/history               → show session history
func ParseCommand(text string) ParsedCommand {
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(text, "/") {
		return ParsedCommand{RawText: text, IsCommand: false}
	}

	parts := strings.SplitN(text, " ", 2)
	cmd := strings.ToLower(strings.TrimPrefix(parts[0], "/"))
	args := ""
	if len(parts) > 1 {
		args = strings.TrimSpace(parts[1])
	}

	var cmdType CommandType
	switch cmd {
	case "help":
		cmdType = CmdHelp
	case "new":
		cmdType = CmdNew
	case "list":
		cmdType = CmdList
	case "switch":
		cmdType = CmdSwitch
	case "delete":
		cmdType = CmdDelete
	case "status":
		cmdType = CmdStatus
	case "history":
		cmdType = CmdHistory
	default:
		cmdType = CmdUnknown
	}

	return ParsedCommand{
		Type:      cmdType,
		Args:      args,
		RawText:   text,
		IsCommand: true,
	}
}

// ============================================================================
// Event dispatcher
// ============================================================================

// EventDispatcher wraps WSClient and routes events to typed handlers.
//
// Usage:
//
//	dispatcher := NewEventDispatcher(wsClient)
//	dispatcher.OnTextMessage(func(ctx, userID, content, sessionID string) (string, error) {
//	    return server.sendMessageViaWS(ctx, userID, content, sessionID)
//	})
//	dispatcher.OnCommand(func(ctx, userID, cmd, args string) (string, error) {
//	    return server.handleCommand(ctx, userID, ParseCommand(cmd+" "+args))
//	})
//	dispatcher.OnCardAction(func(ctx, cb *FeishuCardCallback) error {
//	    return server.dispatchCardAction(ctx, cb)
//	})
//	// WSClient.Start() is called separately by the server.
type EventDispatcher struct {
	client      *WSClient
	textHandler TextMessageHandler
	cardHandler CardActionHandler
	cmdHandler  CommandHandler
}

// NewEventDispatcher creates a new EventDispatcher wrapping the given WSClient.
// It registers internal callbacks on the WSClient that route events to the
// public handler setters.
func NewEventDispatcher(client *WSClient) *EventDispatcher {
	d := &EventDispatcher{client: client}
	client.SetHandlers(
		d.handleMessage,
		d.handleCard,
		d.handleCommand,
	)
	return d
}

// OnTextMessage sets the handler for text message events (non-command).
// Must be called before WSClient.Start().
func (d *EventDispatcher) OnTextMessage(h TextMessageHandler) {
	d.textHandler = h
}

// OnCardAction sets the handler for card action events.
// Must be called before WSClient.Start().
func (d *EventDispatcher) OnCardAction(h CardActionHandler) {
	d.cardHandler = h
}

// OnCommand sets the handler for text command events (messages starting with /).
// When set, commands are routed here instead of to TextMessageHandler.
// When not set, commands fall through to TextMessageHandler.
// Must be called before WSClient.Start().
func (d *EventDispatcher) OnCommand(h CommandHandler) {
	d.cmdHandler = h
}

// ============================================================================
// Internal callbacks (registered with WSClient.SetHandlers)
// ============================================================================

// handleMessage is the WSClient.onMessage callback.
// Routes to TextMessageHandler if set.
func (d *EventDispatcher) handleMessage(ctx context.Context, userID, content, sessionID string) {
	log.Printf("[feishu-dispatcher] text message from=%s content=%s",
		userID, truncateForLog(content, 80))

	if d.textHandler == nil {
		log.Printf("[feishu-dispatcher] no text message handler set, ignoring")
		return
	}

	reply, err := d.textHandler(ctx, userID, content, sessionID)
	if err != nil {
		log.Printf("[feishu-dispatcher] text handler error: %v", err)
		return
	}

	if reply != "" {
		log.Printf("[feishu-dispatcher] text handler returned reply (len=%d)", len(reply))
		// Phase 2: send the reply text via Feishu SendMessage API or WS.
	}
}

// handleCard is the WSClient.onCardAction callback.
// Routes to CardActionHandler if set.
func (d *EventDispatcher) handleCard(ctx context.Context, cb *FeishuCardCallback) {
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

// handleCommand is the WSClient.onCommand callback.
// Routes to CommandHandler if set, otherwise falls through to TextMessageHandler.
func (d *EventDispatcher) handleCommand(ctx context.Context, userID, cmd, args string) {
	log.Printf("[feishu-dispatcher] command from=%s cmd=%s args=%s", userID, cmd, args)

	if d.cmdHandler != nil {
		reply, err := d.cmdHandler(ctx, userID, cmd, args)
		if err != nil {
			log.Printf("[feishu-dispatcher] command handler error: %v", err)
			return
		}
		if reply != "" {
			log.Printf("[feishu-dispatcher] command handler returned reply (len=%d)", len(reply))
		}
		return
	}

	// No CommandHandler set — fall through to TextMessageHandler.
	if d.textHandler != nil {
		// Reconstruct the full text for the text handler.
		fullText := cmd
		if args != "" {
			fullText += " " + args
		}
		reply, err := d.textHandler(ctx, userID, fullText, "")
		if err != nil {
			log.Printf("[feishu-dispatcher] text handler error (cmd fallback): %v", err)
			return
		}
		if reply != "" {
			log.Printf("[feishu-dispatcher] text handler returned reply (len=%d)", len(reply))
		}
	}
}

// ============================================================================
// WebSocket card action parsing (used if WS events need special parsing)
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
	// If UserID is missing, fall through to Format B (WS nested).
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
