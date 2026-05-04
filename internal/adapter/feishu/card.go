// Package feishu — Feishu Message Card builders.
//
// Cards are Feishu's "interactive" message type. The Gateway uses cards to
// present session management UI inline in the Feishu chat, replacing the
// earlier command-based interaction (/session new, /session switch).
//
// Card flow:
//
//	User sends any message → Gateway returns Session List Card
//	User clicks "新建会话"    → Gateway returns Create Card (form)
//	User submits form         → Gateway creates session, returns List Card (updated)
//	User clicks "切换"        → Gateway switches session, returns Active Card
//	User clicks "返回列表"    → Gateway returns List Card
//
// All card actions send HTTP POST callbacks to the Gateway's
// /api/feishu/callback endpoint.
package feishu

import "encoding/json"

// ============================================================================
// Card types
// ============================================================================

// CardAction identifies a card button action.
type CardAction string

const (
	ActionNewSession    CardAction = "new_session"
	ActionSwitchSession CardAction = "switch_session"
	ActionDeleteSession CardAction = "delete_session"
	ActionListSessions  CardAction = "list_sessions"
	ActionSendMessage   CardAction = "send_message"
)

// UpdateMode specifies how a card update should be applied.
type UpdateMode string

const (
	UpdateReplace UpdateMode = "replace" // full replacement
	UpdateAppend  UpdateMode = "append"  // partial update / append
)

// ============================================================================
// Session and message data for card rendering
// ============================================================================

// SessionCardItem is the per-session data used to render cards.
type SessionCardItem struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	CreatedAt string `json:"created_at"`
	IsActive  bool   `json:"is_active"` // currently routed session
	Status    string `json:"status"`    // "active" or "archived"
}

// ChatMessage is a single message displayed in a chat card.
type ChatMessage struct {
	Role    string `json:"role"`    // "user" or "assistant"
	Content string `json:"content"` // truncated to 200 chars for display
	Time    string `json:"time"`
}

// ============================================================================
// Card action value (embedded in button value JSON)
// ============================================================================

// CardActionValue is the JSON value embedded in each card button.
// Feishu delivers this back to the Gateway in the card action callback.
type CardActionValue struct {
	Action    CardAction `json:"action"`
	SessionID string     `json:"session_id,omitempty"`
	UserID    string     `json:"user_id"`
}

// ============================================================================
// Feishu Card JSON structures
// ============================================================================

// feishuCard is the top-level Feishu interactive message payload.
type feishuCard struct {
	MsgType string     `json:"msg_type"`
	Card    cardBody   `json:"card"`
}

type cardBody struct {
	Header   *cardHeader   `json:"header,omitempty"`
	Elements []cardElement `json:"elements"`
}

type cardHeader struct {
	Title    cardText `json:"title"`
	Template string   `json:"template,omitempty"` // "blue", "red", "green", etc.
}

type cardText struct {
	Tag     string `json:"tag"`
	Content string `json:"content"`
}

type cardElement struct {
	Tag   string          `json:"tag"`
	Text  *cardText       `json:"text,omitempty"`
	Extra *cardButton     `json:"extra,omitempty"`
	Fields []cardField    `json:"fields,omitempty"`
	Actions []cardButton  `json:"actions,omitempty"`
}

type cardField struct {
	IsShort bool     `json:"is_short"`
	Text    cardText `json:"text"`
}

type cardButton struct {
	Tag   string   `json:"tag"`
	Text  cardText `json:"text"`
	URL   string   `json:"url,omitempty"`
	Type  string   `json:"type,omitempty"`  // "primary", "danger", "default"
	Value string   `json:"value,omitempty"` // JSON string of CardActionValue
}

// ============================================================================
// Public card builders
// ============================================================================

// BuildSessionListCard builds a session list card for a user.
// If sessions is empty, shows a prompt to create one.
func BuildSessionListCard(userID string, sessions []SessionCardItem) json.RawMessage {
	card := feishuCard{
		MsgType: "interactive",
		Card: cardBody{
			Header: &cardHeader{
				Title:    cardText{Tag: "plain_text", Content: "📋 我的会话"},
				Template: "blue",
			},
			Elements: buildSessionListElements(userID, sessions),
		},
	}
	return marshalCard(card)
}

