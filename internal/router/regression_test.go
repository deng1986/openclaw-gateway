package router

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"gateway/internal/session"
)

// ---- Full session lifecycle regression test ----

// fullMockStore implements all storage interfaces for the regression test.
type fullMockStore struct {
	mu       sync.Mutex
	sessions map[string]*session.Session
	messages map[string][]session.Message // sessionID → messages
	bindings map[string]string

	// Error injection.
	saveMsgErr    error
	getHistoryErr error
	createSessErr error
	getSessErr    error
	listSessErr   error
	deleteSessErr error
	bindErr       error
	lookupErr     error
	unbindErr     error
	listErr       error
}

func newFullMockStore() *fullMockStore {
	return &fullMockStore{
		sessions: make(map[string]*session.Session),
		messages: make(map[string][]session.Message),
		bindings: make(map[string]string),
	}
}

// ---- MessageStore ----

func (m *fullMockStore) SaveMessage(ctx context.Context, msg *session.Message) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.saveMsgErr != nil {
		return "", m.saveMsgErr
	}
	msg.ID = fmt.Sprintf("msg-%d", len(m.messages[msg.SessionID])+1)
	msg.TokenCount = session.EstimateTokens(msg.Content)
	m.messages[msg.SessionID] = append(m.messages[msg.SessionID], *msg)
	return msg.ID, nil
}

func (m *fullMockStore) GetHistory(ctx context.Context, sessionID string, maxTokens int) ([]session.Message, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.getHistoryErr != nil {
		return nil, false, m.getHistoryErr
	}
	msgs := m.messages[sessionID]
	if msgs == nil {
		return []session.Message{}, false, nil
	}
	// Token-aware truncation (oldest first).
	var selected []session.Message
	var total int
	for _, msg := range msgs {
		total += msg.TokenCount
		if total > maxTokens && len(selected) > 0 {
			return selected, true, nil
		}
		selected = append(selected, msg)
	}
	return selected, false, nil
}

// ---- SessionStore ----

func (m *fullMockStore) CreateSession(ctx context.Context, sess *session.Session) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.createSessErr != nil {
		return m.createSessErr
	}
	sess.ID = fmt.Sprintf("sess-%d", len(m.sessions)+1)
	copy := *sess
	m.sessions[sess.ID] = &copy
	return nil
}

func (m *fullMockStore) GetSession(ctx context.Context, sessionID string) (*session.Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.getSessErr != nil {
		return nil, m.getSessErr
	}
	s, ok := m.sessions[sessionID]
	if !ok {
		return nil, nil
	}
	return s, nil
}

func (m *fullMockStore) ListSessions(ctx context.Context, userID string) ([]session.Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.listSessErr != nil {
		return nil, m.listSessErr
	}
	var result []session.Session
	for _, s := range m.sessions {
		if s.UserID == userID {
			result = append(result, *s)
		}
	}
	return result, nil
}

func (m *fullMockStore) DeleteSession(ctx context.Context, sessionID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.deleteSessErr != nil {
		return m.deleteSessErr
	}
	delete(m.sessions, sessionID)
	delete(m.messages, sessionID)
	delete(m.bindings, sessionID)
	return nil
}

// ---- RouteStore ----

func (m *fullMockStore) Bind(ctx context.Context, sessionID, instanceID string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.bindErr != nil {
		return false, m.bindErr
	}
	if _, exists := m.bindings[sessionID]; exists {
		return false, nil // already bound, first-writer wins
	}
	m.bindings[sessionID] = instanceID
	return true, nil
}

func (m *fullMockStore) Lookup(ctx context.Context, sessionID string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.lookupErr != nil {
		return "", m.lookupErr
	}
	return m.bindings[sessionID], nil
}

func (m *fullMockStore) Unbind(ctx context.Context, sessionID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.unbindErr != nil {
		return m.unbindErr
	}
	delete(m.bindings, sessionID)
	return nil
}

func (m *fullMockStore) ListBindings(ctx context.Context) (map[string]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.listErr != nil {
		return nil, m.listErr
	}
	result := make(map[string]string)
	for k, v := range m.bindings {
		result[k] = v
	}
	return result, nil
}

// ---- Test ----

