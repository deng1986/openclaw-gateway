package feishu

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// ============================================================================
// E2E simulation: full command pipeline without Feishu connectivity
// ============================================================================

func newTestRouter() *CommandRouter {
	return NewCommandRouter(NewMemSessionStore())
}

// TestE2E_List verifies /gw list with 3 pre-seeded sessions.
func TestE2E_List(t *testing.T) {
	router := newTestRouter()
	cmd := ParseCommand("/gw list")

	cardJSON, err := router.Handle(context.Background(), cmd)
	if err != nil {
		t.Fatalf("handle /gw list: %v", err)
	}

	card := parseFeishuCard(t, cardJSON)
	assertHeader(t, card, "会话列表 (共 3 个)", "")

	elements := card["elements"].([]interface{})
	// Verify all 3 test sessions appear
	foundMarketing := false
	foundLogin := false
	foundDB := false
	for _, el := range elements {
		e := el.(map[string]interface{})
		if text, ok := getElementText(e); ok {
			if strings.Contains(text, "Q2营销报告分析") {
				foundMarketing = true
			}
			if strings.Contains(text, "登录页面优化") {
				foundLogin = true
			}
			if strings.Contains(text, "数据库迁移方案") {
				foundDB = true
			}
		}
	}
	if !foundMarketing {
		t.Error("list card missing 'Q2营销报告分析' session")
	}
	if !foundLogin {
		t.Error("list card missing '登录页面优化' session")
	}
	if !foundDB {
		t.Error("list card missing '数据库迁移方案' session")
	}
}

// TestE2E_Switch_SingleMatch simulates /gw switch matching exactly one session.
func TestE2E_Switch_SingleMatch(t *testing.T) {
	router := newTestRouter()
	cmd := ParseCommand("/gw switch 营销")

	cardJSON, err := router.Handle(context.Background(), cmd)
	if err != nil {
		t.Fatalf("handle /gw switch 营销: %v", err)
	}

	card := parseFeishuCard(t, cardJSON)
	assertHeader(t, card, "已切换会话", "green")

	// Verify the correct session name appears
	found := findTextInCard(t, card, "Q2营销报告分析")
	if !found {
		t.Error("switch card should contain 'Q2营销报告分析'")
	}

	// Verify active key was updated
	if router.ActiveKey() != "sess_marketing_001" {
		t.Errorf("active key should be sess_marketing_001, got %s", router.ActiveKey())
	}
}

// TestE2E_Switch_NoMatch simulates /gw switch with no matching session.
func TestE2E_Switch_NoMatch(t *testing.T) {
	router := newTestRouter()
	cmd := ParseCommand("/gw switch xyznotfound")

	cardJSON, err := router.Handle(context.Background(), cmd)
	if err != nil {
		t.Fatalf("handle /gw switch xyznotfound: %v", err)
	}

	card := parseFeishuCard(t, cardJSON)
	assertHeader(t, card, "未找到", "red")

	found := findTextInCard(t, card, "没有找到匹配")
	if !found {
		t.Error("no-match card should contain guidance text")
	}

	// Active key should NOT change on no-match
	if router.ActiveKey() != "sess_marketing_001" {
		t.Errorf("active key should remain sess_marketing_001 on no-match, got %s", router.ActiveKey())
	}
}

// TestE2E_Switch_MultipleMatch simulates /gw switch with ambiguous keyword
// matching multiple session names.
func TestE2E_Switch_MultipleMatch(t *testing.T) {
	router := newTestRouter()
	// Add sessions with overlapping names to trigger multi-match.
	router.store.Create(context.Background(), "营销数据分析")
	router.store.Create(context.Background(), "营销活动策划")

	// "营销" appears in 3 names: "Q2营销报告分析", "营销数据分析", "营销活动策划"
	cmd := ParseCommand("/gw switch 营销")

	cardJSON, err := router.Handle(context.Background(), cmd)
	if err != nil {
		t.Fatalf("handle /gw switch 营销: %v", err)
	}

	card := parseFeishuCard(t, cardJSON)
	assertHeader(t, card, "匹配到多个会话", "yellow")
}

