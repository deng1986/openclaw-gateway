// Package feishu — Simple display-only cards for text commands.
//
// Unlike card.go (which builds button-interaction cards requiring HTTP callbacks),
// these cards are pure display content — they show information without interactive
// buttons. The user interacts through text commands (/list, /switch, etc.).
//
// Each function returns a JSON string suitable for sending via Feishu REST API:
//
//	POST /open-apis/im/v1/messages
//	{"msg_type":"interactive","card":<cardJSON>}
package feishu

import (
	"encoding/json"
	"fmt"
	"strings"
)

// ============================================================================
// Card builders — one per command
// ============================================================================

// BuildHelpCard builds the /help command reference card.
func BuildHelpCard() string {
	return marshalSimpleCard(simpleCard{
		Header: &simpleHeader{
			Title:    "会话管理 — 可用命令",
			Template: "blue",
		},
		Elements: []simpleElement{
			{Tag: "div", Text: s("**命令列表**")},
			{Tag: "div", Text: s(
				"**/list** — 列出所有会话\n" +
				"**/switch 关键词** — 按名称切换会话\n" +
				"**/search 关键词** — 搜索会话\n" +
				"**/new 名称** — 创建新会话\n" +
				"**/help** — 显示此帮助",
			)},
			{Tag: "hr"},
			{Tag: "note", Text: s("直接发消息即可与 AI 对话，当前会话自动保持上下文")},
		},
	})
}

// BuildSessionListSimpleCard builds the /list result card.
// Highlights the active session with a marker.
func BuildSessionListSimpleCard(sessions []SessionInfo, activeKey string) string {
	if len(sessions) == 0 {
		return marshalSimpleCard(simpleCard{
			Header: &simpleHeader{
				Title:    "暂无会话",
				Template: "blue",
			},
			Elements: []simpleElement{
				{Tag: "div", Text: s("你还没有创建任何会话。\n\n用 **/new 名称** 创建第一个会话开始工作。")},
			},
		})
	}

	// Limit to 10 most recent sessions.
	maxShow := 10
	total := len(sessions)
	displayed := sessions
	truncated := false
	if total > maxShow {
		displayed = sessions[:maxShow]
		truncated = true
	}

	var elements []simpleElement

	// Session rows.
	for _, sess := range displayed {
		isActive := sess.Key == activeKey
		prefix := ""
		if isActive {
			prefix = "● "
		}
		line := fmt.Sprintf("**%s%s**\n%s · %d 条消息",
			prefix, sess.Name, sess.LastActive, sess.MessageCount)
		if sess.LastPreview != "" {
			line += fmt.Sprintf("\n最后：_%s_", truncateStr(sess.LastPreview, 60))
		}
		elements = append(elements, simpleElement{Tag: "div", Text: s(line)})
		// Add divider between sessions (except last).
		// Not adding HRs to keep card compact.
	}

	// Truncation note.
	if truncated {
		elements = append(elements, simpleElement{
			Tag:  "note",
			Text: s(fmt.Sprintf("仅显示最近 %d 条，共 %d 个会话", maxShow, total)),
		})
	}

	// Footer hint.
	elements = append(elements, simpleElement{
		Tag:  "note",
		Text: s("/switch 关键词 切换 · /search 关键词 搜索 · /new 名称 创建"),
	})

	headerTitle := fmt.Sprintf("会话列表 (共 %d 个)", total)
	return marshalSimpleCard(simpleCard{
		Header:   &simpleHeader{Title: headerTitle, Template: "blue"},
		Elements: elements,
	})
}

// BuildNewSessionCard builds the /new confirmation card.
func BuildNewSessionCard(name, key, createdAt string) string {
	return marshalSimpleCard(simpleCard{
		Header: &simpleHeader{
			Title:    "新会话已创建",
			Template: "green",
		},
		Elements: []simpleElement{
			{Tag: "div", Fields: []simpleField{
				{IsShort: true, Text: value("**会话名称**", name)},
				{IsShort: true, Text: value("**会话 ID**", truncateIDSimple(key))},
			}},
			{Tag: "div", Text: s(fmt.Sprintf("创建时间：%s", createdAt))},
			{Tag: "hr"},
			{Tag: "note", Text: s("已自动切换到此会话。现在可以开始对话了。")},
		},
	})
}

