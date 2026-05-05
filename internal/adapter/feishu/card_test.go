package feishu

import (
	"bytes"
	"context"
	"encoding/json"
	"io/ioutil"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// ============================================================================
// Card builder tests
// ============================================================================

func TestBuildSessionListCard_Empty(t *testing.T) {
	card := BuildSessionListCard("user-001", nil)
	verifyCard(t, card, "📋 我的会话")

	// Should contain "新建会话" button since no sessions exist.
	if !strings.Contains(string(card), string(ActionNewSession)) {
		t.Error("empty session list card should contain a create button")
	}
}

func TestBuildSessionListCard_WithSessions(t *testing.T) {
	sessions := []SessionCardItem{
		{ID: "sess-001", Name: "日常问答", CreatedAt: "2026-05-04", IsActive: true},
		{ID: "sess-002", Name: "编程助手", CreatedAt: "2026-05-03", IsActive: false},
	}
	card := BuildSessionListCard("user-001", sessions)
	verifyCard(t, card, "📋 我的会话")

	raw := string(card)
	// Should list both session names.
	if !strings.Contains(raw, "日常问答") {
		t.Error("card should contain session name '日常问答'")
	}
	if !strings.Contains(raw, "编程助手") {
		t.Error("card should contain session name '编程助手'")
	}
	// Should have switch button values.
	if !strings.Contains(raw, string(ActionSwitchSession)) {
		t.Error("card should contain switch session actions")
	}
	if !strings.Contains(raw, string(ActionNewSession)) {
		t.Error("card should contain new session action")
	}
	// Active session should have a marker.
	if !strings.Contains(raw, "✅") {
		t.Error("active session should be marked")
	}
}

func TestBuildSessionCreateCard(t *testing.T) {
	card := BuildSessionCreateCard("user-001")
	verifyCard(t, card, "✨ 新建会话")

	raw := string(card)
	if !strings.Contains(raw, string(ActionNewSession)) {
		t.Error("create card should have new session action")
	}
	if !strings.Contains(raw, string(ActionListSessions)) {
		t.Error("create card should have back-to-list action")
	}
}

func TestBuildSessionActiveCard(t *testing.T) {
	sess := SessionCardItem{
		ID:        "abcdef1234567890",
		Name:      "编程助手",
		CreatedAt: "2026-05-04",
		IsActive:  true,
	}
	card := BuildSessionActiveCard("user-001", sess)
	verifyCard(t, card, "✅ 当前会话")

	raw := string(card)
	if !strings.Contains(raw, "编程助手") {
		t.Error("active card should contain session name")
	}
	if !strings.Contains(raw, "abcdef12") { // truncated ID
		t.Error("active card should contain truncated session ID")
	}
	if !strings.Contains(raw, string(ActionDeleteSession)) {
		t.Error("active card should have delete action")
	}
	if !strings.Contains(raw, string(ActionListSessions)) {
		t.Error("active card should have back-to-list action")
	}
}

func TestBuildSessionDeletedCard(t *testing.T) {
	card := BuildSessionDeletedCard("user-001", "测试会话")
	verifyCard(t, card, "🗑 会话已删除")

	raw := string(card)
	if !strings.Contains(raw, "测试会话") {
		t.Error("deleted card should contain session name")
	}
	if !strings.Contains(raw, string(ActionListSessions)) {
		t.Error("deleted card should have back-to-list action")
	}
}

func TestBuildErrorCard(t *testing.T) {
	card := BuildErrorCard("user-001", "something went wrong")
	verifyCard(t, card, "⚠️ 出错了")

	raw := string(card)
	if !strings.Contains(raw, "something went wrong") {
		t.Error("error card should contain the error message")
	}
	if !strings.Contains(raw, string(ActionListSessions)) {
		t.Error("error card should have back-to-list action")
	}
}

// ============================================================================
// Card callback parsing tests
// ============================================================================

func TestParseCardCallback_SwitchSession(t *testing.T) {
	payload := []byte(`{
		"user_id": "user-001",
		"action": {
			"value": "{\"action\":\"switch_session\",\"session_id\":\"sess-abc\",\"user_id\":\"user-001\"}"
		}
	}`)

	cb, err := ParseCardCallback(payload)
	if err != nil {
		t.Fatalf("unexpected parse error: %v", err)
	}
	if cb.UserID != "user-001" {
		t.Errorf("expected user-001, got %s", cb.UserID)
	}
	if cb.Action != ActionSwitchSession {
		t.Errorf("expected switch_session, got %s", cb.Action)
	}
	if cb.Value.SessionID != "sess-abc" {
		t.Errorf("expected sess-abc, got %s", cb.Value.SessionID)
	}
}

func TestParseCardCallback_NewSession(t *testing.T) {
	payload := []byte(`{
		"user_id": "user-002",
		"action": {
			"value": "{\"action\":\"new_session\",\"user_id\":\"user-002\"}"
		}
	}`)

	cb, err := ParseCardCallback(payload)
	if err != nil {
		t.Fatalf("unexpected parse error: %v", err)
	}
	if cb.Action != ActionNewSession {
		t.Errorf("expected new_session, got %s", cb.Action)
	}
}

func TestParseCardCallback_DeleteSession(t *testing.T) {
	payload := []byte(`{
		"open_id": "ou-abc",
		"action": {
			"value": "{\"action\":\"delete_session\",\"session_id\":\"sess-del\",\"user_id\":\"user-003\"}"
		}
	}`)

	cb, err := ParseCardCallback(payload)
	if err != nil {
		t.Fatalf("unexpected parse error: %v", err)
	}
	if cb.Action != ActionDeleteSession {
		t.Errorf("expected delete_session, got %s", cb.Action)
	}
	// open_id fallback when user_id is empty.
	if cb.UserID != "ou-abc" {
		t.Errorf("expected ou-abc (open_id fallback), got %s", cb.UserID)
	}
}

func TestParseCardCallback_InvalidJSON(t *testing.T) {
	_, err := ParseCardCallback([]byte(`not json`))
	if err == nil {
		t.Fatal("expected error for invalid JSON")
	}
}

func TestParseCardCallback_EmptyAction(t *testing.T) {
	payload := []byte(`{"user_id": "u1", "action": {"value": "{}"}}`)
	cb, err := ParseCardCallback(payload)
	if err != nil {
		t.Fatalf("unexpected parse error: %v", err)
	}
	if cb.Action != "" {
		t.Errorf("expected empty action, got %s", cb.Action)
	}
}

// ============================================================================
// Mock adapter integration tests
// ============================================================================

func TestMockAdapter_SendCard(t *testing.T) {
	m := NewMock()
	card := BuildSessionListCard("user-001", nil)

	cardID, err := m.SendCard(nil, "user-001", card)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cardID != "card-1" {
		t.Errorf("expected card-1, got %s", cardID)
	}
	if len(m.SentCards) != 1 {
		t.Errorf("expected 1 sent card, got %d", len(m.SentCards))
	}
}

func TestMockAdapter_UpdateCard(t *testing.T) {
	m := NewMock()
	card, _ := m.SendCard(nil, "user-001", BuildSessionListCard("user-001", nil))

	err := m.UpdateCard(nil, card, BuildSessionActiveCard("user-001",
		SessionCardItem{ID: "s-1", Name: "test"}), "replace")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(m.UpdatedCards[card]) != 1 {
		t.Errorf("expected 1 update, got %d", len(m.UpdatedCards[card]))
	}
}

func TestMockAdapter_HandleCardAction_Flow(t *testing.T) {
	m := NewMock()

	// Simulate a Feishu card action callback for switching session.
	callbackBody := []byte(`{
		"user_id": "user-001",
		"action": {
			"value": "{\"action\":\"switch_session\",\"session_id\":\"sess-abc\",\"user_id\":\"user-001\"}"
		}
	}`)

	req := httptest.NewRequest(http.MethodPost, "/api/feishu/callback",
		ioutil.NopCloser(bytes.NewReader(callbackBody)))
	req.ContentLength = int64(len(callbackBody))
	w := httptest.NewRecorder()

	// onAction simulates the business logic: returns an active card.
	m.HandleCardAction(w, req, func(ctx context.Context, cb *FeishuCardCallback) (*CardResponse, error) {
		if cb.Action != ActionSwitchSession {
			t.Errorf("expected switch_session action, got %s", cb.Action)
		}
		card := BuildSessionActiveCard(cb.UserID, SessionCardItem{
			ID:   cb.Value.SessionID,
			Name: "测试会话",
		})
		return &CardResponse{
			Card:       card,
			UpdateMode: "replace",
		}, nil
	})

	// Verify ACK was sent.
	if w.Code != http.StatusOK {
		t.Errorf("expected 200 ACK, got %d", w.Code)
	}
	// Verify card was sent.
	if len(m.SentCards) == 0 {
		t.Error("expected a card to be sent after action")
	}
}

func TestMockAdapter_HandleCardAction_Error(t *testing.T) {
	m := NewMock()

	callbackBody := []byte(`{
		"user_id": "user-001",
		"action": {
			"value": "{\"action\":\"delete_session\",\"session_id\":\"sess-abc\",\"user_id\":\"user-001\"}"
		}
	}`)

	req := httptest.NewRequest(http.MethodPost, "/api/feishu/callback",
		ioutil.NopCloser(bytes.NewReader(callbackBody)))
	req.ContentLength = int64(len(callbackBody))
	w := httptest.NewRecorder()

	// onAction returns an error — should result in an error card being sent.
	errorCalled := false
	m.HandleCardAction(w, req, func(ctx context.Context, cb *FeishuCardCallback) (*CardResponse, error) {
		errorCalled = true
		return nil, &testError{"session not found"}
	})

	if !errorCalled {
		t.Error("expected error handler to be called")
	}
	// After error, an error card should have been sent.
	if len(m.SentCards) == 0 {
		t.Error("expected an error card to be sent")
	}
	// ACK should still be 200.
	if w.Code != http.StatusOK {
		t.Errorf("expected 200 ACK even on error, got %d", w.Code)
	}
}

// ============================================================================
// Card action value marshaling tests
// ============================================================================

// ---- URL verification tests ----

func TestHandleURLVerification(t *testing.T) {
	// Simulate Feishu callback URL verification challenge.
	payload := []byte(`{"type":"url_verification","challenge":"abc123xyz","token":"verify-token"}`)

	req := httptest.NewRequest(http.MethodPost, "/api/feishu/callback",
		ioutil.NopCloser(bytes.NewReader(payload)))
	req.ContentLength = int64(len(payload))
	w := httptest.NewRecorder()

	m := NewMock()
	// HandleCardAction should detect url_verification and respond with challenge.
	m.HandleCardAction(w, req, func(ctx context.Context, cb *FeishuCardCallback) (*CardResponse, error) {
		t.Error("onAction should not be called for url_verification")
		return nil, nil
	})

	if w.Code != http.StatusOK {
		t.Errorf("expected 200 for url_verification, got %d", w.Code)
	}

	var resp struct {
		Challenge string `json:"challenge"`
	}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("invalid JSON response: %v", err)
	}
	if resp.Challenge != "abc123xyz" {
		t.Errorf("expected challenge 'abc123xyz', got %q", resp.Challenge)
	}
}

