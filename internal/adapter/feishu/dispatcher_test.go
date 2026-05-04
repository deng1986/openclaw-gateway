package feishu

import (
	"context"
	"errors"
	"sync"
	"testing"
)

// ============================================================================
// Test helpers
// ============================================================================

// newTestDispatcher creates an EventDispatcher backed by a WSClient in mock mode.
func newTestDispatcher() (*EventDispatcher, *WSClient) {
	client := NewWSClient("test-app-id", "") // empty secret → mock mode
	dispatcher := NewEventDispatcher(client)
	return dispatcher, client
}

// simulateTextMessage fires the onMessage callback directly to test routing.
func simulateTextMessage(t *testing.T, client *WSClient, userID, content, sessionID string) {
	t.Helper()
	// Access the internal onMessage callback via SetHandlers re-registration.
	// Since EventDispatcher already registered callbacks, we need to call
	// them directly through the dispatcher's internal handle wrappers.
	// For testing, we create a fresh dispatcher with test handlers and
	// invoke through the registered callbacks.
}

// ============================================================================
// Text message handler tests
// ============================================================================

func TestEventDispatcher_TextMessage(t *testing.T) {
	client := NewWSClient("app-id", "")
	dispatcher := NewEventDispatcher(client)

	var (
		mu          sync.Mutex
		gotUserID   string
		gotContent  string
		gotSessID   string
	)
	dispatcher.OnTextMessage(func(ctx context.Context, userID, content, sessionID string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		gotUserID = userID
		gotContent = content
		gotSessID = sessionID
		return "reply text", nil
	})

	// Fire the message callback directly (simulating WSClient).
	client.onMessage(context.Background(), "user-001", "你好，世界", "sess-abc")

	mu.Lock()
	defer mu.Unlock()
	if gotUserID != "user-001" {
		t.Errorf("expected user-001, got %s", gotUserID)
	}
	if gotContent != "你好，世界" {
		t.Errorf("expected '你好，世界', got %q", gotContent)
	}
	if gotSessID != "sess-abc" {
		t.Errorf("expected sess-abc, got %s", gotSessID)
	}
}

func TestEventDispatcher_TextMessage_NoHandler(t *testing.T) {
	client := NewWSClient("app-id", "")
	_ = NewEventDispatcher(client)
	// Intentionally do NOT set OnTextMessage.

	// Should not panic.
	client.onMessage(context.Background(), "user-001", "hello", "")
}

func TestEventDispatcher_TextMessage_Error(t *testing.T) {
	client := NewWSClient("app-id", "")
	dispatcher := NewEventDispatcher(client)

	handlerCalled := false
	dispatcher.OnTextMessage(func(ctx context.Context, userID, content, sessionID string) (string, error) {
		handlerCalled = true
		return "", errors.New("session not found")
	})

	client.onMessage(context.Background(), "user-001", "hello", "")

	if !handlerCalled {
		t.Error("handler should be called even if it returns an error")
	}
}

// ============================================================================
// Card action handler tests
// ============================================================================

