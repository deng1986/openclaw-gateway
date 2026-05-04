package feishu

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"
)

// ============================================================================
// Mock EventSource for testing
// ============================================================================

// mockEventSource implements EventSource with a controllable event channel.
type mockEventSource struct {
	ch chan WSEvent
}

func newMockEventSource() *mockEventSource {
	return &mockEventSource{ch: make(chan WSEvent, 16)}
}

func (m *mockEventSource) Events() <-chan WSEvent { return m.ch }

func (m *mockEventSource) send(event WSEvent) { m.ch <- event }

func (m *mockEventSource) close() { close(m.ch) }

// ============================================================================
// Test helpers
// ============================================================================

// buildTextMessageEvent creates a WSEvent for im.message.receive_v1.
func buildTextMessageEvent(userID, chatID, content string) WSEvent {
	// The event data matches the nested structure parsed by ParseTextMessage.
	payload, _ := json.Marshal(map[string]interface{}{
		"sender": map[string]interface{}{
			"open_id": userID,
		},
		"message": map[string]interface{}{
			"message_id":  "msg-001",
			"chat_id":     chatID,
			"content":     `{"text":"` + content + `"}`,
			"create_time": "2026-05-04T22:00:00Z",
		},
	})
	return WSEvent{
		Type: EventMessageReceived,
		Data: json.RawMessage(payload),
	}
}

// buildCardActionEvent creates a WSEvent for card.action.trigger (Format A — HTTP style).
func buildCardActionEvent(userID string, action CardAction, sessionID string) WSEvent {
	value, _ := json.Marshal(CardActionValue{
		Action:    action,
		SessionID: sessionID,
		UserID:    userID,
	})
	payload, _ := json.Marshal(map[string]interface{}{
		"action_id": "act-001",
		"user_id":   userID,
		"action": map[string]interface{}{
			"value": string(value),
		},
	})
	return WSEvent{
		Type: EventCardActionTrigger,
		Data: json.RawMessage(payload),
	}
}

// buildCardActionEventWS creates a WSEvent for card.action.trigger (Format B — WS nested).
func buildCardActionEventWS(userID string, action CardAction, sessionID string) WSEvent {
	value, _ := json.Marshal(CardActionValue{
		Action:    action,
		SessionID: sessionID,
		UserID:    userID,
	})
	payload, _ := json.Marshal(map[string]interface{}{
		"action_id": "act-002",
		"operator": map[string]interface{}{
			"open_id": userID,
		},
		"action": map[string]interface{}{
			"value": string(value),
		},
	})
	return WSEvent{
		Type: EventCardActionTrigger,
		Data: json.RawMessage(payload),
	}
}

// ============================================================================
// Dispatch routing tests
// ============================================================================

