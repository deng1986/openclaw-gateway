// Package feishu — Command handler: routes /commands to OpenClaw sessions API.
//
// Architecture:
//
//	SDK WS event → ParseCommand() → CommandRouter.Handle() → OpenClaw HTTP API
//	                                                       → Card JSON response
//
// Commands:
//
//	/list              → GET OpenClaw sessions → session list card
//	/switch <keyword>  → fuzzy-match session name → switch confirmation card
//	/search <keyword>  → keyword-match sessions → search result card
//	/new <name>        → POST OpenClaw create session → confirmation card
//	/help              → command reference card
//
// Session key management:
//   - Active session key cached in memory (volatile, re-reads from OpenClaw on restart)
//   - Passed to OpenClaw via x-openclaw-session-key header on message forward
package feishu

import (
	"context"
	"fmt"
	"log"
	"strings"
)

// ============================================================================
// Session data (lightweight, from OpenClaw sessions API)
// ============================================================================

// SessionInfo is a minimal session record returned by OpenClaw.
type SessionInfo struct {
	Key         string `json:"key"`          // session key (e.g. "main", "dm:peer:abc")
	Name        string `json:"name"`         // display name
	CreatedAt   string `json:"created_at"`   // ISO timestamp
	LastActive  string `json:"last_active"`  // ISO timestamp
	MessageCount int   `json:"message_count"` // number of messages
	LastPreview string `json:"last_preview"` // last message preview
}

// ============================================================================
// Session store interface (backed by OpenClaw)
// ============================================================================

// SessionStore provides access to OpenClaw's session data.
// Phase 1: reads from OpenClaw HTTP API.
// Phase 2: may add local cache for performance.
type SessionStore interface {
	// List returns all sessions for the current user.
	List(ctx context.Context) ([]SessionInfo, error)

	// Create creates a new named session.
	Create(ctx context.Context, name string) (*SessionInfo, error)

	// GetActiveKey returns the currently active session key.
	GetActiveKey() string

	// SetActiveKey sets the currently active session key.
	SetActiveKey(key string)
}

// ============================================================================
// Command router
// ============================================================================

// CommandRouter routes parsed commands to OpenClaw session operations
// and returns card JSON for Feishu display.
type CommandRouter struct {
	store      SessionStore
	activeKey  string // in-memory cache of current session key
}

// NewCommandRouter creates a new command router backed by the given session store.
func NewCommandRouter(store SessionStore) *CommandRouter {
	return &CommandRouter{
		store:     store,
		activeKey: store.GetActiveKey(),
	}
}

// Handle processes a parsed command and returns a card JSON response.
// Returns (cardJSON, error). The caller sends cardJSON to Feishu.
func (r *CommandRouter) Handle(ctx context.Context, cmd ParsedCommand) (cardJSON string, err error) {
	if !cmd.IsCommand {
		return "", fmt.Errorf("not a command")
	}

	switch cmd.Type {
	case CmdHelp:
		return r.handleHelp()
	case CmdList:
		return r.handleList(ctx)
	case CmdNew:
		return r.handleNew(ctx, cmd.Args)
	case CmdSwitch:
		return r.handleSwitch(ctx, cmd.Args)
	case CmdSearch:
		return r.handleSearch(ctx, cmd.Args)
	case CmdUnknown:
		return r.handleUnknown(cmd.RawText)
	default:
		return r.handleUnknown(cmd.RawText)
	}
}

// ============================================================================
// Command implementations
// ============================================================================

func (r *CommandRouter) handleHelp() (string, error) {
	card := BuildHelpCard()
	return card, nil
}

func (r *CommandRouter) handleList(ctx context.Context) (string, error) {
	sessions, err := r.store.List(ctx)
	if err != nil {
		log.Printf("[cmdhandler] list sessions: %v", err)
		return BuildErrorCard("暂时无法获取会话列表，请稍后重试"), nil
	}

	card := BuildSessionListSimpleCard(sessions, r.activeKey)
	return card, nil
}

func (r *CommandRouter) handleNew(ctx context.Context, name string) (string, error) {
	if strings.TrimSpace(name) == "" {
		return BuildErrorCard("请指定会话名称。示例: /new 数据库迁移"), nil
	}

	sess, err := r.store.Create(ctx, strings.TrimSpace(name))
	if err != nil {
		log.Printf("[cmdhandler] create session: %v", err)
		return BuildErrorCard("创建会话失败，请稍后重试"), nil
	}

	// Auto-switch to the new session.
	r.activeKey = sess.Key
	r.store.SetActiveKey(sess.Key)

	card := BuildNewSessionCard(sess.Name, sess.Key, sess.CreatedAt)
	return card, nil
}

func (r *CommandRouter) handleSwitch(ctx context.Context, keyword string) (string, error) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return BuildErrorCard("请指定会话关键词。示例: /switch 营销"), nil
	}

	sessions, err := r.store.List(ctx)
	if err != nil {
		log.Printf("[cmdhandler] list sessions for switch: %v", err)
		return BuildErrorCard("暂时无法获取会话列表，请稍后重试"), nil
	}

	// Fuzzy match: case-insensitive substring match on session name.
	var matches []SessionInfo
	keywordLower := strings.ToLower(keyword)
	for _, s := range sessions {
		if strings.Contains(strings.ToLower(s.Name), keywordLower) {
			matches = append(matches, s)
		}
	}

	switch {
	case len(matches) == 0:
		return BuildNoMatchCard(keyword), nil
	case len(matches) == 1:
		// Exact single match → switch.
		r.activeKey = matches[0].Key
		r.store.SetActiveKey(matches[0].Key)
		return BuildSwitchConfirmCard(matches[0]), nil
	default:
		// Multiple matches → ask user to be more specific.
		return BuildSwitchMultipleCard(keyword, matches), nil
	}
}

func (r *CommandRouter) handleSearch(ctx context.Context, keyword string) (string, error) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return BuildErrorCard("请指定搜索关键词。示例: /search 登录"), nil
	}

	sessions, err := r.store.List(ctx)
	if err != nil {
		log.Printf("[cmdhandler] list sessions for search: %v", err)
		return BuildErrorCard("暂时无法搜索会话，请稍后重试"), nil
	}

	// Match: keyword in session name (case-insensitive).
	var matches []SessionInfo
	keywordLower := strings.ToLower(keyword)
	for _, s := range sessions {
		if strings.Contains(strings.ToLower(s.Name), keywordLower) {
			matches = append(matches, s)
		}
	}

	if len(matches) == 0 {
		return BuildNoMatchCard(keyword), nil
	}

	return BuildSearchResultCard(keyword, matches), nil
}

func (r *CommandRouter) handleUnknown(rawText string) (string, error) {
	return BuildUnknownCommandCard(rawText), nil
}

// ============================================================================
// Active session key access
// ============================================================================

// ActiveKey returns the currently active session key (for forwarding to OpenClaw).
func (r *CommandRouter) ActiveKey() string {
	return r.activeKey
}