func TestEventDispatcher_CardAction(t *testing.T) {
	client := NewWSClient("app-id", "")
	dispatcher := NewEventDispatcher(client)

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

	cb := &FeishuCardCallback{
		ActionID: "act-001",
		UserID:   "user-002",
		Action:   ActionSwitchSession,
		Value: CardActionValue{
			Action:    ActionSwitchSession,
			SessionID: "sess-xyz",
			UserID:    "user-002",
		},
	}
	client.onCardAction(context.Background(), cb)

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

func TestEventDispatcher_CardAction_NoHandler(t *testing.T) {
	client := NewWSClient("app-id", "")
	_ = NewEventDispatcher(client)

	// Should not panic.
	client.onCardAction(context.Background(), &FeishuCardCallback{
		UserID: "u1",
		Action: ActionListSessions,
	})
}

func TestEventDispatcher_CardAction_Error(t *testing.T) {
	client := NewWSClient("app-id", "")
	dispatcher := NewEventDispatcher(client)

	handlerCalled := false
	dispatcher.OnCardAction(func(ctx context.Context, cb *FeishuCardCallback) error {
		handlerCalled = true
		return errors.New("routing failed")
	})

	client.onCardAction(context.Background(), &FeishuCardCallback{
		UserID: "u1",
		Action: ActionSwitchSession,
	})

	if !handlerCalled {
		t.Error("handler should be called even if it returns an error")
	}
}

// ============================================================================
// Command handler tests
// ============================================================================

func TestEventDispatcher_CommandNew(t *testing.T) {
	client := NewWSClient("app-id", "")
	dispatcher := NewEventDispatcher(client)

	var (
		mu       sync.Mutex
		gotCmd   string
		gotArgs  string
		gotUserID string
	)
	dispatcher.OnCommand(func(ctx context.Context, userID, cmd, args string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		gotCmd = cmd
		gotArgs = args
		gotUserID = userID
		return "session created: " + args, nil
	})

	client.onCommand(context.Background(), "user-001", "/new", "测试会话")

	mu.Lock()
	defer mu.Unlock()
	if gotCmd != "/new" {
		t.Errorf("expected /new, got %s", gotCmd)
	}
	if gotArgs != "测试会话" {
		t.Errorf("expected '测试会话', got %q", gotArgs)
	}
	if gotUserID != "user-001" {
		t.Errorf("expected user-001, got %s", gotUserID)
	}
}

func TestEventDispatcher_CommandList(t *testing.T) {
	client := NewWSClient("app-id", "")
	dispatcher := NewEventDispatcher(client)

	var mu sync.Mutex
	var gotCmd string
	dispatcher.OnCommand(func(ctx context.Context, userID, cmd, args string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		gotCmd = cmd
		return "3 sessions", nil
	})

	client.onCommand(context.Background(), "user-002", "/list", "")

	mu.Lock()
	defer mu.Unlock()
	if gotCmd != "/list" {
		t.Errorf("expected /list, got %s", gotCmd)
	}
}

func TestEventDispatcher_CommandSwitch(t *testing.T) {
	client := NewWSClient("app-id", "")
	dispatcher := NewEventDispatcher(client)

	var mu sync.Mutex
	var gotArgs string
	dispatcher.OnCommand(func(ctx context.Context, userID, cmd, args string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		gotArgs = args
		return "switched to " + args, nil
	})

	client.onCommand(context.Background(), "user-003", "/switch", "sess-abcdef")

	mu.Lock()
	defer mu.Unlock()
	if gotArgs != "sess-abcdef" {
		t.Errorf("expected sess-abcdef, got %q", gotArgs)
	}
}

func TestEventDispatcher_CommandDelete(t *testing.T) {
	client := NewWSClient("app-id", "")
	dispatcher := NewEventDispatcher(client)

	handlerCalled := false
	dispatcher.OnCommand(func(ctx context.Context, userID, cmd, args string) (string, error) {
		handlerCalled = true
		return "deleted", nil
	})

	client.onCommand(context.Background(), "user-004", "/delete", "sess-xyz")

	if !handlerCalled {
		t.Error("command handler should be called for /delete")
	}
}

func TestEventDispatcher_CommandHelp(t *testing.T) {
	client := NewWSClient("app-id", "")
	dispatcher := NewEventDispatcher(client)

	handlerCalled := false
	dispatcher.OnCommand(func(ctx context.Context, userID, cmd, args string) (string, error) {
		handlerCalled = true
		return "/new /list /switch /delete /status /history /help", nil
	})

	client.onCommand(context.Background(), "user-001", "/help", "")

	if !handlerCalled {
		t.Error("command handler should be called for /help")
	}
}

func TestEventDispatcher_CommandStatus(t *testing.T) {
	client := NewWSClient("app-id", "")
	dispatcher := NewEventDispatcher(client)

	handlerCalled := false
	dispatcher.OnCommand(func(ctx context.Context, userID, cmd, args string) (string, error) {
		handlerCalled = true
		return "current session: abcdef", nil
	})

	client.onCommand(context.Background(), "user-005", "/status", "")

	if !handlerCalled {
		t.Error("command handler should be called for /status")
	}
}

func TestEventDispatcher_CommandHistory(t *testing.T) {
	client := NewWSClient("app-id", "")
	dispatcher := NewEventDispatcher(client)

	handlerCalled := false
	dispatcher.OnCommand(func(ctx context.Context, userID, cmd, args string) (string, error) {
		handlerCalled = true
		return "3 messages in session abc", nil
	})

	client.onCommand(context.Background(), "user-006", "/history", "")

	if !handlerCalled {
		t.Error("command handler should be called for /history")
	}
}

func TestEventDispatcher_CommandError(t *testing.T) {
	client := NewWSClient("app-id", "")
	dispatcher := NewEventDispatcher(client)

	handlerCalled := false
	dispatcher.OnCommand(func(ctx context.Context, userID, cmd, args string) (string, error) {
		handlerCalled = true
		return "", errors.New("session limit exceeded")
	})

	client.onCommand(context.Background(), "user-001", "/new", "too-many")

	if !handlerCalled {
		t.Error("command handler should be called even when it returns error")
	}
}

func TestEventDispatcher_CommandFallsThroughToText(t *testing.T) {
	// When no CommandHandler is set, commands should go to TextMessageHandler.
	client := NewWSClient("app-id", "")
	dispatcher := NewEventDispatcher(client)

	var mu sync.Mutex
	var gotContent string
	dispatcher.OnTextMessage(func(ctx context.Context, userID, content, sessionID string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		gotContent = content
		return "", nil
	})
	// Intentionally do NOT set OnCommand.

	client.onCommand(context.Background(), "user-001", "/new", "my session")

	mu.Lock()
	defer mu.Unlock()
	if gotContent != "/new my session" {
		t.Errorf("expected '/new my session', got %q", gotContent)
	}
}

// ============================================================================
// Multiple handler interactions
// ============================================================================

func TestEventDispatcher_AllHandlersRegistered(t *testing.T) {
	client := NewWSClient("app-id", "")
	dispatcher := NewEventDispatcher(client)

	var mu sync.Mutex
	textCalled := false
	cardCalled := false
	cmdCalled := false

	dispatcher.OnTextMessage(func(ctx context.Context, userID, content, sessionID string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		textCalled = true
		return "text reply", nil
	})
	dispatcher.OnCardAction(func(ctx context.Context, cb *FeishuCardCallback) error {
		mu.Lock()
		defer mu.Unlock()
		cardCalled = true
		return nil
	})
	dispatcher.OnCommand(func(ctx context.Context, userID, cmd, args string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		cmdCalled = true
		return "cmd reply", nil
	})

	// Fire all three event types.
	client.onMessage(context.Background(), "u1", "hello", "")
	client.onCardAction(context.Background(), &FeishuCardCallback{UserID: "u1", Action: ActionListSessions})
	client.onCommand(context.Background(), "u1", "/status", "")

	mu.Lock()
	defer mu.Unlock()
	if !textCalled {
		t.Error("text handler should be called")
	}
	if !cardCalled {
		t.Error("card handler should be called")
	}
	if !cmdCalled {
		t.Error("command handler should be called")
	}
}

// ============================================================================
// ParseCommand tests
// ============================================================================

func TestParseCommand_New(t *testing.T) {
	cmd := ParseCommand("/new 测试会话")
	if cmd.Type != CmdNew {
		t.Errorf("expected CmdNew, got %s", cmd.Type)
	}
	if cmd.Args != "测试会话" {
		t.Errorf("expected '测试会话', got %q", cmd.Args)
	}
	if !cmd.IsCommand {
		t.Error("expected IsCommand=true")
	}
}

func TestParseCommand_NewNoArgs(t *testing.T) {
	cmd := ParseCommand("/new")
	if cmd.Type != CmdNew {
		t.Errorf("expected CmdNew, got %s", cmd.Type)
	}
	if cmd.Args != "" {
		t.Errorf("expected empty args, got %q", cmd.Args)
	}
}

func TestParseCommand_List(t *testing.T) {
	cmd := ParseCommand("/list")
	if cmd.Type != CmdList {
		t.Errorf("expected CmdList, got %s", cmd.Type)
	}
}

func TestParseCommand_Switch(t *testing.T) {
	cmd := ParseCommand("/switch sess-abcdef1234567890")
	if cmd.Type != CmdSwitch {
		t.Errorf("expected CmdSwitch, got %s", cmd.Type)
	}
	if cmd.Args != "sess-abcdef1234567890" {
		t.Errorf("expected sess ID, got %q", cmd.Args)
	}
}

func TestParseCommand_Delete(t *testing.T) {
	cmd := ParseCommand("/delete sess-xyz")
	if cmd.Type != CmdDelete {
		t.Errorf("expected CmdDelete, got %s", cmd.Type)
	}
	if cmd.Args != "sess-xyz" {
		t.Errorf("expected sess-xyz, got %q", cmd.Args)
	}
}

func TestParseCommand_Status(t *testing.T) {
	cmd := ParseCommand("/status")
	if cmd.Type != CmdStatus {
		t.Errorf("expected CmdStatus, got %s", cmd.Type)
	}
}

func TestParseCommand_Help(t *testing.T) {
	cmd := ParseCommand("/help")
	if cmd.Type != CmdHelp {
		t.Errorf("expected CmdHelp, got %s", cmd.Type)
	}
}

func TestParseCommand_History(t *testing.T) {
	cmd := ParseCommand("/history")
	if cmd.Type != CmdHistory {
		t.Errorf("expected CmdHistory, got %s", cmd.Type)
	}
}

func TestParseCommand_Unknown(t *testing.T) {
	cmd := ParseCommand("/foobar arg1")
	if cmd.Type != CmdUnknown {
		t.Errorf("expected CmdUnknown, got %s", cmd.Type)
	}
	if !cmd.IsCommand {
		t.Error("unknown commands should still be IsCommand=true")
	}
}

func TestParseCommand_NotACommand(t *testing.T) {
	cmd := ParseCommand("你好，帮我写代码")
	if cmd.IsCommand {
		t.Error("plain text should not be a command")
	}
	if cmd.RawText != "你好，帮我写代码" {
		t.Errorf("expected raw text preserved, got %q", cmd.RawText)
	}
}

func TestParseCommand_WhitespacePrefix(t *testing.T) {
	cmd := ParseCommand("  /list  ")
	if !cmd.IsCommand {
		t.Error("trimmed /list should be a command")
	}
	if cmd.Type != CmdList {
		t.Errorf("expected CmdList, got %s", cmd.Type)
	}
}

func TestParseCommand_CaseInsensitive(t *testing.T) {
	cmd := ParseCommand("/LiSt")
	if cmd.Type != CmdList {
		t.Errorf("expected CmdList (case-insensitive), got %s", cmd.Type)
	}
}

func TestParseCommand_ArgsWithSpaces(t *testing.T) {
	cmd := ParseCommand("/new My New Session Name")
	if cmd.Type != CmdNew {
		t.Errorf("expected CmdNew, got %s", cmd.Type)
	}
	if cmd.Args != "My New Session Name" {
		t.Errorf("expected full args, got %q", cmd.Args)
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
	if cb.UserID != "u1" {
		t.Errorf("expected u1, got %s", cb.UserID)
	}
}

// ============================================================================
// SetHandlers registration test
// ============================================================================

func TestNewEventDispatcher_RegistersHandlers(t *testing.T) {
	client := NewWSClient("app-id", "")
	dispatcher := NewEventDispatcher(client)

	var mu sync.Mutex
	messageCalled := false
	cardCalled := false
	cmdCalled := false

	dispatcher.OnTextMessage(func(ctx context.Context, userID, content, sessionID string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		messageCalled = true
		return "", nil
	})
	dispatcher.OnCardAction(func(ctx context.Context, cb *FeishuCardCallback) error {
		mu.Lock()
		defer mu.Unlock()
		cardCalled = true
		return nil
	})
	dispatcher.OnCommand(func(ctx context.Context, userID, cmd, args string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		cmdCalled = true
		return "", nil
	})

	// Verify the WSClient callbacks are wired by invoking them.
	client.onMessage(context.Background(), "u1", "hello", "")
	client.onCardAction(context.Background(), &FeishuCardCallback{UserID: "u1", Action: ActionListSessions})
	client.onCommand(context.Background(), "u1", "/status", "")

	mu.Lock()
	defer mu.Unlock()
	if !messageCalled {
		t.Error("onMessage should be wired to dispatcher")
	}
	if !cardCalled {
		t.Error("onCardAction should be wired to dispatcher")
	}
	if !cmdCalled {
		t.Error("onCommand should be wired to dispatcher")
	}
}