func TestHandleURLVerification_EmptyBody(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/feishu/callback", nil)
	w := httptest.NewRecorder()

	m := NewMock()
	m.HandleCardAction(w, req, func(ctx context.Context, cb *FeishuCardCallback) (*CardResponse, error) {
		return nil, nil
	})

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400 for empty body, got %d", w.Code)
	}
}

func TestDetectEventType(t *testing.T) {
	tests := []struct {
		body     string
		expected string
	}{
		{`{"type":"url_verification","challenge":"x"}`, "url_verification"},
		{`{"type":"card.action.trigger","action":{}}`, "card.action.trigger"},
		{`{}`, ""},
		{`not json`, ""},
		{``, ""},
	}
	for _, tc := range tests {
		got := detectEventType([]byte(tc.body))
		if got != tc.expected {
			t.Errorf("detectEventType(%s) = %q, want %q", tc.body, got, tc.expected)
		}
	}
}

func TestMustMarshalActionValue_Roundtrip(t *testing.T) {
	v := CardActionValue{
		Action:    ActionSwitchSession,
		SessionID: "sess-123",
		UserID:    "user-456",
	}
	encoded := mustMarshalActionValue(v)

	// Properly escape the encoded value as a JSON string before embedding.
	escapedValue, err := json.Marshal(encoded)
	if err != nil {
		t.Fatalf("marshal encoded value: %v", err)
	}

	// Build payload with properly escaped action value (no raw string interpolation).
	payload := []byte(`{"user_id":"user-456","action":{"value":` + string(escapedValue) + `}}`)
	cb, err := ParseCardCallback(payload)
	if err != nil {
		t.Fatalf("roundtrip parse error: %v (payload: %s)", err, string(payload))
	}
	if cb.Action != ActionSwitchSession {
		t.Errorf("roundtrip: expected switch_session, got %s", cb.Action)
	}
	if cb.Value.SessionID != "sess-123" {
		t.Errorf("roundtrip: expected sess-123, got %s", cb.Value.SessionID)
	}
	if cb.Value.UserID != "user-456" {
		t.Errorf("roundtrip: expected user-456, got %s", cb.Value.UserID)
	}
}

