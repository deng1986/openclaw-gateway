// Package feishu — Command handler: routes /commands to OpenClaw sessions API.
//
// Architecture:
//
//	SDK WS event → ParseCommand() → CommandRouter.Handle() → OpenClaw HTTP API
//	                                                       → Card JSON response
//
// Commands (under /gw prefix; OpenClaw handles the rest):
//
//	/gw list              → GET OpenClaw sessions → session list card
//	/gw switch <keyword>  → fuzzy-match session name → switch confirmation card
//	/gw search <keyword>  → keyword-match sessions → search result card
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
	Key            string `json:"key"`             // session key (e.g. "main", "dm:peer:abc")
	Name           string `json:"name"`            // display name
	CreatedAt      string `json:"created_at"`      // ISO timestamp
	LastActive     string `json:"last_active"`     // ISO timestamp
	MessageCount   int    `json:"message_count"`   // number of messages
	LastPreview    string `json:"last_preview"`    // last message preview
	TranscriptPath string `json:"-"`               // JSONL transcript file path (internal)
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
	case CmdGw:
		return r.handleGw(ctx, cmd.Args, cmd.RawText)
	case CmdUnknown:
		return r.handleUnknown(cmd.RawText)
	default:
		return r.handleUnknown(cmd.RawText)
	}
}

// handleGw dispatches /gw subcommands.
// args is everything after "/gw ", e.g. "list" or "switch 营销".
func (r *CommandRouter) handleGw(ctx context.Context, args, rawText string) (string, error) {
	subcmd, remain := parseSubCommand(args)
	switch subcmd {
	case "list":
		return r.handleList(ctx)
	case "switch":
		return r.handleSwitch(ctx, remain)
	case "search":
		return r.handleSearch(ctx, remain)
	default:
		return r.handleUnknown(rawText)
	}
}

// parseSubCommand splits "/gw <subcmd> [args...]".
// Returns (subcommand, remaining-args).
// Example: "switch 营销报告" → ("switch", "营销报告")
// Example: "list" → ("list", "")
func parseSubCommand(args string) (subcmd, remain string) {
	args = strings.TrimSpace(args)
	if args == "" {
		return "", ""
	}
	parts := strings.SplitN(args, " ", 2)
	subcmd = strings.ToLower(parts[0])
	if len(parts) > 1 {
		remain = strings.TrimSpace(parts[1])
	}
	return subcmd, remain
}

// ============================================================================
// Command implementations
// ============================================================================

func (r *CommandRouter) handleList(ctx context.Context) (string, error) {
	sessions, err := r.store.List(ctx)
	if err != nil {
		log.Printf("[cmdhandler] list sessions: %v", err)
		return BuildErrorCard("暂时无法获取会话列表，请稍后重试"), nil
	}

	card := BuildSessionListSimpleCard(sessions, r.activeKey)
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

	// Fuzzy match: case-insensitive substring match on session name, preview text, or key.
	var matches []SessionInfo
	keywordLower := strings.ToLower(keyword)
	for _, s := range sessions {
		if strings.Contains(strings.ToLower(s.Name), keywordLower) ||
			strings.Contains(strings.ToLower(s.LastPreview), keywordLower) ||
			strings.Contains(strings.ToLower(s.Key), keywordLower) {
			// Refresh preview with keyword-aware snippet so the switch-multiple
			// card shows context the user actually searched for.
			if s.TranscriptPath != "" && s.LastPreview != "" {
				s.LastPreview = ReadSessionPreviewWithKeyword(s.TranscriptPath, keyword)
			}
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

	// Match: keyword in session name OR preview text (case-insensitive).
	// Key is excluded from search — it's a machine identifier, not a human search target.
	var matches []SessionInfo
	keywordLower := strings.ToLower(keyword)
	for _, s := range sessions {
		if strings.Contains(strings.ToLower(s.Name), keywordLower) ||
			strings.Contains(strings.ToLower(s.LastPreview), keywordLower) {
			// Refresh preview with keyword-aware snippet — shows the message
			// that actually contains the search term, not just the longest one.
			if s.TranscriptPath != "" {
				s.LastPreview = ReadSessionPreviewWithKeyword(s.TranscriptPath, keyword)
			}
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
