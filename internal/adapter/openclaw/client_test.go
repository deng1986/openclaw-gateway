package openclaw

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"gateway/internal/session"
)

func TestMockClient_Forward_Echo(t *testing.T) {
	client := NewMockClient()

	resp, err := client.Forward(context.Background(), "http://inst-1:8080", nil, "你好")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Content != "Echo: 你好" {
		t.Errorf("expected 'Echo: 你好', got %q", resp.Content)
	}
	if resp.InstanceID != "http://inst-1:8080" {
		t.Errorf("expected instance ID, got %s", resp.InstanceID)
	}
	if resp.TokenCount == 0 {
		t.Error("expected non-zero token count")
	}
	if resp.Time.IsZero() {
		t.Error("expected non-zero timestamp")
	}

	// Verify recording.
	if client.MessageCount() != 1 {
		t.Errorf("expected 1 recorded message, got %d", client.MessageCount())
	}
	last := client.LastMessage()
	if last == nil {
		t.Fatal("expected a recorded message")
	}
	if last.UserMessage != "你好" {
		t.Errorf("expected '你好', got %q", last.UserMessage)
	}
	if last.InstanceURL != "http://inst-1:8080" {
		t.Errorf("expected inst-1 URL, got %s", last.InstanceURL)
	}
}

func TestMockClient_Forward_FixedMode(t *testing.T) {
	client := NewMockClient()
	client.SetResponseMode("fixed", "这是一条固定回复", nil)

	resp, err := client.Forward(context.Background(), "http://inst-2:8080", nil, "任意消息")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Content != "这是一条固定回复" {
		t.Errorf("expected fixed response, got %q", resp.Content)
	}
}

func TestMockClient_Forward_ErrorMode(t *testing.T) {
	client := NewMockClient()
	client.SetResponseMode("error", "", errors.New("openclaw unreachable"))

	_, err := client.Forward(context.Background(), "http://inst-3:8080", nil, "msg")
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if err.Error() != "openclaw unreachable" {
		t.Errorf("expected 'openclaw unreachable', got %q", err.Error())
	}
	// Verify it was still recorded.
	if client.MessageCount() != 1 {
		t.Errorf("expected 1 recorded message (even on error), got %d", client.MessageCount())
	}
}

func TestMockClient_Forward_WithHistory(t *testing.T) {
	client := NewMockClient()

	history := []session.Message{
		{Content: "之前的问题", Role: "user"},
		{Content: "之前的回答", Role: "assistant"},
	}

	resp, err := client.Forward(context.Background(), "http://inst-1:8080", history, "新问题")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Content != "Echo: 新问题" {
		t.Errorf("expected 'Echo: 新问题', got %q", resp.Content)
	}

	last := client.LastMessage()
	if last.HistoryLen != 2 {
		t.Errorf("expected history length 2, got %d", last.HistoryLen)
	}
}

func TestMockClient_Forward_RecordMultiple(t *testing.T) {
	client := NewMockClient()

	messages := []string{"msg1", "msg2", "msg3"}
	for _, msg := range messages {
		_, err := client.Forward(context.Background(), "http://inst-1:8080", nil, msg)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	}

	if client.MessageCount() != 3 {
		t.Errorf("expected 3 messages, got %d", client.MessageCount())
	}

	all := client.Messages()
	for i, m := range all {
		if m.UserMessage != messages[i] {
			t.Errorf("messages[%d].UserMessage = %q, want %q", i, m.UserMessage, messages[i])
		}
	}
}

func TestMarshalResponse_Roundtrip(t *testing.T) {
	original := &Response{
		Content:    "你好，这是回复",
		TokenCount: 5,
		InstanceID: "http://inst-1:8080",
	}

	raw, err := MarshalResponse(original)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	parsed, err := UnmarshalResponse([]byte(raw))
	if err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	if parsed.Content != original.Content {
		t.Errorf("content mismatch: %q vs %q", parsed.Content, original.Content)
	}
	if parsed.TokenCount != original.TokenCount {
		t.Errorf("token count mismatch: %d vs %d", parsed.TokenCount, original.TokenCount)
	}
	if parsed.InstanceID != original.InstanceID {
		t.Errorf("instance ID mismatch: %s vs %s", parsed.InstanceID, original.InstanceID)
	}
}

func TestUnmarshalResponse_InvalidJSON(t *testing.T) {
	_, err := UnmarshalResponse([]byte(`not json`))
	if err == nil {
		t.Fatal("expected error for invalid JSON")
	}
}

func TestMarshalResponse_UsesJSONRawMessage(t *testing.T) {
	resp := &Response{
		Content:    "test",
		TokenCount: 1,
		InstanceID: "inst-1",
	}

	raw, err := MarshalResponse(resp)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	// Verify it's valid JSON by checking it can be unmarshaled generically.
	var generic map[string]interface{}
	if err := json.Unmarshal(raw, &generic); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if generic["content"] != "test" {
		t.Errorf("expected content=test, got %v", generic["content"])
	}
}
