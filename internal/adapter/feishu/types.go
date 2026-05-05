package feishu

// CardAction represents a card button action type.
type CardAction string

const (
	ActionNewSession    CardAction = "new_session"
	ActionSwitchSession CardAction = "switch_session"
	ActionDeleteSession CardAction = "delete_session"
	ActionListSessions  CardAction = "list_sessions"
	ActionSendMessage   CardAction = "send_message"
)

// CardResponse is returned by card action handlers.
type CardResponse struct {
	CardID     string `json:"card_id,omitempty"`
	Card       string `json:"card"`
	UpdateMode string `json:"update_mode"` // "replace" or "append"
}

// CardActionValue is the JSON value embedded in each card button.
type CardActionValue struct {
	Action    CardAction `json:"action"`
	SessionID string     `json:"session_id,omitempty"`
	UserID    string     `json:"user_id"`
}

// FeishuCardCallback is the parsed payload from a Feishu card action callback.
type FeishuCardCallback struct {
	ActionID string          `json:"action_id,omitempty"`
	UserID   string          `json:"user_id"`
	Action   CardAction      `json:"action"`
	Value    CardActionValue `json:"value"`
}
