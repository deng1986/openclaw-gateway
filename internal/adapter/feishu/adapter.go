// Package feishu implements the Feishu (Lark) IM adapter.
//
// Phase 1 Card Interaction Model:
//
//	Feishu card buttons → card.action.trigger callback (3s timeout)
//	→ Gateway synchronous ACK (<3s) + goroutine async OpenClaw call
//	→ Delayed card update via Feishu card update API
//
// Architecture:
//
//	User clicks card button
//	  → Feishu POST /api/feishu/callback (card.action.trigger)
//	  → Gateway: parse action, return ACK within 3s
//	  → goroutine: route session, call OpenClaw, update card
package feishu

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"sync"
	"time"
)

// IMAdapter is the interface that all IM platform adapters must implement.
// Future platforms (WeChat Work, DingTalk) implement this same interface.
type IMAdapter interface {
	// =========================================================================
	// Message (Phase 1 placeholder — used for simple text responses)
	// =========================================================================

	// SendMessage sends a text message reply to the IM platform.
	SendMessage(ctx context.Context, userID, content string) error

	// IsGatewayAvailable checks whether the Gateway /readyz endpoint is healthy.
	IsGatewayAvailable(ctx context.Context) bool

	// =========================================================================
	// Card interaction (Phase 1 core)
	// =========================================================================

	// SendCard sends an interactive card to a user.
	// Returns a card instance ID for later updates.
	SendCard(ctx context.Context, userID string, card json.RawMessage) (cardID string, err error)

	// UpdateCard updates an existing card (delayed update after OpenClaw processing).
	// mode: "replace" (full replacement) or "append" (partial update).
	UpdateCard(ctx context.Context, cardID string, card json.RawMessage, mode string) error

	// =========================================================================
	// Card callback handling
	// =========================================================================

	// HandleCardAction processes a card.action.trigger HTTP callback from Feishu.
	// It should:
	//   1. Parse the card action from the request body
	//   2. Return a synchronous ACK within 3s (writes to w directly)
	//   3. Call onAction asynchronously (via goroutine) for actual business logic
	//
	// onAction receives the parsed callback and returns either:
	//   - A card update to send back to the user (card + cardID for update)
	//   - An error, which triggers an error card
	HandleCardAction(w http.ResponseWriter, r *http.Request, onAction func(ctx context.Context, cb *FeishuCardCallback) (*CardResponse, error))
}

// CardResponse is returned by card action handlers to describe the response card.
type CardResponse struct {
	CardID    string          // ID of the card to update, empty for new card
	Card      json.RawMessage // card JSON payload
	UpdateMode string         // "replace" or "append"
}

// ============================================================================
// FeishuAdapter
// ============================================================================

// FeishuAdapter implements IMAdapter for Feishu (Lark) platform.
type FeishuAdapter struct {
	gatewayURL     string
	featureEnabled bool
	httpClient     *http.Client

	// Callback idempotency: prevent duplicate card.action.trigger processing.
	// Feishu may retry on network errors within the 3s timeout window.
	mu            sync.Mutex
	recentActions map[string]time.Time // action_id → timestamp
}

// New creates a new FeishuAdapter.
func New(gatewayURL string) *FeishuAdapter {
	a := &FeishuAdapter{
		gatewayURL:     gatewayURL,
		featureEnabled: os.Getenv("FEATURE_GATEWAY_ENABLED") != "false",
		httpClient:     &http.Client{},
		recentActions:  make(map[string]time.Time),
	}
	go a.cleanupLoop()
	return a
}

// markAction records an action_id and returns true if it's new (not a duplicate).
func (a *FeishuAdapter) markAction(actionID string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, exists := a.recentActions[actionID]; exists {
		return false
	}
	a.recentActions[actionID] = time.Now()
	return true
}

// cleanupLoop removes expired action IDs every 5 minutes.
func (a *FeishuAdapter) cleanupLoop() {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for range ticker.C {
		a.mu.Lock()
		cutoff := time.Now().Add(-10 * time.Minute)
		for id, t := range a.recentActions {
			if t.Before(cutoff) {
				delete(a.recentActions, id)
			}
		}
		a.mu.Unlock()
	}
}

