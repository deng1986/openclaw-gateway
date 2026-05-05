package openclaw

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestForward_RequestFormat(t *testing.T) {
	var captured struct {
		method      string
		path        string
		contentType string
		sessionKey  string
		authHeader  string
		body        ChatRequest
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		captured.method = r.Method
		captured.path = r.URL.Path
		captured.contentType = r.Header.Get("Content-Type")
		captured.sessionKey = r.Header.Get("x-openclaw-session-key")
		captured.authHeader = r.Header.Get("Authorization")

		json.NewDecoder(r.Body).Decode(&captured.body)

		resp := ChatResponse{
			Choices: []struct {
				Message ChatMessage `json:"message"`
			}{
				{Message: ChatMessage{Role: "assistant", Content: "Hello, world!"}},
			},
		}
		json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client := NewForwardClient(server.URL, "test-token")
	reply, err := client.Forward(context.Background(), "sess-123", "What is the weather?")

	if err != nil {
		t.Fatalf("Forward: %v", err)
	}
	if reply != "Hello, world!" {
		t.Errorf("reply = %q, want %q", reply, "Hello, world!")
	}

	// Verify request format
	if captured.method != http.MethodPost {
		t.Errorf("method = %s, want POST", captured.method)
	}
	if captured.path != "/v1/chat/completions" {
		t.Errorf("path = %s, want /v1/chat/completions", captured.path)
	}
	if captured.contentType != "application/json" {
		t.Errorf("Content-Type = %s, want application/json", captured.contentType)
	}
	if captured.sessionKey != "sess-123" {
		t.Errorf("x-openclaw-session-key = %s, want sess-123", captured.sessionKey)
	}
	if captured.authHeader != "Bearer test-token" {
		t.Errorf("Authorization = %s, want Bearer test-token", captured.authHeader)
	}
	if captured.body.Model != "openclaw:default" {
		t.Errorf("model = %s, want openclaw:default", captured.body.Model)
	}
	if len(captured.body.Messages) != 1 {
		t.Fatalf("messages len = %d, want 1", len(captured.body.Messages))
	}
	if captured.body.Messages[0].Role != "user" {
		t.Errorf("role = %s, want user", captured.body.Messages[0].Role)
	}
	if captured.body.Messages[0].Content != "What is the weather?" {
		t.Errorf("content = %s", captured.body.Messages[0].Content)
	}
	if captured.body.Stream {
		t.Error("stream should be false")
	}
}

func TestForward_NoAuthToken(t *testing.T) {
	var gotAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		resp := ChatResponse{
			Choices: []struct {
				Message ChatMessage `json:"message"`
			}{
				{Message: ChatMessage{Role: "assistant", Content: "ok"}},
			},
		}
		json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	// No auth token
	client := NewForwardClient(server.URL, "")
	_, err := client.Forward(context.Background(), "sess", "hi")
	if err != nil {
		t.Fatalf("Forward: %v", err)
	}
	if gotAuth != "" {
		t.Errorf("Authorization should be empty when no token, got %s", gotAuth)
	}
}

func TestForward_HTTPError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte("internal error"))
	}))
	defer server.Close()

	client := NewForwardClient(server.URL, "")
	_, err := client.Forward(context.Background(), "sess", "hi")
	if err == nil {
		t.Fatal("expected error on 500")
	}
	if !strings.Contains(err.Error(), "500") {
		t.Errorf("error should contain status code, got: %v", err)
	}
}

func TestForward_OpenClawError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp := ChatResponse{
			Error: &struct {
				Message string `json:"message"`
				Code    string `json:"code"`
			}{
				Message: "session not found",
				Code:    "SESSION_NOT_FOUND",
			},
		}
		json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client := NewForwardClient(server.URL, "")
	_, err := client.Forward(context.Background(), "sess", "hi")
	if err == nil {
		t.Fatal("expected error from OpenClaw")
	}
	if !strings.Contains(err.Error(), "SESSION_NOT_FOUND") {
		t.Errorf("error should contain error code, got: %v", err)
	}
}

func TestForward_EmptyChoices(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp := ChatResponse{} // no choices
		json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client := NewForwardClient(server.URL, "")
	_, err := client.Forward(context.Background(), "sess", "hi")
	if err == nil {
		t.Fatal("expected error on empty choices")
	}
	if !strings.Contains(err.Error(), "no choices") {
		t.Errorf("error should mention choices, got: %v", err)
	}
}

func TestForward_InvalidJSON(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("not json"))
	}))
	defer server.Close()

	client := NewForwardClient(server.URL, "")
	_, err := client.Forward(context.Background(), "sess", "hi")
	if err == nil {
		t.Fatal("expected error on invalid JSON")
	}
	if !strings.Contains(err.Error(), "unmarshal") {
		t.Errorf("error should mention unmarshal, got: %v", err)
	}
}

func TestForward_ServerUnreachable(t *testing.T) {
	client := NewForwardClient("http://127.0.0.1:19999", "") // no server
	_, err := client.Forward(context.Background(), "sess", "hi")
	if err == nil {
		t.Fatal("expected connection error")
	}
	if !strings.Contains(err.Error(), "http request") {
		t.Errorf("error should mention http request, got: %v", err)
	}
}

func TestHealthCheck(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/health" && r.Method == http.MethodGet {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	client := NewForwardClient(server.URL, "")
	if err := client.HealthCheck(context.Background()); err != nil {
		t.Errorf("HealthCheck: %v", err)
	}
}

func TestHealthCheck_Fail(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()

	client := NewForwardClient(server.URL, "")
	err := client.HealthCheck(context.Background())
	if err == nil {
		t.Fatal("expected health check failure")
	}
	if !strings.Contains(err.Error(), "503") {
		t.Errorf("error should contain 503, got: %v", err)
	}
}