// ============================================================================
// DetectEventType tests (V1 + V2 format support)
// ============================================================================

func TestDetectEventType_V2Format(t *testing.T) {
	body := `{
		"schema": "2.0",
		"header": {
			"event_id": "evt-001",
			"event_type": "im.message.receive_v1",
			"token": "xxx"
		},
		"event": {}
	}`
	got := DetectEventType([]byte(body))
	if got != "im.message.receive_v1" {
		t.Errorf("expected im.message.receive_v1, got %q", got)
	}
}

func TestDetectEventType_V1Format(t *testing.T) {
	body := `{"type":"url_verification","challenge":"xxx","token":"yyy"}`
	got := DetectEventType([]byte(body))
	if got != "url_verification" {
		t.Errorf("expected url_verification, got %q", got)
	}
}

func TestDetectEventType_V1EventCallback(t *testing.T) {
	body := `{"type":"event_callback","event":{}}`
	got := DetectEventType([]byte(body))
	if got != "event_callback" {
		t.Errorf("expected event_callback, got %q", got)
	}
}

func TestDetectEventType_NoMatch(t *testing.T) {
	body := `{"user_id":"u1","action":{"value":"{}"}}`
	got := DetectEventType([]byte(body))
	if got != "" {
		t.Errorf("expected empty, got %q", got)
	}
}