// BuildSwitchConfirmCard builds the /switch confirmation card for a single match.
func BuildSwitchConfirmCard(sess SessionInfo) string {
	return marshalSimpleCard(simpleCard{
		Header: &simpleHeader{
			Title:    "已切换会话",
			Template: "green",
		},
		Elements: []simpleElement{
			{Tag: "div", Fields: []simpleField{
				{IsShort: true, Text: value("**会话名称**", sess.Name)},
				{IsShort: true, Text: value("**会话 ID**", truncateIDSimple(sess.Key))},
			}},
			{Tag: "div", Fields: []simpleField{
				{IsShort: true, Text: value("**消息数**", fmt.Sprintf("%d 条", sess.MessageCount))},
				{IsShort: true, Text: value("**最后活动**", sess.LastActive)},
			}},
			{Tag: "hr"},
			{Tag: "note", Text: s("接下来的对话将在此会话上下文中进行。用 /list 查看所有会话。")},
		},
	})
}

// BuildSwitchMultipleCard builds the card shown when /switch matches multiple sessions.
func BuildSwitchMultipleCard(keyword string, matches []SessionInfo) string {
	var elements []simpleElement
	elements = append(elements, simpleElement{
		Tag: "div",
		Text: s(fmt.Sprintf("\"%s\" 匹配到 **%d 个会话**：", keyword, len(matches))),
	})

	for _, m := range matches {
		elements = append(elements, simpleElement{
			Tag: "div",
			Text: s(fmt.Sprintf("• **%s** — %s", m.Name, m.LastActive)),
		})
	}

	elements = append(elements,
		simpleElement{Tag: "hr"},
		simpleElement{Tag: "note", Text: s("请输入更精确的关键词重新切换，或 /list 查看全部")},
	)

	return marshalSimpleCard(simpleCard{
		Header: &simpleHeader{
			Title:    "匹配到多个会话",
			Template: "yellow",
		},
		Elements: elements,
	})
}

// BuildNoMatchCard builds the card when no session matches the keyword.
func BuildNoMatchCard(keyword string) string {
	return marshalSimpleCard(simpleCard{
		Header: &simpleHeader{
			Title:    "未找到",
			Template: "red",
		},
		Elements: []simpleElement{
			{Tag: "div", Text: s(fmt.Sprintf("没有找到匹配 \"%s\" 的会话。", keyword))},
			{Tag: "hr"},
			{Tag: "note", Text: s("用 /list 查看所有会话 · /new 名称 创建新会话")},
		},
	})
}

// BuildSearchResultCard builds the /search result card.
func BuildSearchResultCard(keyword string, matches []SessionInfo) string {
	title := fmt.Sprintf("\"%s\" — 找到 %d 个会话", keyword, len(matches))

	var elements []simpleElement
	for _, m := range matches {
		line := fmt.Sprintf("**%s**\n%s · %d 条消息", m.Name, m.LastActive, m.MessageCount)
		if m.LastPreview != "" {
			line += fmt.Sprintf("\n匹配：_%s_", truncateStr(m.LastPreview, 60))
		}
		elements = append(elements, simpleElement{Tag: "div", Text: s(line)})
	}

	elements = append(elements,
		simpleElement{Tag: "hr"},
		simpleElement{Tag: "note", Text: s("用 /switch 名称 切换到目标会话")},
	)

	return marshalSimpleCard(simpleCard{
		Header:   &simpleHeader{Title: title, Template: "blue"},
		Elements: elements,
	})
}

// BuildUnknownCommandCard builds the card for unknown commands.
func BuildUnknownCommandCard(rawText string) string {
	return marshalSimpleCard(simpleCard{
		Header: &simpleHeader{
			Title:    "未知命令",
			Template: "yellow",
		},
		Elements: []simpleElement{
			{Tag: "div", Text: s(fmt.Sprintf("无法识别命令: %s", rawText))},
			{Tag: "hr"},
			{Tag: "note", Text: s("输入 /help 查看可用命令列表")},
		},
	})
}