// TestFullSessionLifecycle exercises the complete session lifecycle:
//
//	create session → route → send messages → get history → delete session
//
// This is the regression test ensuring all storage interfaces work
// together correctly.
func TestFullSessionLifecycle(t *testing.T) {
	store := newFullMockStore()
	ip := newMockInstancePool([]string{"inst-001", "inst-002"})
	r := New(store, ip)
	ctx := context.Background()
	userID := "user-regression"

	// 1. Create session.
	sess := &session.Session{
		UserID: userID,
		Name:   "回归测试",
	}
	if err := store.CreateSession(ctx, sess); err != nil {
		t.Fatalf("create session: %v", err)
	}
	if sess.ID == "" {
		t.Fatal("session ID not assigned")
	}
	t.Logf("created session: %s (%s)", sess.ID, sess.Name)

	// 2. Route session to an instance.
	instanceID, err := r.Route(ctx, sess.ID)
	if err != nil {
		t.Fatalf("route session: %v", err)
	}
	if instanceID == "" {
		t.Fatal("expected instance ID, got empty")
	}
	t.Logf("routed session %s → instance %s", sess.ID, instanceID)

	// Verify route affinity: repeated call returns same instance.
	instanceID2, err := r.Route(ctx, sess.ID)
	if err != nil {
		t.Fatalf("route session (affinity): %v", err)
	}
	if instanceID2 != instanceID {
		t.Errorf("route affinity violated: %s → %s", instanceID, instanceID2)
	}

	// 3. Send messages.
	messages := []string{
		"第一条消息：你好",
		"第二条消息：帮我分析这段代码",
		"第三条消息：谢谢",
	}
	for i, content := range messages {
		msg := &session.Message{
			SessionID: sess.ID,
			UserID:    userID,
			Role:      "user",
			Content:   content,
		}
		msgID, err := store.SaveMessage(ctx, msg)
		if err != nil {
			t.Fatalf("save message %d: %v", i, err)
		}
		if msgID == "" {
			t.Errorf("message %d: ID not assigned", i)
		}
		t.Logf("saved message: %s = %q", msgID, content)
	}

	// 4. Get history.
	history, truncated, err := store.GetHistory(ctx, sess.ID, 100)
	if err != nil {
		t.Fatalf("get history: %v", err)
	}
	if truncated {
		t.Error("history should not be truncated for 3 short messages")
	}
	if len(history) != 3 {
		t.Errorf("expected 3 messages, got %d", len(history))
	}
	// Messages should be in chronological order (oldest first).
	if history[0].Content != messages[0] {
		t.Errorf("history[0] = %q, want %q", history[0].Content, messages[0])
	}
	if history[2].Content != messages[2] {
		t.Errorf("history[2] = %q, want %q", history[2].Content, messages[2])
	}
	t.Logf("history: %d messages, truncated=%v", len(history), truncated)

	// 5. List sessions for the user.
	sessions, err := store.ListSessions(ctx, userID)
	if err != nil {
		t.Fatalf("list sessions: %v", err)
	}
	if len(sessions) != 1 {
		t.Errorf("expected 1 session, got %d", len(sessions))
	}
	if sessions[0].ID != sess.ID {
		t.Errorf("listed session ID mismatch: %s vs %s", sessions[0].ID, sess.ID)
	}

	// 6. Unbind and delete session.
	if err := store.Unbind(ctx, sess.ID); err != nil {
		t.Fatalf("unbind: %v", err)
	}
	if err := store.DeleteSession(ctx, sess.ID); err != nil {
		t.Fatalf("delete session: %v", err)
	}

	// Verify deletion.
	deleted, err := store.GetSession(ctx, sess.ID)
	if err != nil {
		t.Fatalf("get deleted session: %v", err)
	}
	if deleted != nil {
		t.Error("session should be nil after deletion")
	}

	// Verify messages are also gone (or at least session is gone).
	history2, _, err := store.GetHistory(ctx, sess.ID, 100)
	if err != nil {
		t.Fatalf("get history of deleted session: %v", err)
	}
	if len(history2) != 0 {
		t.Error("history should be empty for deleted session")
	}

	// Verify binding is gone.
	remaining, err := store.Lookup(ctx, sess.ID)
	if err != nil {
		t.Fatalf("lookup deleted binding: %v", err)
	}
	if remaining != "" {
		t.Errorf("binding should be empty after unbind+delete, got %s", remaining)
	}

	t.Log("✅ full lifecycle regression passed: create → route → send → history → delete")
}
