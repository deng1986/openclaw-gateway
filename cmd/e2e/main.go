// E2E runner — exercises the full command pipeline without Feishu connectivity.
// Works around Go 1.16 dyld issue that prevents go test on macOS.
//
// Usage: go run ./cmd/e2e/
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	feishu "gateway/internal/adapter/feishu"
)

var failed int

func main() {
	router := feishu.NewCommandRouter(feishu.NewMemSessionStore())

	fmt.Println("=== E2E: /gw commands ===")

	// 1. /gw list
	runCmd("gw-list", router, "/gw list", func(card map[string]interface{}) {
		assertHeader(card, "会话列表", "")
		assertText(card, "Q2营销报告分析", "marketing session")
		assertText(card, "登录页面优化", "login session")
		assertText(card, "数据库迁移方案", "db migration session")
	})

	// 2. /gw switch (single match)
	runCmd("gw-switch-single", router, "/gw switch 营销", func(card map[string]interface{}) {
		assertHeader(card, "已切换会话", "green")
		assertText(card, "Q2营销报告分析", "correct session")
		if router.ActiveKey() != "sess_marketing_001" {
			bad("active key: got %s, want sess_marketing_001", router.ActiveKey())
		}
	})

	// 3. /gw switch (no match)
	runCmd("gw-switch-nomatch", router, "/gw switch xyznotfound", func(card map[string]interface{}) {
		assertHeader(card, "未找到", "red")
		if router.ActiveKey() != "sess_marketing_001" {
			bad("active key should remain sess_marketing_001 on no-match, got %s", router.ActiveKey())
		}
	})

	// 4. /gw switch (multiple match)
	runCmd("gw-switch-multi", router, "/gw switch sess", func(card map[string]interface{}) {
		assertHeader(card, "匹配到多个会话", "yellow")
	})

	// 5. /gw search (found)
	runCmd("gw-search-found", router, "/gw search 迁移", func(card map[string]interface{}) {
		assertHeader(card, "\"迁移\" — 找到 1 个会话", "")
		assertText(card, "数据库迁移方案", "search result")
	})

	// 6. /gw search (not found)
	runCmd("gw-search-empty", router, "/gw search nonexistent12345", func(card map[string]interface{}) {
		assertHeader(card, "未找到", "red")
	})

	// 7. Unknown command
	runCmd("gw-unknown", router, "/foobar", func(card map[string]interface{}) {
		assertHeader(card, "未知命令", "yellow")
		assertText(card, "/gw list", "suggests /gw list")
	})

	// 8. ParseCommand: /gw => CmdGw
	parsed := feishu.ParseCommand("/gw list")
	if parsed.Type != feishu.CmdGw || parsed.Args != "list" {
		bad("ParseCommand(/gw list): type=%s args=%s", parsed.Type, parsed.Args)
	} else {
		ok("ParseCommand /gw list → CmdGw, args='list'")
	}

	// 9. ParseCommand: bare /list => CmdUnknown (passes through)
	parsed2 := feishu.ParseCommand("/list")
	if parsed2.Type != feishu.CmdUnknown {
		bad("ParseCommand(/list): should be CmdUnknown, got %s", parsed2.Type)
	} else {
		ok("ParseCommand /list → CmdUnknown (passes through)")
	}

	// 10. Card format validation
	fmt.Println("\n=== Card JSON format ===")
	cards := []struct {
		name, json string
	}{
		{"list", func() string {
			sessions, _ := feishu.NewMemSessionStore().List(context.Background())
			return feishu.BuildSessionListSimpleCard(sessions, "sess_marketing_001")
		}()},
		{"switch_confirm", feishu.BuildSwitchConfirmCard(feishu.SessionInfo{Key: "k", Name: "n", LastPreview: "p"})},
		{"switch_multi", feishu.BuildSwitchMultipleCard("kw", []feishu.SessionInfo{{Key: "a", Name: "A"}})},
		{"no_match", feishu.BuildNoMatchCard("xyz")},
		{"search", feishu.BuildSearchResultCard("kw", []feishu.SessionInfo{{Key: "c", Name: "C"}})},
		{"unknown", feishu.BuildUnknownCommandCard("/foo")},
		{"error", feishu.BuildErrorCard("test error")},
	}
	allValid := true
	for _, c := range cards {
		if !json.Valid([]byte(c.json)) {
			bad("card %s: invalid JSON", c.name)
			allValid = false
			continue
		}
		var card map[string]interface{}
		json.Unmarshal([]byte(c.json), &card)
		if _, ok := card["elements"]; !ok {
			bad("card %s: missing elements", c.name)
			allValid = false
		}
	}
	if allValid {
		ok("all 7 card types valid JSON")
	}

	// 11. /gw switch empty args
	runCmd("gw-switch-empty", router, "/gw switch", func(card map[string]interface{}) {
		assertHeader(card, "出错了", "red")
	})

	// 12. /gw search empty args
	runCmd("gw-search-empty-args", router, "/gw search", func(card map[string]interface{}) {
		assertHeader(card, "出错了", "red")
	})

	// Summary
	fmt.Println()
	if failed > 0 {
		fmt.Printf("❌ %d FAILURES\n", failed)
		os.Exit(1)
	}
	fmt.Println("✅ ALL TESTS PASSED")
}