func TestDetectEventType_InvalidJSON(t *testing.T) {
	got := DetectEventType([]byte(`{not json`))
	if got != "" {
		t.Errorf("expected empty for invalid JSON, got %q", got)
	}
}

// ============================================================================
// ParseMessageEvent tests
// ============================================================================

func TestParseMessageEvent_Valid(t *testing.T) {
	body := []byte(`{
		"schema": "2.0",
		"header": {"event_type": "im.message.receive_v1"},
		"event": {
			"sender": {
				"sender_id": {
					"user_id": "user-abc",
					"open_id": "ou-xyz"
				}
			},
			"message": {
				"message_id": "msg-001",
				"chat_id": "chat-002",
				"content": "{\"text\":\"你好，世界\"}"
			}
		}
	}`)

	ev, err := ParseMessageEvent(body)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ev.UserID != "user-abc" {
		t.Errorf("expected user-abc, got %s", ev.UserID)
	}
	if ev.Content != "你好，世界" {
		t.Errorf("expected '你好，世界', got %q", ev.Content)
	}
	if ev.MessageID != "msg-001" {
		t.Errorf("expected msg-001, got %s", ev.MessageID)
	}
	if ev.ChatID != "chat-002" {
		t.Errorf("expected chat-002, got %s", ev.ChatID)
	}
}

