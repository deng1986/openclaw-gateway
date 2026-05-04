package feishu

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
)

// MockAdapter is a mock IMAdapter for local development and testing.
// Simulates Feishu card interactions without requiring a real Feishu app.
type MockAdapter struct {
	GatewayAvailable bool
	SentCards        []json.RawMessage  // cards sent via SendCard
	UpdatedCards     map[string][]json.RawMessage // cardID → update history
	CardActions      []*FeishuCardCallback // callbacks received
	receivedMessages []string
	nextCardID       int
}

// NewMock creates a MockAdapter with Gateway enabled by default.
func NewMock() *MockAdapter {
	return &MockAdapter{
		GatewayAvailable: true,
		SentCards:        make([]json.RawMessage, 0),
		UpdatedCards:     make(map[string][]json.RawMessage),
		CardActions:      make([]*FeishuCardCallback, 0),
		receivedMessages: make([]string, 0),
		nextCardID:       1,
	}
}

// SendMessage records the sent message for test verification.
func (m *MockAdapter) SendMessage(ctx context.Context, userID, content string) error {
	m.receivedMessages = append(m.receivedMessages, fmt.Sprintf("[to:%s] %s", userID, content))
	return nil
}

// SendCard records the card and returns a mock card ID.
func (m *MockAdapter) SendCard(ctx context.Context, userID string, card json.RawMessage) (string, error) {
	cardID := fmt.Sprintf("card-%d", m.nextCardID)
	m.nextCardID++
	m.SentCards = append(m.SentCards, card)
	m.UpdatedCards[cardID] = make([]json.RawMessage, 0)
	return cardID, nil
}

// UpdateCard records the card update.
func (m *MockAdapter) UpdateCard(ctx context.Context, cardID string, card json.RawMessage, mode string) error {
	m.UpdatedCards[cardID] = append(m.UpdatedCards[cardID], card)
	return nil
}

// IsGatewayAvailable returns the mock availability status.
func (m *MockAdapter) IsGatewayAvailable(ctx context.Context) bool {
	return m.GatewayAvailable
}

// HandleCardAction processes a mock card action callback.
// Calls onAction synchronously in this mock (no real 3s constraint).
func (m *MockAdapter) HandleCardAction(w http.ResponseWriter, r *http.Request, onAction func(ctx context.Context, cb *FeishuCardCallback) (*CardResponse, error)) {
	body, err := readBody(r)
	if err != nil {
		http.Error(w, `{"msg":"bad request"}`, http.StatusBadRequest)
		return
	}

	// Handle url_verification event.
	if eventType := detectEventType(body); eventType == "url_verification" {
		handleURLVerification(w, body)
		return
	}

	cb, err := ParseCardCallback(body)
	if err != nil {
		http.Error(w, `{"msg":"invalid callback"}`, http.StatusBadRequest)
		return
	}

	m.CardActions = append(m.CardActions, cb)

	// Synchronous ACK (same as real adapter).
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]string{"toast": "已收到"})

	// In mock mode, process synchronously for easier testing.
	resp, err := onAction(context.Background(), cb)
	if err != nil {
		errCard := BuildErrorCard(cb.UserID, err.Error())
		if resp != nil && resp.CardID != "" {
			m.UpdateCard(context.Background(), resp.CardID, errCard, "replace")
		} else {
			m.SendCard(context.Background(), cb.UserID, errCard)
		}
		return
	}
	if resp != nil {
		if resp.CardID != "" {
			m.UpdateCard(context.Background(), resp.CardID, resp.Card, resp.UpdateMode)
		} else {
			m.SendCard(context.Background(), cb.UserID, resp.Card)
		}
	}
}

// ReceivedMessages returns all text messages received.
func (m *MockAdapter) ReceivedMessages() []string {
	return m.receivedMessages
}

// LastCard returns the most recently sent card.
func (m *MockAdapter) LastCard() json.RawMessage {
	if len(m.SentCards) == 0 {
		return nil
	}
	return m.SentCards[len(m.SentCards)-1]
}

// LastCardUpdate returns the most recent update for a card.
func (m *MockAdapter) LastCardUpdate(cardID string) json.RawMessage {
	updates := m.UpdatedCards[cardID]
	if len(updates) == 0 {
		return nil
	}
	return updates[len(updates)-1]
}

// LastAction returns the most recent card action callback.
func (m *MockAdapter) LastAction() *FeishuCardCallback {
	if len(m.CardActions) == 0 {
		return nil
	}
	return m.CardActions[len(m.CardActions)-1]
}
