// Gateway is the session management middleware between Feishu and OpenClaw.
// It manages session CRUD, session→instance routing, and message history injection.
//
// Architecture:
//
//	Feishu → Gateway → OpenClaw instance pool
//	           ↓
//	       PG (source of truth) + Redis (route cache)
//
// Zero Blast Radius: Feishu defaults to direct OpenClaw.
// Gateway is an opt-in enhancement enabled by FEATURE_GATEWAY_ENABLED + /readyz.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"gateway/internal/config"
	"gateway/internal/health"
	"gateway/internal/middleware"
	"gateway/internal/router"
	"gateway/internal/session"
	"gateway/internal/storage"

	feishu "gateway/internal/adapter/feishu"
	"gateway/internal/adapter/openclaw"

	"github.com/go-redis/redis/v8"
	"github.com/jackc/pgx/v4/pgxpool"
)

// server bundles all dependencies for HTTP handlers.
type server struct {
	cfg            *config.Config
	pgStore        *storage.PGStore
	routeStore     *storage.RouteStoreImpl
	instancePool   *storage.StaticInstancePool
	router         *router.Router
	adapter        feishu.IMAdapter
	openclawClient openclaw.OpenClawClient
}

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config: %v", err)
	}

	pgPool, err := pgxpool.Connect(context.Background(), cfg.PGDSN())
	if err != nil {
		log.Fatalf("pg: connect: %v", err)
	}
	defer pgPool.Close()

	redisClient := redis.NewClient(&redis.Options{
		Addr:     cfg.RedisAddr,
		Password: cfg.RedisPassword,
		DB:       cfg.RedisDB,
	})
	if err := redisClient.Ping(context.Background()).Err(); err != nil {
		log.Printf("redis: connect: %v (continuing without cache)", err)
	}
	defer redisClient.Close()

	pgStore := storage.NewPGStore(pgPool)
	redisStore := storage.NewRedisStore(redisClient, 5*time.Minute) // 5m TTL per re-bind analysis
	routeStore := storage.NewRouteStore(pgPool, redisStore)
	instances := parseInstances(cfg.OpenClawInstances)
	instancePool := storage.NewStaticInstancePool(instances)
	gw := router.New(routeStore, instancePool)

	srv := &server{
		cfg:            cfg,
		pgStore:        pgStore,
		routeStore:     routeStore,
		instancePool:   instancePool,
		router:         gw,
		adapter:        feishu.New(fmt.Sprintf("http://localhost:%d", cfg.Port)),
		openclawClient: openclaw.NewMockClient(),
	}

	healthHandler := health.NewHandler(pgStore, redisStore, instancePool)

	// --- Feishu WebSocket client ---
	if cfg.FeishuAppID != "" {
		wsClient := feishu.NewWSClient(cfg.FeishuAppID, cfg.FeishuAppSecret)
		dispatcher := feishu.NewEventDispatcher(wsClient)
		dispatcher.OnTextMessage(func(ctx context.Context, userID, text, sessionID string) (string, error) {
			log.Printf("[ws] text: user=%s text=%s", userID, text)
			return "", nil
		})
		dispatcher.OnCommand(func(ctx context.Context, userID, cmd, args string) (string, error) {
			return srv.handleCommand(ctx, userID, cmd, args)
		})
		dispatcher.OnCardAction(func(ctx context.Context, cb *feishu.FeishuCardCallback) error {
			_, err := srv.dispatchCardAction(ctx, cb)
			return err
		})
		go func() {
			log.Println("[ws] starting Feishu WebSocket client...")
			if err := wsClient.Start(); err != nil {
				log.Printf("[ws] client stopped: %v", err)
			}
		}()
	}

	// --- Main API server ---
	apiMux := http.NewServeMux()

	// Session CRUD.
	apiMux.HandleFunc("/api/sessions", srv.handleSessions)
	apiMux.HandleFunc("/api/sessions/", srv.handleSessionResource)

	// Feishu card interaction callback.
	apiMux.HandleFunc("/api/feishu/callback", srv.handleFeishuCallback)

	// Debug (operational endpoints, not under /api/sessions).
	apiMux.HandleFunc("/debug/route-table", srv.handleRouteTable)

	healthHandler.RegisterRoutes(apiMux)

	apiSrv := &http.Server{
		Addr:    fmt.Sprintf(":%d", cfg.Port),
		Handler: middleware.StructuredLogger(apiMux),
	}

	// --- Debug/metrics server (P0: isolated router) ---
	debugMux := http.NewServeMux()
	healthHandler.RegisterRoutes(debugMux)
	debugMux.HandleFunc("/debug/route-table", srv.handleRouteTable)

	debugSrv := &http.Server{
		Addr:    fmt.Sprintf(":%d", cfg.Port+100),
		Handler: debugMux,
	}

	go func() {
		log.Printf("API server listening on :%d", cfg.Port)
		if err := apiSrv.ListenAndServe(); err != http.ErrServerClosed {
			log.Fatalf("api server: %v", err)
		}
	}()
	go func() {
		log.Printf("Debug server listening on :%d", cfg.Port+100)
		if err := debugSrv.ListenAndServe(); err != http.ErrServerClosed {
			log.Fatalf("debug server: %v", err)
		}
	}()

	log.Printf("Gateway started. Instances: %v, PG: %s, Redis: %s",
		instances, cfg.PGHost, cfg.RedisAddr)

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	sig := <-sigCh

	log.Printf("Received %v, starting graceful shutdown...", sig)

	// Phase 1: stop accepting new connections, drain in-flight requests.
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()

	log.Println("Draining API server connections...")
	if err := apiSrv.Shutdown(shutdownCtx); err != nil {
		log.Printf("API server forced shutdown: %v", err)
	} else {
		log.Println("API server drained")
	}

	log.Println("Draining debug server connections...")
	if err := debugSrv.Shutdown(shutdownCtx); err != nil {
		log.Printf("Debug server forced shutdown: %v", err)
	} else {
		log.Println("Debug server drained")
	}

	// Phase 2: close storage connections.
	log.Println("Closing storage connections...")
	redisClient.Close()
	log.Println("Redis connection closed")

	pgPool.Close()
	log.Println("PostgreSQL pool closed")

	log.Println("Gateway shut down gracefully")
}