// TestE2E_Search verifies /gw search finds sessions by keyword.
func TestE2E_Search(t *testing.T) {
	router := newTestRouter()

	// Search for "迁移"
	cmd := ParseCommand("/gw search 迁移")
	cardJSON, err := router.Handle(context.Background(), cmd)
	if err != nil {
		t.Fatalf("handle /gw search 迁移: %v", err)
	}

	card := parseFeishuCard(t, cardJSON)
	assertHeader(t, card, "\"迁移\" — 找到 1 个会话", "")

	foundDB := findTextInCard(t, card, "数据库迁移方案")
	if !foundDB {
		t.Error("search should find '数据库迁移方案'")
	}

	// Search for something that doesn't exist
	cmd2 := ParseCommand("/gw search nonexistent12345")
	cardJSON2, err := router.Handle(context.Background(), cmd2)
	if err != nil {
		t.Fatalf("handle /gw search nonexistent: %v", err)
	}
	card2 := parseFeishuCard(t, cardJSON2)
	assertHeader(t, card2, "未找到", "red")
}

// TestE2E_UnknownCommand verifies unknown commands produce help guidance.
func TestE2E_UnknownCommand(t *testing.T) {
	router := newTestRouter()
	cmd := ParseCommand("/foobar")

	cardJSON, err := router.Handle(context.Background(), cmd)
	if err != nil {
		t.Fatalf("handle unknown command: %v", err)
	}

	card := parseFeishuCard(t, cardJSON)
	assertHeader(t, card, "未知命令", "yellow")

	found := findTextInCard(t, card, "/gw list")
	if !found {
		t.Error("unknown command card should suggest /gw list")
	}
}

// ============================================================================
// Card format validation (Feishu Message Card schema)
// ============================================================================

// TestCardJSON_ValidFeishuFormat checks every card builder output matches
// the Feishu Message Card JSON schema requirements.
func TestCardJSON_ValidFeishuFormat(t *testing.T) {
	tests := []struct {
		name     string
		cardJSON string
	}{
		{"list", BuildSessionListSimpleCard(NewMemSessionStore().sessions, "sess_marketing_001")},
		{"switch_confirm", BuildSwitchConfirmCard(SessionInfo{Key: "sess_test_001", Name: "测试会话", LastPreview: "preview"})},
		{"switch_multiple", BuildSwitchMultipleCard("关键词", []SessionInfo{
			{Key: "key_a", Name: "会话A", LastPreview: "预览A"},
			{Key: "key_b", Name: "会话B", LastPreview: "预览B"},
		})},
		{"no_match", BuildNoMatchCard("xyz")},
		{"search_results", BuildSearchResultCard("关键词", []SessionInfo{
			{Key: "key_c", Name: "会话C", LastPreview: "预览C"},
		})},
		{"unknown_cmd", BuildUnknownCommandCard("/foobar")},
		{"error", BuildErrorCard("测试错误消息")},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			card := parseFeishuCard(t, tt.cardJSON)

			// Required: "config" with wide_screen_mode
			config, ok := card["config"].(map[string]interface{})
			if !ok {
				t.Fatal("card missing 'config' field")
			}
			if _, ok := config["wide_screen_mode"]; !ok {
				t.Error("card.config missing 'wide_screen_mode'")
			}

			// Required: "elements" array
			elements, ok := card["elements"].([]interface{})
			if !ok || len(elements) == 0 {
				t.Fatal("card missing non-empty 'elements' array")
			}

			// Header validation (if present)
			if header, ok := card["header"].(map[string]interface{}); ok {
				if title, ok := header["title"].(map[string]interface{}); ok {
					if tag, _ := title["tag"].(string); tag != "plain_text" {
						t.Errorf("header.title.tag should be 'plain_text', got %q", tag)
					}
					if content, _ := title["content"].(string); content == "" {
						t.Error("header.title.content should not be empty")
					}
				}
			}
		})
	}
}

// TestCardJSON_IsValidJSON verifies all card outputs are parseable JSON.
func TestCardJSON_IsValidJSON(t *testing.T) {
	cards := []string{
		BuildSessionListSimpleCard(NewMemSessionStore().sessions, "sess_marketing_001"),
		BuildSwitchConfirmCard(SessionInfo{Key: "test_key", Name: "test", LastPreview: "preview"}),
		BuildSwitchMultipleCard("kw", []SessionInfo{}),
		BuildNoMatchCard("kw"),
		BuildSearchResultCard("kw", []SessionInfo{}),
		BuildUnknownCommandCard("/foo"),
		BuildErrorCard("err"),
	}

	for i, cardJSON := range cards {
		if !json.Valid([]byte(cardJSON)) {
			t.Errorf("card %d: invalid JSON: %s", i, truncateForLog(cardJSON, 100))
		}
	}
}