// BuildSessionCreateCard builds a card with a "create new session" form.
// This is shown when user clicks "新建会话" or has no sessions yet.
func BuildSessionCreateCard(userID string) json.RawMessage {
	card := feishuCard{
		MsgType: "interactive",
		Card: cardBody{
			Header: &cardHeader{
				Title:    cardText{Tag: "plain_text", Content: "✨ 新建会话"},
				Template: "blue",
			},
			Elements: []cardElement{
				{
					Tag: "div",
					Text: &cardText{
						Tag:     "lark_md",
						Content: "点击下方按钮创建新会话。\n创建后即可在会话中保持独立上下文。",
					},
				},
				{
					Tag: "action",
					Actions: []cardButton{
						{
							Tag:  "button",
							Text: cardText{Tag: "plain_text", Content: "➕ 创建新会话"},
							Type: "primary",
							Value: mustMarshalActionValue(CardActionValue{
								Action: ActionNewSession,
								UserID: userID,
							}),
						},
						{
							Tag:  "button",
							Text: cardText{Tag: "plain_text", Content: "返回列表"},
							Type: "default",
							Value: mustMarshalActionValue(CardActionValue{
								Action: ActionListSessions,
								UserID: userID,
							}),
						},
					},
				},
			},
		},
	}
	return marshalCard(card)
}

// BuildSessionActiveCard builds a card confirming the active session.
// Shown after user switches to a session.
func BuildSessionActiveCard(userID string, session SessionCardItem) json.RawMessage {
	card := feishuCard{
		MsgType: "interactive",
		Card: cardBody{
			Header: &cardHeader{
				Title:    cardText{Tag: "plain_text", Content: "✅ 当前会话"},
				Template: "green",
			},
			Elements: []cardElement{
				{
					Tag: "div",
					Fields: []cardField{
						{IsShort: true, Text: cardText{Tag: "lark_md", Content: "**会话名称**\n" + session.Name}},
						{IsShort: true, Text: cardText{Tag: "lark_md", Content: "**会话 ID**\n" + truncateID(session.ID)}},
					},
				},
				{
					Tag: "div",
					Text: &cardText{
						Tag:     "lark_md",
						Content: "已切换到该会话，后续消息将在此会话上下文中处理。",
					},
				},
				{
					Tag: "action",
					Actions: []cardButton{
						{
							Tag:  "button",
							Text: cardText{Tag: "plain_text", Content: "📋 返回列表"},
							Type: "default",
							Value: mustMarshalActionValue(CardActionValue{
								Action: ActionListSessions,
								UserID: userID,
							}),
						},
						{
							Tag:  "button",
							Text: cardText{Tag: "plain_text", Content: "🗑 删除会话"},
							Type: "danger",
							Value: mustMarshalActionValue(CardActionValue{
								Action:    ActionDeleteSession,
								SessionID: session.ID,
								UserID:    userID,
							}),
						},
					},
				},
			},
		},
	}
	return marshalCard(card)
}

// BuildSessionDeletedCard builds a card confirming session deletion.
func BuildSessionDeletedCard(userID string, sessionName string) json.RawMessage {
	card := feishuCard{
		MsgType: "interactive",
		Card: cardBody{
			Header: &cardHeader{
				Title:    cardText{Tag: "plain_text", Content: "🗑 会话已删除"},
				Template: "red",
			},
			Elements: []cardElement{
				{
					Tag: "div",
					Text: &cardText{
						Tag:     "lark_md",
						Content: "会话 **" + sessionName + "** 已删除。",
					},
				},
				{
					Tag: "action",
					Actions: []cardButton{
						{
							Tag:  "button",
							Text: cardText{Tag: "plain_text", Content: "📋 返回列表"},
							Type: "default",
							Value: mustMarshalActionValue(CardActionValue{
								Action: ActionListSessions,
								UserID: userID,
							}),
						},
					},
				},
			},
		},
	}
	return marshalCard(card)
}

// BuildErrorCard builds a card for error states.
func BuildErrorCard(userID string, message string) json.RawMessage {
	card := feishuCard{
		MsgType: "interactive",
		Card: cardBody{
			Header: &cardHeader{
				Title:    cardText{Tag: "plain_text", Content: "⚠️ 出错了"},
				Template: "red",
			},
			Elements: []cardElement{
				{
					Tag: "div",
					Text: &cardText{
						Tag:     "lark_md",
						Content: message,
					},
				},
				{
					Tag: "action",
					Actions: []cardButton{
						{
							Tag:  "button",
							Text: cardText{Tag: "plain_text", Content: "📋 返回列表"},
							Type: "default",
							Value: mustMarshalActionValue(CardActionValue{
								Action: ActionListSessions,
								UserID: userID,
							}),
						},
					},
				},
			},
		},
	}
	return marshalCard(card)
}