// ---- Session handlers ----

// handleSessions handles GET /api/sessions (list) and POST /api/sessions (create).
func (s *server) handleSessions(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost:
		s.createSession(w, r)
	case http.MethodGet:
		s.listSessions(w, r)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *server) createSession(w http.ResponseWriter, r *http.Request) {
	var req struct {
		UserID string `json:"user_id"`
		Name   string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error":"invalid json"}`, http.StatusBadRequest)
		return
	}
	if req.UserID == "" {
		http.Error(w, `{"error":"user_id required"}`, http.StatusBadRequest)
		return
	}

	sess := &session.Session{
		UserID: req.UserID,
		Name:   req.Name,
	}
	if err := s.pgStore.CreateSession(r.Context(), sess); err != nil {
		log.Printf("create session: %v", err)
		http.Error(w, `{"error":"internal"}`, http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(sess)
}

func (s *server) listSessions(w http.ResponseWriter, r *http.Request) {
	userID := r.URL.Query().Get("user_id")
	if userID == "" {
		http.Error(w, `{"error":"user_id required"}`, http.StatusBadRequest)
		return
	}

	sessions, err := s.pgStore.ListSessions(r.Context(), userID)
	if err != nil {
		log.Printf("list sessions: %v", err)
		http.Error(w, `{"error":"internal"}`, http.StatusInternalServerError)
		return
	}
	if sessions == nil {
		sessions = []session.Session{}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(sessions)
}

// handleSessionResource routes sub-resource requests under /api/sessions/{id}.
// Supported sub-resources:
//
//	GET    /api/sessions/{id}           → get session
//	DELETE /api/sessions/{id}           → delete session
//	GET    /api/sessions/{id}/route     → lookup route (read-only)
//	POST   /api/sessions/{id}/messages  → send message
//	GET    /api/sessions/{id}/messages  → get history
func (s *server) handleSessionResource(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/sessions/")
	if path == "" || path == r.URL.Path {
		http.Error(w, `{"error":"session id required"}`, http.StatusBadRequest)
		return
	}

	// Split into {id} and optional sub-resource.
	parts := strings.SplitN(path, "/", 2)
	id := parts[0]

	if len(parts) == 2 {
		switch parts[1] {
		case "messages":
			s.handleSessionMessages(w, r, id)
		case "route":
			s.handleSessionRoute(w, r, id)
		default:
			http.Error(w, `{"error":"unknown sub-resource"}`, http.StatusNotFound)
		}
		return
	}

	// No sub-resource: session CRUD.
	switch r.Method {
	case http.MethodGet:
		s.getSession(w, r, id)
	case http.MethodDelete:
		s.deleteSession(w, r, id)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *server) getSession(w http.ResponseWriter, r *http.Request, id string) {
	sess, err := s.pgStore.GetSession(r.Context(), id)
	if err != nil {
		log.Printf("get session: %v", err)
		http.Error(w, `{"error":"internal"}`, http.StatusInternalServerError)
		return
	}
	if sess == nil {
		http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(sess)
}

func (s *server) deleteSession(w http.ResponseWriter, r *http.Request, id string) {
	if err := s.routeStore.Unbind(r.Context(), id); err != nil {
		log.Printf("unbind session: %v", err)
	}
	if err := s.pgStore.DeleteSession(r.Context(), id); err != nil {
		log.Printf("delete session: %v", err)
		http.Error(w, `{"error":"internal"}`, http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- Session sub-resources ----

func (s *server) handleSessionMessages(w http.ResponseWriter, r *http.Request, sessionID string) {
	switch r.Method {
	case http.MethodPost:
		s.sendMessage(w, r, sessionID)
	case http.MethodGet:
		s.getHistory(w, r, sessionID)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *server) handleSessionRoute(w http.ResponseWriter, r *http.Request, sessionID string) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Pure lookup: read-only, no Bind side-effect.
	instanceID, err := s.routeStore.Lookup(r.Context(), sessionID)
	if err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"%v"}`, err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	if instanceID == "" {
		json.NewEncoder(w).Encode(map[string]interface{}{
			"session_id":  sessionID,
			"instance_id": nil,
			"status":      "unbound",
		})
		return
	}
	json.NewEncoder(w).Encode(map[string]interface{}{
		"session_id":  sessionID,
		"instance_id": instanceID,
		"status":      "bound",
	})
}

func (s *server) sendMessage(w http.ResponseWriter, r *http.Request, sessionID string) {
	var req struct {
		UserID  string `json:"user_id"`
		Content string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error":"invalid json"}`, http.StatusBadRequest)
		return
	}
	if req.UserID == "" || req.Content == "" {
		http.Error(w, `{"error":"user_id, content required"}`, http.StatusBadRequest)
		return
	}

	// 1. Save user message (before OpenClaw call — message must not be lost).
	msg := &session.Message{
		SessionID: sessionID,
		UserID:    req.UserID,
		Role:      "user",
		Content:   req.Content,
	}
	if _, err := s.pgStore.SaveMessage(r.Context(), msg); err != nil {
		log.Printf("save message: %v", err)
		http.Error(w, `{"error":"internal"}`, http.StatusInternalServerError)
		return
	}

	// 2. Resolve route for this session.
	instanceID, err := s.router.Route(r.Context(), sessionID)
	if err != nil {
		log.Printf("route session %s: %v", sessionID, err)
		http.Error(w, fmt.Sprintf(`{"error":"no healthy instance: %v"}`, err), http.StatusServiceUnavailable)
		return
	}

	// 3. Get truncated history for context injection.
	maxTokens := s.cfg.MaxTokensPerSession()
	history, truncated, err := s.pgStore.GetHistory(r.Context(), sessionID, maxTokens)
	if err != nil {
		log.Printf("get history: %v", err)
		// Non-fatal: continue without history.
	}

	// 4. Forward to OpenClaw instance with history context.
	instanceURL := "http://" + instanceID // Phase 1: assumes instance ID is host:port
	resp, forwardErr := s.openclawClient.Forward(r.Context(), instanceURL, history, req.Content)
	if forwardErr != nil {
		log.Printf("openclaw forward: %v", forwardErr)
		http.Error(w, fmt.Sprintf(`{"error":"openclaw unavailable: %v"}`, forwardErr), http.StatusBadGateway)
		return
	}

	// 5. Save assistant response.
	reply := &session.Message{
		SessionID:  sessionID,
		UserID:     req.UserID,
		Role:       "assistant",
		Content:    resp.Content,
		TokenCount: resp.TokenCount,
	}
	if _, err := s.pgStore.SaveMessage(r.Context(), reply); err != nil {
		log.Printf("save assistant message: %v", err)
		// Non-fatal: user message is already saved.
	}

	// 6. Return acknowledgment with response.
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"message_id":      msg.ID,
		"reply_id":        reply.ID,
		"session_id":      sessionID,
		"instance_id":     instanceID,
		"content":         resp.Content,
		"history_count":   len(history),
		"truncated":       truncated,
	})
}

func (s *server) getHistory(w http.ResponseWriter, r *http.Request, sessionID string) {
	maxTokens := s.cfg.MaxTokensPerSession()
	messages, truncated, err := s.pgStore.GetHistory(r.Context(), sessionID, maxTokens)
	if err != nil {
		log.Printf("get history: %v", err)
		http.Error(w, `{"error":"internal"}`, http.StatusInternalServerError)
		return
	}
	if messages == nil {
		messages = []session.Message{}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"messages":  messages,
		"truncated": truncated,
	})
}

// ---- Operational endpoints ----

func (s *server) handleRouteTable(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	bindings, err := s.routeStore.ListBindings(r.Context())
	if err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"%v"}`, err), http.StatusInternalServerError)
		return
	}

	healthy, _ := s.instancePool.ListHealthy(r.Context())

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"bindings": bindings,
		"healthy_instances": healthy,
	})
}

// ---- Helpers ----

func parseInstances(raw string) []string {
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	var result []string
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			result = append(result, p)
		}
	}
	return result
}

// ---- Feishu card callback handler ----

// handleFeishuCallback processes card.action.trigger callbacks from Feishu.
// Delegates to IMAdapter.HandleCardAction for the synchronous ACK + async pattern,
// keeping the handler platform-agnostic (P1 fix).
func (s *server) handleFeishuCallback(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	s.adapter.HandleCardAction(w, r, func(ctx context.Context, cb *feishu.FeishuCardCallback) (*feishu.CardResponse, error) {
		return s.dispatchCardAction(ctx, cb)
	})
}

// dispatchCardAction executes the business logic for a card action.
// Returns a CardResponse so the adapter can send/update the card (P0 fix).
func (s *server) dispatchCardAction(ctx context.Context, cb *feishu.FeishuCardCallback) (*feishu.CardResponse, error) {
	switch cb.Action {
	case feishu.ActionListSessions:
		sessions, err := s.pgStore.ListSessions(ctx, cb.UserID)
		if err != nil {
			log.Printf("list sessions: %v", err)
			return nil, err
		}
		var items []feishu.SessionCardItem
		for _, sess := range sessions {
			instanceID, _ := s.routeStore.Lookup(ctx, sess.ID)
			isActive := instanceID != ""
			items = append(items, feishu.SessionCardItem{
				ID:        sess.ID,
				Name:      sess.Name,
				CreatedAt: sess.CreatedAt.Format("2006-01-02"),
				IsActive:  isActive,
				Status:    "active",
			})
		}
		return &feishu.CardResponse{
			Card:       feishu.BuildSessionListCard(cb.UserID, items),
			UpdateMode: "replace",
		}, nil

	case feishu.ActionNewSession:
		sess := &session.Session{
			UserID: cb.UserID,
			Name:   cb.Value.SessionID,
		}
		if sess.Name == "" {
			sess.Name = "新会话"
		}
		if err := s.pgStore.CreateSession(ctx, sess); err != nil {
			log.Printf("create session via card: %v", err)
			return nil, err
		}
		return &feishu.CardResponse{
			Card: feishu.BuildSessionActiveCard(cb.UserID, feishu.SessionCardItem{
				ID:        sess.ID,
				Name:      sess.Name,
				CreatedAt: sess.CreatedAt.Format("2006-01-02"),
				IsActive:  true,
				Status:    "active",
			}),
			UpdateMode: "replace",
		}, nil

	case feishu.ActionSwitchSession:
		sess, err := s.pgStore.GetSession(ctx, cb.Value.SessionID)
		if err != nil || sess == nil {
			log.Printf("switch session not found: %s", cb.Value.SessionID)
			return nil, fmt.Errorf("session not found: %s", cb.Value.SessionID)
		}
		_, err = s.router.Route(ctx, cb.Value.SessionID)
		if err != nil {
			log.Printf("route session %s: %v", cb.Value.SessionID, err)
			return nil, fmt.Errorf("no healthy instance available")
		}
		return &feishu.CardResponse{
			Card: feishu.BuildSessionActiveCard(cb.UserID, feishu.SessionCardItem{
				ID:       cb.Value.SessionID,
				Name:     sess.Name,
				IsActive: true,
				Status:   "active",
			}),
			UpdateMode: "replace",
		}, nil

	case feishu.ActionDeleteSession:
		sess, err := s.pgStore.GetSession(ctx, cb.Value.SessionID)
		if err != nil || sess == nil {
			log.Printf("delete session not found: %s", cb.Value.SessionID)
			return nil, fmt.Errorf("session not found: %s", cb.Value.SessionID)
		}
		if err := s.routeStore.Unbind(ctx, cb.Value.SessionID); err != nil {
			log.Printf("unbind session %s: %v", cb.Value.SessionID, err)
		}
		if err := s.pgStore.DeleteSession(ctx, cb.Value.SessionID); err != nil {
			log.Printf("delete session %s: %v", cb.Value.SessionID, err)
			return nil, err
		}
		return &feishu.CardResponse{
			Card:       feishu.BuildSessionDeletedCard(cb.UserID, sess.Name),
			UpdateMode: "replace",
		}, nil

	default:
		log.Printf("unknown card action: %s", cb.Action)
		return nil, fmt.Errorf("unknown action: %s", cb.Action)
	}
}

// handleCommand processes text commands received via WebSocket.
// Supported commands: /new <name>, /list, /switch <id>, /delete <id>, /history, /help
func (s *server) handleCommand(ctx context.Context, userID, cmd, args string) (string, error) {
	switch cmd {
	case "/help":
		return "命令列表:\n/new <名称> - 新建会话\n/list - 查看会话列表\n/switch <id> - 切换会话\n/delete <id> - 删除会话\n/history - 查看当前会话历史", nil
	case "/new":
		name := args
		if name == "" {
			name = "新会话"
		}
		sess := &session.Session{UserID: userID, Name: name}
		if err := s.pgStore.CreateSession(ctx, sess); err != nil {
			log.Printf("command /new: %v", err)
			return "", fmt.Errorf("创建失败")
		}
		return fmt.Sprintf("会话已创建: %s (%s)", sess.Name, sess.ID[:8]), nil
	case "/list":
		sessions, err := s.pgStore.ListSessions(ctx, userID)
		if err != nil {
			return "", fmt.Errorf("获取列表失败")
		}
		if len(sessions) == 0 {
			return "暂无会话，输入 /new <名称> 创建一个", nil
		}
		msg := "你的会话:\n"
		for _, sess := range sessions {
			msg += fmt.Sprintf("- %s (%s)\n", sess.Name, sess.ID[:8])
		}
		return msg, nil
	case "/switch":
		return "会话切换功能请使用卡片界面。输入 /list 查看可用会话。", nil
	case "/delete":
		if args == "" {
			return "格式: /delete <会话ID>", nil
		}
		if err := s.pgStore.DeleteSession(ctx, args); err != nil {
			return "", fmt.Errorf("删除失败: %v", err)
		}
		s.routeStore.Unbind(ctx, args)
		return "会话已删除", nil
	case "/history":
		return "历史查询请使用卡片界面查看。", nil
	default:
		return fmt.Sprintf("未知命令: %s\n输入 /help 查看可用命令", cmd), nil
	}
}

// readBody reads the full HTTP request body.
func readBody(r *http.Request) ([]byte, error) {
	if r.ContentLength <= 0 {
		var raw json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
			return nil, err
		}
		return raw, nil
	}
	body := make([]byte, r.ContentLength)
	if _, err := r.Body.Read(body); err != nil {
		return nil, err
	}
	return body, nil
}