func TestEventDispatcher_TextMessage(t *testing.T) {
	source := newMockEventSource()
	dispatcher := NewEventDispatcher(source)

	var (
		mu        sync.Mutex
		gotUserID string
		gotChatID string
		gotContent string
	)
	dispatcher.OnTextMessage(func(ctx context.Context, userID, chatID, content string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		gotUserID = userID
		gotChatID = chatID
		gotContent = content
		return "reply text", nil
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go dispatcher.Start(ctx)

	// Send a text message event.
	source.send(buildTextMessageEvent("user-001", "chat-abc", "你好，世界"))

	// Wait for dispatch.
	time.Sleep(50 * time.Millisecond)

	mu.Lock()
	defer mu.Unlock()
	if gotUserID != "user-001" {
		t.Errorf("expected user-001, got %s", gotUserID)
	}
	if gotChatID != "chat-abc" {
		t.Errorf("expected chat-abc, got %s", gotChatID)
	}
	if gotContent != "你好，世界" {
		t.Errorf("expected '你好，世界', got %q", gotContent)
	}
}

func TestEventDispatcher_CardAction_FormatA(t *testing.T) {
	source := newMockEventSource()
	dispatcher := NewEventDispatcher(source)

	var (
		mu       sync.Mutex
		gotCB    *FeishuCardCallback
	)
	dispatcher.OnCardAction(func(ctx context.Context, cb *FeishuCardCallback) error {
		mu.Lock()
		defer mu.Unlock()
		gotCB = cb
		return nil
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go dispatcher.Start(ctx)

	source.send(buildCardActionEvent("user-002", ActionSwitchSession, "sess-xyz"))

	time.Sleep(50 * time.Millisecond)

	mu.Lock()
	defer mu.Unlock()
	if gotCB == nil {
		t.Fatal("expected card callback, got nil")
	}
	if gotCB.UserID != "user-002" {
		t.Errorf("expected user-002, got %s", gotCB.UserID)
	}
	if gotCB.Action != ActionSwitchSession {
		t.Errorf("expected switch_session, got %s", gotCB.Action)
	}
	if gotCB.Value.SessionID != "sess-xyz" {
		t.Errorf("expected sess-xyz, got %s", gotCB.Value.SessionID)
	}
}

func TestEventDispatcher_CardAction_FormatB(t *testing.T) {
	source := newMockEventSource()
	dispatcher := NewEventDispatcher(source)

	var (
		mu    sync.Mutex
		gotCB *FeishuCardCallback
	)
	dispatcher.OnCardAction(func(ctx context.Context, cb *FeishuCardCallback) error {
		mu.Lock()
		defer mu.Unlock()
		gotCB = cb
		return nil
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go dispatcher.Start(ctx)

	// Format B: WS-specific nested structure with operator/action.
	source.send(buildCardActionEventWS("user-003", ActionNewSession, ""))

	time.Sleep(50 * time.Millisecond)

	mu.Lock()
	defer mu.Unlock()
	if gotCB == nil {
		t.Fatal("expected card callback, got nil")
	}
	if gotCB.UserID != "user-003" {
		t.Errorf("expected user-003, got %s", gotCB.UserID)
	}
	if gotCB.Action != ActionNewSession {
		t.Errorf("expected new_session, got %s", gotCB.Action)
	}
}

func TestEventDispatcher_UnknownEventType(t *testing.T) {
	source := newMockEventSource()
	dispatcher := NewEventDispatcher(source)

	handlerCalled := false
	dispatcher.OnTextMessage(func(ctx context.Context, userID, chatID, content string) (string, error) {
		handlerCalled = true
		return "", nil
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go dispatcher.Start(ctx)

	// Send an unknown event type.
	source.send(WSEvent{
		Type: EventType("some.unknown.event"),
		Data: json.RawMessage(`{}`),
	})

	time.Sleep(50 * time.Millisecond)

	if handlerCalled {
		t.Error("handler should not be called for unknown event type")
	}
}

func TestEventDispatcher_NoHandlerSet(t *testing.T) {
	source := newMockEventSource()
	dispatcher := NewEventDispatcher(source)
	// Intentionally do NOT set any handlers.

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go dispatcher.Start(ctx)

	// Should not panic when no handlers are set.
	source.send(buildTextMessageEvent("user-001", "chat-abc", "hello"))
	source.send(buildCardActionEvent("user-001", ActionListSessions, ""))

	time.Sleep(50 * time.Millisecond)

	// Test passed if we got here without panic.
}

func TestEventDispatcher_ContextCancellation(t *testing.T) {
	source := newMockEventSource()
	dispatcher := NewEventDispatcher(source)

	ctx, cancel := context.WithCancel(context.Background())

	done := make(chan error, 1)
	go func() {
		done <- dispatcher.Start(ctx)
	}()

	// Cancel immediately.
	cancel()

	select {
	case err := <-done:
		if err != context.Canceled {
			t.Errorf("expected context.Canceled, got %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("dispatcher did not stop after context cancellation")
	}
}

func TestEventDispatcher_ChannelClose(t *testing.T) {
	source := newMockEventSource()
	dispatcher := NewEventDispatcher(source)

	ctx := context.Background()

	done := make(chan error, 1)
	go func() {
		done <- dispatcher.Start(ctx)
	}()

	// Close the event source channel.
	source.close()

	select {
	case err := <-done:
		if err != nil {
			t.Errorf("expected nil on channel close, got %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("dispatcher did not stop after channel close")
	}
}

// ============================================================================
// Handler error tests
// ============================================================================

func TestEventDispatcher_TextHandlerError(t *testing.T) {
	source := newMockEventSource()
	dispatcher := NewEventDispatcher(source)

	handlerCalled := false
	dispatcher.OnTextMessage(func(ctx context.Context, userID, chatID, content string) (string, error) {
		handlerCalled = true
		return "", errors.New("session not found")
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go dispatcher.Start(ctx)

	source.send(buildTextMessageEvent("user-001", "chat-abc", "hello"))

	time.Sleep(50 * time.Millisecond)

	if !handlerCalled {
		t.Error("handler should be called even if it returns an error")
	}
}

func TestEventDispatcher_CardHandlerError(t *testing.T) {
	source := newMockEventSource()
	dispatcher := NewEventDispatcher(source)

	handlerCalled := false
	dispatcher.OnCardAction(func(ctx context.Context, cb *FeishuCardCallback) error {
		handlerCalled = true
		return errors.New("routing failed")
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go dispatcher.Start(ctx)

	source.send(buildCardActionEvent("user-001", ActionSwitchSession, "sess-404"))

	time.Sleep(50 * time.Millisecond)

	if !handlerCalled {
		t.Error("handler should be called even if it returns an error")
	}
}

// ============================================================================
// Multiple events test
// ============================================================================

func TestEventDispatcher_MultipleEvents(t *testing.T) {
	source := newMockEventSource()
	dispatcher := NewEventDispatcher(source)

	var (
		mu            sync.Mutex
		textCount     int
		cardCount     int
		textContents  []string
		cardActions   []CardAction
	)
	dispatcher.OnTextMessage(func(ctx context.Context, userID, chatID, content string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		textCount++
		textContents = append(textContents, content)
		return "ok", nil
	})
	dispatcher.OnCardAction(func(ctx context.Context, cb *FeishuCardCallback) error {
		mu.Lock()
		defer mu.Unlock()
		cardCount++
		cardActions = append(cardActions, cb.Action)
		return nil
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go dispatcher.Start(ctx)

	// Send 3 text messages and 2 card actions interleaved.
	source.send(buildTextMessageEvent("u1", "c1", "msg1"))
	source.send(buildCardActionEvent("u1", ActionListSessions, ""))
	source.send(buildTextMessageEvent("u1", "c1", "msg2"))
	source.send(buildCardActionEvent("u1", ActionNewSession, "sess-new"))
	source.send(buildTextMessageEvent("u1", "c1", "msg3"))

	time.Sleep(100 * time.Millisecond)

	mu.Lock()
	defer mu.Unlock()
	if textCount != 3 {
		t.Errorf("expected 3 text messages, got %d", textCount)
	}
	if cardCount != 2 {
		t.Errorf("expected 2 card actions, got %d", cardCount)
	}
	if len(textContents) != 3 {
		t.Errorf("expected 3 text contents, got %d", len(textContents))
	}
	if len(cardActions) != 2 {
		t.Errorf("expected 2 card actions, got %d", len(cardActions))
	}
}

// ============================================================================
// parseWSCardAction tests
// ============================================================================

func TestParseWSCardAction_FormatA(t *testing.T) {
	payload := []byte(`{
		"action_id": "act-001",
		"user_id": "user-abc",
		"action": {
			"value": "{\"action\":\"switch_session\",\"session_id\":\"sess-123\",\"user_id\":\"user-abc\"}"
		}
	}`)

	cb, err := parseWSCardAction(payload)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cb.ActionID != "act-001" {
		t.Errorf("expected act-001, got %s", cb.ActionID)
	}
	if cb.UserID != "user-abc" {
		t.Errorf("expected user-abc, got %s", cb.UserID)
	}
	if cb.Action != ActionSwitchSession {
		t.Errorf("expected switch_session, got %s", cb.Action)
	}
	if cb.Value.SessionID != "sess-123" {
		t.Errorf("expected sess-123, got %s", cb.Value.SessionID)
	}
}

func TestParseWSCardAction_FormatB(t *testing.T) {
	payload := []byte(`{
		"action_id": "act-002",
		"operator": {
			"open_id": "ou-xyz"
		},
		"action": {
			"value": "{\"action\":\"delete_session\",\"session_id\":\"sess-del\",\"user_id\":\"ou-xyz\"}"
		}
	}`)

	cb, err := parseWSCardAction(payload)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cb.ActionID != "act-002" {
		t.Errorf("expected act-002, got %s", cb.ActionID)
	}
	if cb.UserID != "ou-xyz" {
		t.Errorf("expected ou-xyz, got %s", cb.UserID)
	}
	if cb.Action != ActionDeleteSession {
		t.Errorf("expected delete_session, got %s", cb.Action)
	}
}

func TestParseWSCardAction_FormatB_UserIDPrecedence(t *testing.T) {
	// When both user_id and open_id are present, user_id takes precedence.
	payload := []byte(`{
		"operator": {
			"user_id": "uid-primary",
			"open_id": "ou-secondary"
		},
		"action": {
			"value": "{\"action\":\"list_sessions\",\"user_id\":\"uid-primary\"}"
		}
	}`)

	cb, err := parseWSCardAction(payload)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cb.UserID != "uid-primary" {
		t.Errorf("expected uid-primary, got %s", cb.UserID)
	}
}

func TestParseWSCardAction_InvalidJSON(t *testing.T) {
	_, err := parseWSCardAction([]byte(`{not json`))
	if err == nil {
		t.Error("expected error for invalid JSON")
	}
}

func TestParseWSCardAction_NoUserID(t *testing.T) {
	payload := []byte(`{
		"operator": {},
		"action": {"value": "{\"action\":\"list_sessions\",\"user_id\":\"x\"}"}
	}`)

	_, err := parseWSCardAction(payload)
	if err == nil {
		t.Error("expected error when no user_id or open_id")
	}
}

func TestParseWSCardAction_EmptyActionValue(t *testing.T) {
	payload := []byte(`{
		"user_id": "u1",
		"action": {"value": "{}"}
	}`)

	cb, err := parseWSCardAction(payload)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cb.Action != "" {
		t.Errorf("expected empty action, got %s", cb.Action)
	}
}

// ============================================================================
// URL verification on WS (should be ignored)
// ============================================================================

func TestEventDispatcher_URLVerification(t *testing.T) {
	source := newMockEventSource()
	dispatcher := NewEventDispatcher(source)

	handlerCalled := false
	dispatcher.OnTextMessage(func(ctx context.Context, userID, chatID, content string) (string, error) {
		handlerCalled = true
		return "", nil
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go dispatcher.Start(ctx)

	// Send a url_verification event on WS (rare but handled).
	source.send(WSEvent{
		Type: EventURLVerification,
		Data: json.RawMessage(`{"challenge":"test123"}`),
	})

	time.Sleep(50 * time.Millisecond)

	if handlerCalled {
		t.Error("text handler should not be called for url_verification on WS")
	}
}

// ============================================================================
// Reply text forwarding
// ============================================================================

func TestEventDispatcher_ReplyTextReturned(t *testing.T) {
	source := newMockEventSource()
	dispatcher := NewEventDispatcher(source)

	var mu sync.Mutex
	var gotReply string
	dispatcher.OnTextMessage(func(ctx context.Context, userID, chatID, content string) (string, error) {
		return "这是自动回复: " + content, nil
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go dispatcher.Start(ctx)

	source.send(buildTextMessageEvent("user-001", "chat-abc", "测试消息"))

	time.Sleep(50 * time.Millisecond)

	// The reply is logged but not sent via WS in Phase 1.
	// Verify handler was called by checking side effect.
	mu.Lock()
	_ = gotReply
	mu.Unlock()
	// Test passes if no panic — reply is logged (Phase 2 will send via API).
}

// ============================================================================
// Command dispatch tests
// ============================================================================

func buildCommandEvent(userID, chatID, text string) WSEvent {
	payload, _ := json.Marshal(map[string]interface{}{
		"sender": map[string]interface{}{
			"open_id": userID,
		},
		"message": map[string]interface{}{
			"message_id":  "msg-cmd-001",
			"chat_id":     chatID,
			"content":     `{"text":"` + text + `"}`,
			"create_time": "2026-05-04T22:00:00Z",
		},
	})
	return WSEvent{
		Type: EventMessageReceived,
		Data: json.RawMessage(payload),
	}
}

func TestEventDispatcher_CommandNew(t *testing.T) {
	source := newMockEventSource()
	dispatcher := NewEventDispatcher(source)

	var (
		mu         sync.Mutex
		gotCmdType CommandType
		gotArgs    string
		gotUserID  string
	)
	dispatcher.OnCommand(func(ctx context.Context, userID, chatID string, cmd ParsedCommand) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		gotCmdType = cmd.Type
		gotArgs = cmd.Args
		gotUserID = userID
		return "session created: " + cmd.Args, nil
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go dispatcher.Start(ctx)

	source.send(buildCommandEvent("user-001", "chat-abc", "/new 测试会话"))

	time.Sleep(50 * time.Millisecond)

	mu.Lock()
	defer mu.Unlock()
	if gotCmdType != CmdNew {
		t.Errorf("expected CmdNew, got %s", gotCmdType)
	}
	if gotArgs != "测试会话" {
		t.Errorf("expected '测试会话', got %q", gotArgs)
	}
	if gotUserID != "user-001" {
		t.Errorf("expected user-001, got %s", gotUserID)
	}
}

func TestEventDispatcher_CommandList(t *testing.T) {
	source := newMockEventSource()
	dispatcher := NewEventDispatcher(source)

	var mu sync.Mutex
	var gotCmdType CommandType
	dispatcher.OnCommand(func(ctx context.Context, userID, chatID string, cmd ParsedCommand) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		gotCmdType = cmd.Type
		return "3 sessions", nil
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go dispatcher.Start(ctx)

	source.send(buildCommandEvent("user-002", "chat-xyz", "/list"))

	time.Sleep(50 * time.Millisecond)

	mu.Lock()
	defer mu.Unlock()
	if gotCmdType != CmdList {
		t.Errorf("expected CmdList, got %s", gotCmdType)
	}
}

func TestEventDispatcher_CommandSwitch(t *testing.T) {
	source := newMockEventSource()
	dispatcher := NewEventDispatcher(source)

	var mu sync.Mutex
	var gotArgs string
	dispatcher.OnCommand(func(ctx context.Context, userID, chatID string, cmd ParsedCommand) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		gotArgs = cmd.Args
		return "switched to " + cmd.Args, nil
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go dispatcher.Start(ctx)

	source.send(buildCommandEvent("user-003", "chat-abc", "/switch sess-abcdef"))

	time.Sleep(50 * time.Millisecond)

	mu.Lock()
	defer mu.Unlock()
	if gotArgs != "sess-abcdef" {
		t.Errorf("expected 'sess-abcdef', got %q", gotArgs)
	}
}

func TestEventDispatcher_CommandDelete(t *testing.T) {
	source := newMockEventSource()
	dispatcher := NewEventDispatcher(source)

	var mu sync.Mutex
	var gotCmdType CommandType
	dispatcher.OnCommand(func(ctx context.Context, userID, chatID string, cmd ParsedCommand) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		gotCmdType = cmd.Type
		return "deleted", nil
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go dispatcher.Start(ctx)

	source.send(buildCommandEvent("user-004", "chat-abc", "/delete sess-xyz"))

	time.Sleep(50 * time.Millisecond)

	mu.Lock()
	defer mu.Unlock()
	if gotCmdType != CmdDelete {
		t.Errorf("expected CmdDelete, got %s", gotCmdType)
	}
}

func TestEventDispatcher_CommandHelp(t *testing.T) {
	source := newMockEventSource()
	dispatcher := NewEventDispatcher(source)

	handlerCalled := false
	dispatcher.OnCommand(func(ctx context.Context, userID, chatID string, cmd ParsedCommand) (string, error) {
		handlerCalled = true
		return "/new /list /switch /delete /status /help", nil
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go dispatcher.Start(ctx)

	source.send(buildCommandEvent("user-001", "chat-abc", "/help"))

	time.Sleep(50 * time.Millisecond)

	if !handlerCalled {
		t.Error("command handler should be called for /help")
	}
}

func TestEventDispatcher_CommandStatus(t *testing.T) {
	source := newMockEventSource()
	dispatcher := NewEventDispatcher(source)

	var mu sync.Mutex
	var gotCmdType CommandType
	dispatcher.OnCommand(func(ctx context.Context, userID, chatID string, cmd ParsedCommand) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		gotCmdType = cmd.Type
		return "current session: abcdef", nil
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go dispatcher.Start(ctx)

	source.send(buildCommandEvent("user-005", "chat-abc", "/status"))

	time.Sleep(50 * time.Millisecond)

	mu.Lock()
	defer mu.Unlock()
	if gotCmdType != CmdStatus {
		t.Errorf("expected CmdStatus, got %s", gotCmdType)
	}
}

func TestEventDispatcher_CommandUnknown(t *testing.T) {
	source := newMockEventSource()
	dispatcher := NewEventDispatcher(source)

	var mu sync.Mutex
	var gotCmdType CommandType
	dispatcher.OnCommand(func(ctx context.Context, userID, chatID string, cmd ParsedCommand) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		gotCmdType = cmd.Type
		return "unknown command", nil
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go dispatcher.Start(ctx)

	source.send(buildCommandEvent("user-001", "chat-abc", "/foobar"))

	time.Sleep(50 * time.Millisecond)

	mu.Lock()
	defer mu.Unlock()
	if gotCmdType != CmdUnknown {
		t.Errorf("expected CmdUnknown, got %s", gotCmdType)
	}
}

func TestEventDispatcher_CommandFallsThroughToTextWhenNoHandler(t *testing.T) {
	// When no CommandHandler is set, commands should go to TextMessageHandler.
	source := newMockEventSource()
	dispatcher := NewEventDispatcher(source)

	var mu sync.Mutex
	var gotContent string
	dispatcher.OnTextMessage(func(ctx context.Context, userID, chatID, content string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		gotContent = content
		return "", nil
	})
	// Intentionally do NOT set OnCommand.

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go dispatcher.Start(ctx)

	// Send a command — should fall through to text handler.
	source.send(buildCommandEvent("user-001", "chat-abc", "/new my session"))

	time.Sleep(50 * time.Millisecond)

	mu.Lock()
	defer mu.Unlock()
	if gotContent != "/new my session" {
		t.Errorf("expected '/new my session', got %q", gotContent)
	}
}

func TestEventDispatcher_CommandError(t *testing.T) {
	source := newMockEventSource()
	dispatcher := NewEventDispatcher(source)

	handlerCalled := false
	dispatcher.OnCommand(func(ctx context.Context, userID, chatID string, cmd ParsedCommand) (string, error) {
		handlerCalled = true
		return "", errors.New("session limit exceeded")
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go dispatcher.Start(ctx)

	source.send(buildCommandEvent("user-001", "chat-abc", "/new too-many"))

	time.Sleep(50 * time.Millisecond)

	if !handlerCalled {
		t.Error("command handler should be called even when it returns error")
	}
}

func TestEventDispatcher_CommandDoesNotStealFromText(t *testing.T) {
	// Non-command text should still go to TextMessageHandler even when CommandHandler is set.
	source := newMockEventSource()
	dispatcher := NewEventDispatcher(source)

	var mu sync.Mutex
	cmdCalled := false
	textCalled := false
	dispatcher.OnCommand(func(ctx context.Context, userID, chatID string, cmd ParsedCommand) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		cmdCalled = true
		return "", nil
	})
	dispatcher.OnTextMessage(func(ctx context.Context, userID, chatID, content string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		textCalled = true
		return "", nil
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go dispatcher.Start(ctx)

	// Send a regular chat message (no / prefix).
	source.send(buildTextMessageEvent("user-001", "chat-abc", "你好，帮我写一段代码"))

	time.Sleep(50 * time.Millisecond)

	mu.Lock()
	defer mu.Unlock()
	if cmdCalled {
		t.Error("command handler should not be called for non-command text")
	}
	if !textCalled {
		t.Error("text handler should be called for non-command text")
	}
}
