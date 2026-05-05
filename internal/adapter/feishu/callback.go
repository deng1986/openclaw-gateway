package feishu

import (
	"encoding/json"
	"fmt"
	"net/http"
)

// detectEventType reads the "type" field from a Feishu callback body.
// Returns "" if the field is missing or the body is invalid.
// Used to distinguish url_verification events from card.action.trigger events.
func detectEventType(body []byte) string {
	var payload struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return ""
	}
	return payload.Type
}

// DetectEventType detects the event type from a Feishu HTTP callback body.
// Supports both formats:
//
//	V1: {"type":"url_verification",...} or {"type":"event_callback",...}
//	V2: {"schema":"2.0","header":{"event_type":"im.message.receive_v1",...},"event":{...}}
//
// Used by the HTTP callback handler to route events before delegating to
// the card-action handler or text-message handler.
func DetectEventType(body []byte) string {
	// Try V1 format first (top-level "type" field).
	if t := detectEventType(body); t != "" {
		return t
	}

	// Try V2 format (schema + header.event_type).
	var v2 struct {
		Schema string `json:"schema"`
		Header struct {
			EventType string `json:"event_type"`
		} `json:"header"`
	}
	if err := json.Unmarshal(body, &v2); err == nil && v2.Schema == "2.0" && v2.Header.EventType != "" {
		return v2.Header.EventType
	}

	return ""
}

// handleURLVerification responds to Feishu's URL verification challenge.
// Feishu sends: {"type":"url_verification","challenge":"xxx","token":"yyy"}
// Gateway must respond: {"challenge":"xxx"} within 3 seconds.
//
// This is triggered when configuring the callback URL in Feishu Open Platform.
func handleURLVerification(w http.ResponseWriter, body []byte) {
	var payload struct {
		Challenge string `json:"challenge"`
	}
	if err := json.Unmarshal(body, &payload); err != nil || payload.Challenge == "" {
		http.Error(w, `{"msg":"invalid verification request"}`, http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]string{"challenge": payload.Challenge})
}

// HandleURLVerification is the exported wrapper for URL verification handling.
func HandleURLVerification(w http.ResponseWriter, body []byte) {
	handleURLVerification(w, body)
}

// MessageEvent holds the parsed fields from an im.message.receive_v1 event.
type MessageEvent struct {
	UserID    string // sender's user_id or open_id
	Content   string // plain text content
	MessageID string // Feishu message ID
	ChatID    string // chat (session) ID
}

// ParseMessageEvent parses an im.message.receive_v1 event from a Feishu HTTP callback body.
//
// Feishu HTTP callback format (V2):
//
//	{
//	  "schema": "2.0",
//	  "header": {"event_type": "im.message.receive_v1", ...},
//	  "event": {
//	    "sender": {"sender_id": {"user_id": "...", "open_id": "..."}},
//	    "message": {
//	      "message_id": "...",
//	      "chat_id": "...",
//	      "content": "{\"text\":\"hello\"}"
//	    }
//	  }
//	}
func ParseMessageEvent(body []byte) (*MessageEvent, error) {
	var payload struct {
		Event struct {
			Sender struct {
				SenderID struct {
					UserID string `json:"user_id"`
					OpenID string `json:"open_id"`
				} `json:"sender_id"`
			} `json:"sender"`
			Message struct {
				MessageID string `json:"message_id"`
				ChatID    string `json:"chat_id"`
				Content   string `json:"content"`
			} `json:"message"`
		} `json:"event"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("parse message event: %w", err)
	}

	userID := payload.Event.Sender.SenderID.UserID
	if userID == "" {
		userID = payload.Event.Sender.SenderID.OpenID
	}
	if userID == "" {
		return nil, fmt.Errorf("parse message event: no user_id or open_id")
	}

	// Feishu sends text content as a JSON string: {"text":"hello"}
	var contentJSON struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal([]byte(payload.Event.Message.Content), &contentJSON); err != nil {
		return nil, fmt.Errorf("parse message content: %w", err)
	}

	return &MessageEvent{
		UserID:    userID,
		Content:   contentJSON.Text,
		MessageID: payload.Event.Message.MessageID,
		ChatID:    payload.Event.Message.ChatID,
	}, nil
}
