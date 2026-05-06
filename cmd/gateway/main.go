// Gateway — Feishu ↔ OpenClaw session management proxy.
// Architecture: Feishu ←(Go SDK WS)→ Gateway ←(HTTP)→ OpenClaw
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"gateway/internal/config"
	feishu "gateway/internal/adapter/feishu"
	"gateway/internal/adapter/openclaw"
	"gateway/internal/middleware"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config: %v", err)
	}

	// Session store — Phase 2: WS RPC, with CLI fallback.
	wsAddr := "ws://localhost:18789/v1/gateway"
	rpcStore := openclaw.NewRPCSessionStore(wsAddr, cfg.OpenClawGatewayToken)
	var store feishu.SessionStore

	// Try RPC first.
	if err := rpcStore.Connect(context.Background()); err != nil {
		log.Printf("[gateway] RPC connect failed: %v — falling back to CLI", err)
		store = feishu.NewMemSessionStore()
	} else {
		log.Println("[gateway] WS RPC connected — using sessions.list RPC")
		store = rpcStore
		defer rpcStore.Close()
	}

	cmdRouter := feishu.NewCommandRouter(store)

	// Warm up: load real sessions on startup so activeKey is set before first message.
	go func() {
		for i := 0; i < 5; i++ {
			sessions, err := store.List(context.Background())
			if err != nil {
				log.Printf("[gateway] startup warmup error: %v", err)
				time.Sleep(2 * time.Second)
				continue
			}
			if len(sessions) > 0 && store.GetActiveKey() != "" {
				log.Printf("[gateway] startup warmup: %d sessions loaded, activeKey=%s", len(sessions), store.GetActiveKey())
				return
			}
			log.Printf("[gateway] startup warmup retry %d/5: no sessions yet", i+1)
			time.Sleep(2 * time.Second)
		}
		log.Println("[gateway] startup warmup: unavailable after retries — will load on first /gw list")
	}()

	// OpenClaw forward client — sends non-command messages to OpenClaw HTTP API.
	forwardClient := openclaw.NewForwardClient(cfg.OpenClawURL, cfg.OpenClawGatewayToken)

	// --- Feishu SDK WebSocket client ---
	if cfg.FeishuAppID != "" {
		wsClient := feishu.NewSDKWSClient(cfg.FeishuAppID, cfg.FeishuAppSecret)
		dispatcher := feishu.NewEventDispatcher(wsClient)

		dispatcher.OnTextMessage(func(ctx context.Context, userID, text, sessionID string) (string, error) {
			log.Printf("[gateway] message: user=%s text=%s", userID, text)
			key := store.GetActiveKey()
			reply, err := forwardClient.Forward(ctx, key, text)
			if err != nil {
				log.Printf("[gateway] forward error: %v", err)
				return "", err
			}
			log.Printf("[gateway] forward reply: session=%s len=%d", key, len(reply))
			return reply, nil
		})

		dispatcher.OnCommand(func(ctx context.Context, userID, cmd, args string) (string, error) {
			log.Printf("[gateway] command: user=%s cmd=%s args=%s", userID, cmd, args)
			parsed := feishu.ParseCommand(cmd + " " + args)
			if args == "" {
				parsed = feishu.ParseCommand(cmd)
			}

			// Non-Gateway commands → forward to OpenClaw.
			// OpenClaw built-in commands (/new, /help, /reset, /status,
			// /compact, /stop, /clear, /focus, /model, /think, /verbose,
			// /fast, /export, /usage, /skill, /agents, /kill, /steer)
			// are not intercepted — they pass through as text messages.
			if parsed.Type != feishu.CmdGw {
				fullText := cmd
				if args != "" {
					fullText += " " + args
				}
				key := store.GetActiveKey()
				reply, fwdErr := forwardClient.Forward(ctx, key, fullText)
				if fwdErr != nil {
					log.Printf("[gateway] forward command error: %v", fwdErr)
					if sendErr := wsClient.SendMessage(ctx, userID, feishu.BuildErrorCard("命令执行失败: "+fwdErr.Error())); sendErr != nil {
						log.Printf("[gateway] send error: %v", sendErr)
					}
					return "", fwdErr
				}
				if reply != "" {
					if sendErr := wsClient.SendTextMessage(ctx, userID, reply); sendErr != nil {
						log.Printf("[gateway] send command reply error: %v", sendErr)
					}
				}
				return reply, nil
			}

			// Gateway commands: /gw list, /gw switch, /gw search.
			reply, err := cmdRouter.Handle(ctx, parsed)
			if err != nil {
				return reply, err
			}
			if sendErr := wsClient.SendMessage(ctx, userID, reply); sendErr != nil {
				log.Printf("[gateway] send error: %v", sendErr)
			}
			return reply, nil
		})

		// WS reconnect loop: restarts on disconnect with exponential backoff.
		go func() {
			backoff := 2 * time.Second
			const maxBackoff = 30 * time.Second
			for {
				log.Println("[gateway] starting Feishu SDK WS client...")
				if err := wsClient.Start(context.Background()); err != nil {
					log.Printf("[gateway] WS client stopped: %v", err)
				}
				log.Printf("[gateway] WS disconnected, reconnecting in %v...", backoff)
				time.Sleep(backoff)
				backoff *= 2
				if backoff > maxBackoff {
					backoff = maxBackoff
				}
			}
		}()
	}

	// --- HTTP server (health only) ---
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":"ok"}`))
	})

	apiSrv := &http.Server{
		Addr:    fmt.Sprintf(":%d", cfg.Port),
		Handler: middleware.StructuredLogger(mux),
	}

	go func() {
		log.Printf("Gateway listening on :%d", cfg.Port)
		if err := apiSrv.ListenAndServe(); err != http.ErrServerClosed {
			log.Fatalf("server: %v", err)
		}
	}()

	// --- Debug server (127.0.0.1 only) ---
	// Simulates Feishu messages for automated E2E testing without
	// requiring a second bot or real Feishu WS connection.
	debugMux := http.NewServeMux()
	debugMux.HandleFunc("/debug/simulate", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			User string `json:"user"`
			Text string `json:"text"`
			Key  string `json:"key"` // optional session key override
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if req.User == "" {
			req.User = "test-user"
		}

		var reply string
		var err error
		parsed := feishu.ParseCommand(req.Text)
		if parsed.Type == feishu.CmdGw {
			reply, err = cmdRouter.Handle(r.Context(), parsed)
		} else {
			key := req.Key
			if key == "" {
				key = store.GetActiveKey()
			}
			reply, err = forwardClient.Forward(r.Context(), key, req.Text)
		}

		w.Header().Set("Content-Type", "application/json")
		resp := map[string]interface{}{"reply": reply}
		if err != nil {
			resp["error"] = err.Error()
		}
		json.NewEncoder(w).Encode(resp)
	})

	// Dump all sessions as JSON for verification.
	debugMux.HandleFunc("/debug/sessions", func(w http.ResponseWriter, r *http.Request) {
		sessions, _ := store.List(r.Context())
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(sessions)
	})

	debugSrv := &http.Server{
		Addr:    "127.0.0.1:18082",
		Handler: debugMux,
	}
	go func() {
		log.Printf("Debug endpoint on 127.0.0.1:18082")
		if err := debugSrv.ListenAndServe(); err != http.ErrServerClosed {
			log.Printf("[gateway] debug server: %v", err)
		}
	}()

	log.Printf("Gateway started. OpenClaw instances: %s", cfg.OpenClawInstances)

	// Graceful shutdown
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh
	log.Println("Shutting down...")
	apiSrv.Shutdown(context.Background())
	debugSrv.Shutdown(context.Background())
	log.Println("Gateway stopped")
}
