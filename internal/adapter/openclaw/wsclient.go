// Package openclaw — WebSocket RPC client for OpenClaw Gateway.
//
// Replaces CLI-based session access with direct WS RPC calls.
// Protocol: docs.openclaw.ai/gateway/protocol
package openclaw

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// ============================================================================
// WS RPC Client
// ============================================================================

// WSClient is a WebSocket RPC client for OpenClaw Gateway.
type WSClient struct {
	addr  string
	token string

	mu   sync.Mutex
	conn *websocket.Conn

	// Pending RPC calls: request ID → response channel
	pending   map[string]chan json.RawMessage
	pendingMu sync.Mutex

	// Incoming events channel (for connect.challenge, etc.)
	events   chan json.RawMessage
	eventsMu sync.Mutex
	eventsOk bool
}

// NewWSClient creates a new WS RPC client.
func NewWSClient(addr, token string) *WSClient {
	return &WSClient{
		addr:    addr,
		token:   token,
		pending: make(map[string]chan json.RawMessage),
	}
}

// Connect establishes WebSocket connection and completes auth handshake.
func (c *WSClient) Connect(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	header := http.Header{}
	header.Set("Authorization", "Bearer "+c.token)

	dialer := websocket.Dialer{HandshakeTimeout: 10 * time.Second}
	conn, _, err := dialer.DialContext(ctx, c.addr, header)
	if err != nil {
		return fmt.Errorf("ws dial: %w", err)
	}
	c.conn = conn

	// Start events channel.
	c.eventsMu.Lock()
	c.events = make(chan json.RawMessage, 64)
	c.eventsOk = true
	c.eventsMu.Unlock()

	// Start reader goroutine for incoming messages.
	go c.readLoop()

	// Step 1: Wait for connect.challenge event.
	challenge, err := c.waitForEvent(ctx, "connect.challenge", 5*time.Second)
	if err != nil {
		c.conn.Close()
		return fmt.Errorf("wait challenge: %w", err)
	}

	var nonce string
	if p, ok := challenge["payload"].(map[string]interface{}); ok {
		if n, ok := p["nonce"].(string); ok {
			nonce = n
		}
	}
	log.Printf("[wsclient] received challenge nonce=%s", nonce[:8]+"...")

	// Step 2: Send connect request.
	connectReq := map[string]interface{}{
		"type":   "req",
		"id":     newRequestID(),
		"method": "connect",
		"params": map[string]interface{}{
			"token": c.token,
			"nonce": nonce,
		},
	}
	if _, err := c.callRaw(ctx, connectReq, 5*time.Second); err != nil {
		c.conn.Close()
		return fmt.Errorf("connect: %w", err)
	}

	log.Println("[wsclient] connected to OpenClaw Gateway WS RPC")
	return nil
}

// Call invokes a Gateway RPC method and returns the result.
func (c *WSClient) Call(ctx context.Context, method string, params map[string]interface{}) (json.RawMessage, error) {
	return c.callRaw(ctx, map[string]interface{}{
		"type":   "req",
		"id":     newRequestID(),
		"method": method,
		"params": params,
	}, 30*time.Second)
}

// Close gracefully shuts down the WS connection.
func (c *WSClient) Close() error {
	c.eventsMu.Lock()
	if c.eventsOk {
		c.eventsOk = false
		close(c.events)
	}
	c.eventsMu.Unlock()

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn != nil {
		return c.conn.Close()
	}
	return nil
}

// ============================================================================
// Internal: RPC call with ID-based response matching
// ============================================================================

func (c *WSClient) callRaw(ctx context.Context, req map[string]interface{}, timeout time.Duration) (json.RawMessage, error) {
	id := req["id"].(string)
	respCh := make(chan json.RawMessage, 1)

	c.pendingMu.Lock()
	c.pending[id] = respCh
	c.pendingMu.Unlock()

	defer func() {
		c.pendingMu.Lock()
		delete(c.pending, id)
		c.pendingMu.Unlock()
	}()

	// Send request.
	reqBytes, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	err = c.conn.WriteMessage(websocket.TextMessage, reqBytes)
	c.mu.Unlock()
	if err != nil {
		return nil, fmt.Errorf("ws write: %w", err)
	}

	// Wait for response.
	select {
	case resp := <-respCh:
		return resp, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(timeout):
		return nil, fmt.Errorf("rpc timeout after %v", timeout)
	}
}

// waitForEvent blocks until a specific event type is received.
func (c *WSClient) waitForEvent(ctx context.Context, eventType string, timeout time.Duration) (map[string]interface{}, error) {
	c.eventsMu.Lock()
	ch := c.events
	c.eventsMu.Unlock()
	if ch == nil {
		return nil, fmt.Errorf("events channel not initialized")
	}

	select {
	case raw := <-ch:
		var event map[string]interface{}
		if err := json.Unmarshal(raw, &event); err != nil {
			return nil, err
		}
		if evt, _ := event["event"].(string); evt == eventType {
			return event, nil
		}
		// Not our event — put it back and try again
		return c.waitForEvent(ctx, eventType, timeout)
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(timeout):
		return nil, fmt.Errorf("timeout waiting for %s", eventType)
	}
}

// readLoop continuously reads messages from WS and dispatches them.
func (c *WSClient) readLoop() {
	defer func() {
		c.eventsMu.Lock()
		if c.eventsOk {
			c.eventsOk = false
			close(c.events)
		}
		c.eventsMu.Unlock()
	}()

	for {
		_, message, err := c.conn.ReadMessage()
		if err != nil {
			log.Printf("[wsclient] read error: %v", err)
			return
		}

		// Parse basic fields.
		var header struct {
			Type  string `json:"type"`
			ID    string `json:"id"`
			Event string `json:"event"`
		}
		if err := json.Unmarshal(message, &header); err != nil {
			log.Printf("[wsclient] bad message: %v", err)
			continue
		}

		switch header.Type {
		case "event":
			// Route to events channel.
			c.eventsMu.Lock()
			if c.eventsOk && c.events != nil {
				select {
				case c.events <- message:
				default:
					log.Printf("[wsclient] events channel full, dropping event: %s", header.Event)
				}
			}
			c.eventsMu.Unlock()

		case "res":
			// Route to pending RPC call by ID.
			c.pendingMu.Lock()
			if ch, ok := c.pending[header.ID]; ok {
				ch <- message
			}
			c.pendingMu.Unlock()

		default:
			log.Printf("[wsclient] unknown message type: %s", header.Type)
		}
	}
}

// ============================================================================
// Helpers
// ============================================================================

func newRequestID() string {
	b := make([]byte, 8)
	rand.Read(b)
	return hex.EncodeToString(b)
}
