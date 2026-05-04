package feishu

import (
	"encoding/json"
	"net/http"
)

// detectEventType reads the "type" field from a Feishu callback body.
// Returns "" if the field is missing or the body is invalid.
// Used to distinguish url_verification events from card.action.trigger events.
func detectEventType(body []byte) string {
	var payload struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return ""
	}
	return payload.Type
}

// handleURLVerification responds to Feishu's URL verification challenge.
// Feishu sends: {"type":"url_verification","challenge":"xxx","token":"yyy"}
// Gateway must respond: {"challenge":"xxx"} within 3 seconds.
//
// This is triggered when configuring the callback URL in Feishu Open Platform.
func handleURLVerification(w http.ResponseWriter, body []byte) {
	var payload struct {
		Challenge string `json:"challenge"`
	}
	if err := json.Unmarshal(body, &payload); err != nil || payload.Challenge == "" {
		http.Error(w, `{"msg":"invalid verification request"}`, http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]string{"challenge": payload.Challenge})
}