func TestParseMessageEvent_OpenIDFallback(t *testing.T) {
	body := []byte(`{
		"schema": "2.0",
		"header": {"event_type": "im.message.receive_v1"},
		"event": {
			"sender": {
				"sender_id": {
					"open_id": "ou-fallback"
				}
			},
			"message": {
				"message_id": "msg-002",
				"chat_id": "chat-003",
				"content": "{\"text\":\"hello\"}"
			}
		}
	}`)

	ev, err := ParseMessageEvent(body)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ev.UserID != "ou-fallback" {
		t.Errorf("expected ou-fallback, got %s", ev.UserID)
	}
}

func TestParseMessageEvent_NoUserID(t *testing.T) {
	body := []byte(`{
		"schema": "2.0",
		"header": {"event_type": "im.message.receive_v1"},
		"event": {
			"sender": {"sender_id": {}},
			"message": {
				"message_id": "msg-003",
				"chat_id": "chat-004",
				"content": "{\"text\":\"hi\"}"
			}
		}
	}`)

	_, err := ParseMessageEvent(body)
	if err == nil {
		t.Error("expected error when no user_id or open_id")
	}
}

func TestParseMessageEvent_InvalidJSON(t *testing.T) {
	_, err := ParseMessageEvent([]byte(`{not json`))
	if err == nil {
		t.Error("expected error for invalid JSON")
	}
}

func TestParseMessageEvent_InvalidContentJSON(t *testing.T) {
	body := []byte(`{
		"schema": "2.0",
		"header": {"event_type": "im.message.receive_v1"},
		"event": {
			"sender": {"sender_id": {"user_id": "u1"}},
			"message": {
				"message_id": "msg-004",
				"chat_id": "chat-005",
				"content": "{not json}"
			}
		}
	}`)

	_, err := ParseMessageEvent(body)
	if err == nil {
		t.Error("expected error for invalid content JSON")
	}
}

func TestParseMessageEvent_CommandText(t *testing.T) {
	body := []byte(`{
		"schema": "2.0",
		"header": {"event_type": "im.message.receive_v1"},
		"event": {
			"sender": {"sender_id": {"user_id": "user-cmd"}},
			"message": {
				"message_id": "msg-005",
				"chat_id": "chat-006",
				"content": "{\"text\":\"/new 测试会话\"}"
			}
		}
	}`)

	ev, err := ParseMessageEvent(body)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ev.Content != "/new 测试会话" {
		t.Errorf("expected '/new 测试会话', got %q", ev.Content)
	}
}

// ============================================================================
// Helpers
// ============================================================================

type testError struct{ msg string }

func (e *testError) Error() string { return e.msg }

// verifyCard checks that a card JSON is valid and has the expected header title.
func verifyCard(t *testing.T, card json.RawMessage, expectedTitle string) {
	t.Helper()

	var c struct {
		MsgType string `json:"msg_type"`
		Card    struct {
			Header *struct {
				Title struct {
					Content string `json:"content"`
				} `json:"title"`
			} `json:"header"`
			Elements []json.RawMessage `json:"elements"`
		} `json:"card"`
	}
	if err := json.Unmarshal(card, &c); err != nil {
		t.Fatalf("invalid card JSON: %v", err)
	}
	if c.MsgType != "interactive" {
		t.Errorf("expected msg_type=interactive, got %s", c.MsgType)
	}
	if c.Card.Header == nil {
		t.Fatal("card should have a header")
	}
	if c.Card.Header.Title.Content != expectedTitle {
		t.Errorf("expected title %q, got %q", expectedTitle, c.Card.Header.Title.Content)
	}
	if len(c.Card.Elements) == 0 {
		t.Error("card should have at least one element")
	}
}