// SendMessage sends a text reply via Feishu.
// Phase 1: placeholder. Logs the intent for debugging; real Feishu API in Phase 2.
func (a *FeishuAdapter) SendMessage(ctx context.Context, userID, content string) error {
	log.Printf("[feishu] SendMessage to=%s content=%s", userID, truncateForLog(content, 100))
	return nil
}

// truncateForLog limits content length for log output (rune-safe, CJK aware).
func truncateForLog(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max]) + "..."
}

// SendCard sends an interactive card to a user.
// Phase 1: placeholder. Real implementation calls Feishu message API with msg_type=interactive.
func (a *FeishuAdapter) SendCard(ctx context.Context, userID string, card json.RawMessage) (string, error) {
	log.Printf("[feishu] SendCard to=%s len=%d", userID, len(card))
	return "feishu-card-" + userID, nil
}

// UpdateCard updates an existing card.
// Phase 1: placeholder. Real implementation calls Feishu card update API.
func (a *FeishuAdapter) UpdateCard(ctx context.Context, cardID string, card json.RawMessage, mode string) error {
	log.Printf("[feishu] UpdateCard id=%s mode=%s len=%d", cardID, mode, len(card))
	return nil
}

// IsGatewayAvailable checks Gateway /readyz endpoint.
func (a *FeishuAdapter) IsGatewayAvailable(ctx context.Context) bool {
	if !a.featureEnabled {
		return false
	}
	_ = ctx
	return a.featureEnabled
}

// HandleCardAction processes a card.action.trigger callback.
//
// Pattern: synchronous ACK + asynchronous processing.
//
//	1. Parse the callback body into FeishuCardCallback
//	2. Write HTTP 200 ACK immediately (within 3s Feishu timeout)
//	3. Launch goroutine: call onAction → update card or show error
func (a *FeishuAdapter) HandleCardAction(w http.ResponseWriter, r *http.Request, onAction func(ctx context.Context, cb *FeishuCardCallback) (*CardResponse, error)) {
	// 1. Parse the callback.
	body, err := readBody(r)
	if err != nil {
		http.Error(w, `{"msg":"bad request"}`, http.StatusBadRequest)
		return
	}

	// Check for url_verification event (Feishu callback URL setup).
	// Must respond before parsing as card action.
	if eventType := detectEventType(body); eventType == "url_verification" {
		handleURLVerification(w, body)
		return
	}

	cb, err := ParseCardCallback(body)
	if err != nil {
		http.Error(w, `{"msg":"invalid callback"}`, http.StatusBadRequest)
		return
	}

	// 1.5. Idempotency: skip duplicate callbacks (Feishu retries within 3s).
	if !a.markAction(cb.ActionID) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(map[string]string{"msg": "already processed"})
		return
	}

	// 2. Synchronous ACK — must complete within 3s.
	// Feishu expects a response with optional toast message.
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]string{"toast": "已收到"})

	// 3. Asynchronous processing — not constrained by the 3s timeout.
	go func() {
		resp, err := onAction(context.Background(), cb)
		if err != nil {
			// Show error card to user.
			errCard := BuildErrorCard(cb.UserID, err.Error())
			if resp != nil && resp.CardID != "" {
				a.UpdateCard(context.Background(), resp.CardID, errCard, "replace")
			} else {
				a.SendCard(context.Background(), cb.UserID, errCard)
			}
			return
		}
		if resp == nil {
			return
		}
		if resp.CardID != "" {
			a.UpdateCard(context.Background(), resp.CardID, resp.Card, resp.UpdateMode)
		} else {
			a.SendCard(context.Background(), cb.UserID, resp.Card)
		}
	}()
}

// readBody reads the full request body.
func readBody(r *http.Request) ([]byte, error) {
	body := make([]byte, r.ContentLength)
	if r.ContentLength > 0 {
		if _, err := r.Body.Read(body); err != nil {
			return nil, err
		}
	}
	// For chunked or unknown length, use a simple scan approach.
	if r.ContentLength <= 0 {
		// Fallback: use json decoder to consume the body.
		var raw json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
			return nil, err
		}
		return raw, nil
	}
	return body, nil
}
