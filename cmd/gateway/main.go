// Gateway — Feishu ↔ OpenClaw session management proxy.
// Architecture: Feishu ←(Go SDK WS)→ Gateway ←(HTTP)→ OpenClaw
package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"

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

	// Session store (Phase 1: memory, Phase 2: OpenClaw API)
	store := feishu.NewMemSessionStore()
	cmdRouter := feishu.NewCommandRouter(store)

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
			// Send reply to user via Feishu REST API
			if sendErr := wsClient.SendMessage(ctx, userID, reply); sendErr != nil {
				log.Printf("[gateway] send error: %v", sendErr)
			}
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
					// Send error card back so user sees something
					if sendErr := wsClient.SendMessage(ctx, userID, feishu.BuildErrorCard("命令执行失败: "+fwdErr.Error())); sendErr != nil {
						log.Printf("[gateway] send error: %v", sendErr)
					}
					return "", fwdErr
				}
				// Gateway sends the reply (OpenClaw Feishu plugin not configured for outbound).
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
			// Send reply to user via Feishu REST API
			if sendErr := wsClient.SendMessage(ctx, userID, reply); sendErr != nil {
				log.Printf("[gateway] send error: %v", sendErr)
			}
			return reply, nil
		})

		go func() {
			log.Println("[gateway] starting Feishu SDK WS client...")
			if err := wsClient.Start(context.Background()); err != nil {
				log.Printf("[gateway] WS client stopped: %v", err)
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

	log.Printf("Gateway started. OpenClaw instances: %s", cfg.OpenClawInstances)

	// Graceful shutdown
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh
	log.Println("Shutting down...")
	apiSrv.Shutdown(context.Background())
	log.Println("Gateway stopped")
}