// BuildChatCard builds a chat card showing recent messages in a session.
// Limits to max 10 messages to stay under Feishu's 100KB card limit.
// When truncated=true, shows a hint that older messages were omitted.
func BuildChatCard(userID, sessionID, sessionName string, messages []ChatMessage, truncated bool) json.RawMessage {
	// Limit to 10 most recent messages for card size.
	const maxMsg = 10
	displayMsgs := messages
	if len(messages) > maxMsg {
		displayMsgs = messages[len(messages)-maxMsg:]
		truncated = true
	}

	var elements []cardElement

	elements = append(elements, cardElement{
		Tag: "div",
		Fields: []cardField{
			{IsShort: true, Text: cardText{Tag: "lark_md", Content: "**会话**\n" + sessionName}},
			{IsShort: true, Text: cardText{Tag: "lark_md", Content: "**ID**\n" + truncateID(sessionID)}},
		},
	})

	if truncated {
		elements = append(elements, cardElement{
			Tag: "div",
			Text: &cardText{
				Tag:     "lark_md",
				Content: "---\n⚠️ 历史消息已截断，仅显示最近 " + itoa(len(displayMsgs)) + " 条。",
			},
		})
	}

	if len(displayMsgs) == 0 {
		elements = append(elements, cardElement{
			Tag: "div",
			Text: &cardText{
				Tag:     "lark_md",
				Content: "暂无消息记录。发送一条消息开始对话。",
			},
		})
	} else {
		for _, msg := range displayMsgs {
			roleLabel := "👤"
			if msg.Role == "assistant" {
				roleLabel = "🤖"
			}
			content := truncateContent(msg.Content, 200)
			elements = append(elements, cardElement{
				Tag: "div",
				Text: &cardText{
					Tag:     "lark_md",
					Content: roleLabel + " **" + msg.Role + "** (" + msg.Time + ")\n" + content,
				},
			})
		}
	}

	// Action buttons.
	elements = append(elements, cardElement{
		Tag: "action",
		Actions: []cardButton{
			{
				Tag:  "button",
				Text: cardText{Tag: "plain_text", Content: "📋 会话列表"},
				Type: "default",
				Value: mustMarshalActionValue(CardActionValue{
					Action: ActionListSessions,
					UserID: userID,
				}),
			},
			{
				Tag:  "button",
				Text: cardText{Tag: "plain_text", Content: "🔄 刷新"},
				Type: "default",
				Value: mustMarshalActionValue(CardActionValue{
					Action:    ActionSwitchSession,
					SessionID: sessionID,
					UserID:    userID,
				}),
			},
		},
	})

	card := feishuCard{
		MsgType: "interactive",
		Card: cardBody{
			Header: &cardHeader{
				Title:    cardText{Tag: "plain_text", Content: "💬 " + sessionName},
				Template: "blue",
			},
			Elements: elements,
		},
	}
	return marshalCard(card)
}

// BuildLoadingCard builds a card shown during the 3s ACK → OpenClaw response window.
// Bridges the gap between synchronous Feishu callback and asynchronous OpenClaw processing.
func BuildLoadingCard(userID, sessionID, sessionName, userMessage string) json.RawMessage {
	card := feishuCard{
		MsgType: "interactive",
		Card: cardBody{
			Header: &cardHeader{
				Title:    cardText{Tag: "plain_text", Content: "💭 思考中..."},
				Template: "blue",
			},
			Elements: []cardElement{
				{
					Tag: "div",
					Fields: []cardField{
						{IsShort: true, Text: cardText{Tag: "lark_md", Content: "**会话**\n" + sessionName}},
						{IsShort: true, Text: cardText{Tag: "lark_md", Content: "**状态**\n🔵 处理中"}},
					},
				},
				{
					Tag: "div",
					Text: &cardText{
						Tag:     "lark_md",
						Content: "> " + truncateContent(userMessage, 100),
					},
				},
				{
					Tag: "div",
					Text: &cardText{
						Tag:     "lark_md",
						Content: "OpenClaw 正在处理你的请求，请稍候...",
					},
				},
				{
					Tag: "action",
					Actions: []cardButton{
						{
							Tag:  "button",
							Text: cardText{Tag: "plain_text", Content: "📋 返回列表"},
							Type: "default",
							Value: mustMarshalActionValue(CardActionValue{
								Action: ActionListSessions,
								UserID: userID,
							}),
						},
					},
				},
			},
		},
	}
	return marshalCard(card)
}

