package agenttranscript

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// MarshalOpenCodeArchiveRecord is the shared wire projection of one durable
// OpenCode message row and its ordered part rows. OpenCode stores the same
// records in both v1 (message/part) and v2 (session_message/session_part)
// SQLite schemas; consumers use this function instead of defining a private
// archive envelope.
func MarshalOpenCodeArchiveRecord(sessionID string, info json.RawMessage, parts []json.RawMessage) ([]byte, error) {
	info = bytes.TrimSpace(info)
	if len(info) == 0 || !json.Valid(info) || bytes.Equal(info, []byte("null")) {
		return nil, fmt.Errorf("OpenCode message info is not a JSON object")
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(info, &object); err != nil || object == nil {
		return nil, fmt.Errorf("OpenCode message info is not a JSON object")
	}
	if _, ok := object["sessionID"]; !ok && sessionID != "" {
		encoded, _ := json.Marshal(sessionID)
		object["sessionID"] = encoded
	}
	if parts == nil {
		parts = []json.RawMessage{}
	}
	for index, part := range parts {
		if !json.Valid(part) {
			return nil, fmt.Errorf("OpenCode part %d is not JSON", index)
		}
	}
	return json.Marshal(struct {
		Info  map[string]json.RawMessage `json:"info"`
		Parts []json.RawMessage          `json:"parts"`
	}{Info: object, Parts: parts})
}
