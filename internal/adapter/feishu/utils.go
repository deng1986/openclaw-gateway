package feishu

import "encoding/json"

// parseCommand extracts a command from user text.
// Commands start with / and are split into cmd and args.
func parseCommand(text string) (cmd string, args string) {
	if len(text) == 0 || text[0] != '/' {
		return "", ""
	}
	for i := 1; i < len(text); i++ {
		if text[i] == ' ' {
			return text[:i], text[i+1:]
		}
	}
	return text, ""
}

// truncateForLog limits a string for log output (rune-safe).
func truncateForLog(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max]) + "..."
}

// ParseCardCallback parses a Feishu card action callback from raw JSON.
func ParseCardCallback(raw []byte) (*FeishuCardCallback, error) {
	var cb FeishuCardCallback
	if err := json.Unmarshal(raw, &cb); err != nil {
		return nil, err
	}
	return &cb, nil
}