// ============================================================================
// Card action callback parsing
// ============================================================================

// FeishuCardCallback is the parsed payload from a Feishu card action callback.
type FeishuCardCallback struct {
	ActionID string          // Feishu action_id for idempotency
	UserID   string          // user who performed the action
	Action   CardAction      // parsed action type
	Value    CardActionValue // full action value
}

// ParseCardCallback parses a Feishu card action callback HTTP body.
// Returns the structured callback, or an error if the payload is not a valid action.
//
// Feishu sends the action value as a JSON string in action.value.
func ParseCardCallback(raw []byte) (*FeishuCardCallback, error) {
	var payload struct {
		ActionID string `json:"action_id"`
		OpenID   string `json:"open_id"`
		UserID   string `json:"user_id"`
		Action   struct {
			Value string `json:"value"` // JSON-encoded CardActionValue
		} `json:"action"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, err
	}

	userID := payload.UserID
	if userID == "" {
		userID = payload.OpenID
	}

	var val CardActionValue
	if err := json.Unmarshal([]byte(payload.Action.Value), &val); err != nil {
		return nil, err
	}

	return &FeishuCardCallback{
		ActionID: payload.ActionID,
		UserID:   userID,
		Action:   val.Action,
		Value:    val,
	}, nil
}

// ============================================================================
// Helpers
// ============================================================================

func buildSessionListElements(userID string, sessions []SessionCardItem) []cardElement {
	if len(sessions) == 0 {
		return []cardElement{
			{
				Tag: "div",
				Text: &cardText{
					Tag:     "lark_md",
					Content: "你还没有创建任何会话。\n点击下方按钮创建第一个会话，开启独立上下文对话。",
				},
			},
			{
				Tag: "action",
				Actions: []cardButton{
					{
						Tag:  "button",
						Text: cardText{Tag: "plain_text", Content: "➕ 新建会话"},
						Type: "primary",
						Value: mustMarshalActionValue(CardActionValue{
							Action: ActionNewSession,
							UserID: userID,
						}),
					},
				},
			},
		}
	}

	var elements []cardElement

	// Session rows: each session gets a row with switch button.
	for _, s := range sessions {
		activeMark := ""
		if s.IsActive {
			activeMark = " ✅"
		}
		elements = append(elements, cardElement{
			Tag: "div",
			Text: &cardText{
				Tag:     "lark_md",
				Content: "**" + s.Name + "**" + activeMark + "\nID: " + truncateID(s.ID) + " · " + s.CreatedAt,
			},
			Extra: &cardButton{
				Tag:  "button",
				Text: cardText{Tag: "plain_text", Content: "切换"},
				Type: "primary",
				Value: mustMarshalActionValue(CardActionValue{
					Action:    ActionSwitchSession,
					SessionID: s.ID,
					UserID:    userID,
				}),
			},
		})
	}

	// Add bottom action buttons: new session.
	elements = append(elements, cardElement{
		Tag: "action",
		Actions: []cardButton{
			{
				Tag:  "button",
				Text: cardText{Tag: "plain_text", Content: "➕ 新建会话"},
				Type: "primary",
				Value: mustMarshalActionValue(CardActionValue{
					Action: ActionNewSession,
					UserID: userID,
				}),
			},
		},
	})

	return elements
}

func mustMarshalActionValue(v CardActionValue) string {
	b, err := json.Marshal(v)
	if err != nil {
		// Should never happen for this simple struct.
		return "{}"
	}
	return string(b)
}

func marshalCard(card feishuCard) json.RawMessage {
	b, err := json.Marshal(card)
	if err != nil {
		return json.RawMessage(`{"msg_type":"interactive","card":{"header":{"title":{"tag":"plain_text","content":"Error"}}}}`)
	}
	return json.RawMessage(b)
}

func truncateID(id string) string {
	if len(id) <= 8 {
		return id
	}
	return id[:8] + "..."
}

// truncateContent truncates content to maxRunes characters, CJK-safe.
func truncateContent(content string, maxRunes int) string {
	runes := []rune(content)
	if len(runes) <= maxRunes {
		return content
	}
	return string(runes[:maxRunes]) + "..."
}

// itoa is a simple int-to-string without fmt import.
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