func runCmd(label string, router *feishu.CommandRouter, input string, check func(map[string]interface{})) {
	cmd := feishu.ParseCommand(input)
	cardJSON, err := router.Handle(context.Background(), cmd)
	if err != nil {
		bad("%s: handle error: %v", label, err)
		return
	}
	var card map[string]interface{}
	if err := json.Unmarshal([]byte(cardJSON), &card); err != nil {
		bad("%s: JSON parse error: %v", label, err)
		return
	}
	check(card)
}

func ok(format string, args ...interface{}) {
	fmt.Printf("  ✓ "+format+"\n", args...)
}

func bad(format string, args ...interface{}) {
	failed++
	fmt.Printf("  ✗ "+format+"\n", args...)
}

func assertHeader(card map[string]interface{}, wantTitle, wantTemplate string) {
	h, ok := card["header"].(map[string]interface{})
	if !ok {
		bad("missing header")
		return
	}
	t, ok := h["title"].(map[string]interface{})
	if !ok {
		bad("header missing title")
		return
	}
	content, _ := t["content"].(string)
	if content != wantTitle {
		bad("header title: got %q want %q", content, wantTitle)
	}
	if wantTemplate != "" {
		tmpl, _ := h["template"].(string)
		if tmpl != wantTemplate {
			bad("header template: got %q want %q", tmpl, wantTemplate)
		}
	}
}

func assertText(card map[string]interface{}, keyword, desc string) {
	found := findText(card, keyword)
	if !found {
		bad("card missing text %q (%s)", keyword, desc)
	}
}

func findText(card map[string]interface{}, keyword string) bool {
	elements, _ := card["elements"].([]interface{})
	for _, el := range elements {
		e, _ := el.(map[string]interface{})
		// Direct text element
		if txt, ok := e["text"].(map[string]interface{}); ok {
			if c, ok := txt["content"].(string); ok && strings.Contains(c, keyword) {
				return true
			}
		}
		// Note element (nested elements)
		if subs, ok := e["elements"].([]interface{}); ok {
			for _, s := range subs {
				if sm, ok := s.(map[string]interface{}); ok {
					if c, ok := sm["content"].(string); ok && strings.Contains(c, keyword) {
						return true
					}
				}
			}
		}
		// Fields element
		if fields, ok := e["fields"].([]interface{}); ok {
			for _, f := range fields {
				if fm, ok := f.(map[string]interface{}); ok {
					if txt, ok := fm["text"].(map[string]interface{}); ok {
						if c, ok := txt["content"].(string); ok && strings.Contains(c, keyword) {
							return true
						}
					}
				}
			}
		}
	}
	return false
}