// ============================================================================
// ParseCommand regression tests
// ============================================================================

func TestParseCommand_AllCommands(t *testing.T) {
	tests := []struct {
		input    string
		wantType CommandType
		wantArgs string
	}{
		// Gateway /gw subcommands
		{"/gw list", CmdGw, "list"},
		{"/gw switch 营销", CmdGw, "switch 营销"},
		{"/gw search 数据库", CmdGw, "search 数据库"},
		{"/gw", CmdGw, ""},
		{"/GW list", CmdGw, "list"}, // case insensitive

		// Non-Gateway commands → OpenClaw
		{"普通消息", CmdUnknown, ""},
		{"/help", CmdUnknown, ""},
		{"/new test", CmdUnknown, "test"},
		{"/list", CmdUnknown, ""},     // bare /list not intercepted (must be /gw list)
		{"/switch x", CmdUnknown, "x"}, // bare /switch not intercepted
		{"/search y", CmdUnknown, "y"}, // bare /search not intercepted
		{"/foobar", CmdUnknown, ""},    // unknown command
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			parsed := ParseCommand(tt.input)
			if parsed.Type != tt.wantType {
				t.Errorf("ParseCommand(%q).Type = %s, want %s", tt.input, parsed.Type, tt.wantType)
			}
			if tt.wantType != CmdUnknown && parsed.Args != tt.wantArgs {
				t.Errorf("ParseCommand(%q).Args = %q, want %q", tt.input, parsed.Args, tt.wantArgs)
			}
		})
	}
}

// ============================================================================
// Helpers
// ============================================================================

func parseFeishuCard(t *testing.T, cardJSON string) map[string]interface{} {
	t.Helper()
	var card map[string]interface{}
	if err := json.Unmarshal([]byte(cardJSON), &card); err != nil {
		t.Fatalf("parse card JSON: %v\nraw: %s", err, truncateForLog(cardJSON, 300))
	}
	return card
}

func assertHeader(t *testing.T, card map[string]interface{}, wantTitle string, wantTemplate string) {
	t.Helper()
	header, ok := card["header"].(map[string]interface{})
	if !ok {
		t.Fatalf("card missing header: keys=%v", mapKeys(card))
	}
	title, ok := header["title"].(map[string]interface{})
	if !ok {
		t.Fatal("header missing title")
	}
	content, _ := title["content"].(string)
	if content != wantTitle {
		t.Errorf("header title: got %q, want %q", content, wantTitle)
	}
	if wantTemplate != "" {
		tmpl, _ := header["template"].(string)
		if tmpl != wantTemplate {
			t.Errorf("header template: got %q, want %q", tmpl, wantTemplate)
		}
	}
}

func getElementText(el map[string]interface{}) (string, bool) {
	if text, ok := el["text"].(map[string]interface{}); ok {
		if content, ok := text["content"].(string); ok {
			return content, true
		}
	}
	// "note" elements have nested "elements" array
	if elements, ok := el["elements"].([]interface{}); ok {
		for _, sub := range elements {
			if s, ok := sub.(map[string]interface{}); ok {
				if content, ok := s["content"].(string); ok {
					return content, true
				}
			}
		}
	}
	// "div" elements with "fields" (used by switch confirm card)
	if fields, ok := el["fields"].([]interface{}); ok {
		for _, f := range fields {
			if fm, ok := f.(map[string]interface{}); ok {
				if text, ok := fm["text"].(map[string]interface{}); ok {
					if content, ok := text["content"].(string); ok {
						return content, true
					}
				}
			}
		}
	}
	return "", false
}

func findTextInCard(t *testing.T, card map[string]interface{}, keyword string) bool {
	t.Helper()
	elements, _ := card["elements"].([]interface{})
	for _, el := range elements {
		e, _ := el.(map[string]interface{})
		if text, ok := getElementText(e); ok && strings.Contains(text, keyword) {
			return true
		}
	}
	return false
}

func mapKeys(m map[string]interface{}) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}