// BuildErrorCard builds a generic error card.
// This replaces the old card.go BuildErrorCard for the new command-based flow.
func BuildErrorCard(message string) string {
	return marshalSimpleCard(simpleCard{
		Header: &simpleHeader{
			Title:    "出错了",
			Template: "red",
		},
		Elements: []simpleElement{
			{Tag: "div", Text: s(message)},
			{Tag: "hr"},
			{Tag: "note", Text: s("输入 /help 查看可用命令")},
		},
	})
}

// ============================================================================
// Simple card JSON structures (minimal, no button interaction)
// ============================================================================

type simpleCard struct {
	Header   *simpleHeader   `json:"header,omitempty"`
	Elements []simpleElement `json:"elements"`
}

type simpleHeader struct {
	Title    string `json:"title"`
	Template string `json:"template,omitempty"` // "blue", "green", "red", "yellow"
}

type simpleElement struct {
	Tag    string         `json:"tag"`
	Text   *simpleText    `json:"text,omitempty"`
	Fields []simpleField  `json:"fields,omitempty"`
}

type simpleField struct {
	IsShort bool       `json:"is_short"`
	Text    simpleText `json:"text"`
}

type simpleText struct {
	Tag     string `json:"tag"`               // "plain_text" or "lark_md"
	Content string `json:"content"`
}

// ============================================================================
// Helpers
// ============================================================================

// s creates a lark_md text (supports markdown formatting).
func s(content string) *simpleText {
	return &simpleText{Tag: "lark_md", Content: content}
}

// value creates a field label+value pair for div fields.
func value(label, val string) simpleText {
	return simpleText{Tag: "lark_md", Content: fmt.Sprintf("%s\n%s", label, val)}
}

// marshalSimpleCard returns the card JSON string in Feishu Message Card format.
// The output is the card body only (no msg_type wrapper) — SendMessage wraps it
// in receive_id + msg_type + content for POST /open-apis/im/v1/messages.
func marshalSimpleCard(card simpleCard) string {
	// Build Feishu card JSON: {"config":{...},"header":{...},"elements":[...]}
	feishuCard := map[string]interface{}{
		"config": map[string]interface{}{
			"wide_screen_mode": true,
		},
	}
	if card.Header != nil {
		feishuCard["header"] = map[string]interface{}{
			"title": map[string]interface{}{
				"tag":     "plain_text",
				"content": card.Header.Title,
			},
		}
		if card.Header.Template != "" {
			feishuCard["header"].(map[string]interface{})["template"] = card.Header.Template
		}
	}
	elements := make([]map[string]interface{}, 0, len(card.Elements))
	for _, el := range card.Elements {
		e := map[string]interface{}{"tag": el.Tag}
		if el.Text != nil {
			if el.Tag == "note" {
				e["elements"] = []map[string]interface{}{
					{"tag": el.Text.Tag, "content": el.Text.Content},
				}
			} else {
				e["text"] = map[string]interface{}{
					"tag":     el.Text.Tag,
					"content": el.Text.Content,
				}
			}
		}
		if len(el.Fields) > 0 {
			fields := make([]map[string]interface{}, 0, len(el.Fields))
			for _, f := range el.Fields {
				fields = append(fields, map[string]interface{}{
					"is_short": f.IsShort,
					"text": map[string]interface{}{
						"tag":     f.Text.Tag,
						"content": f.Text.Content,
					},
				})
			}
			e["fields"] = fields
		}
		elements = append(elements, e)
	}
	feishuCard["elements"] = elements

	b, err := json.Marshal(feishuCard)
	if err != nil {
		return `{"config":{"wide_screen_mode":true},"header":{"title":{"tag":"plain_text","content":"Error"},"template":"red"},"elements":[{"tag":"div","text":{"tag":"lark_md","content":"卡片构建失败"}}]}`
	}
	return string(b)
}

func truncateIDSimple(key string) string {
	if len(key) <= 12 {
		return key
	}
	return key[:12] + "..."
}

func truncateStr(s string, maxLen int) string {
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	return string(runes[:maxLen]) + "..."
}

// escapeJSON safely escapes a string for JSON embedding.
func escapeJSON(s string) string {
	b, _ := json.Marshal(s)
	return strings.Trim(string(b), `"`)
}
