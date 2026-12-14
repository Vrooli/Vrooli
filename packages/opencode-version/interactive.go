package opencodeversion

import (
	"encoding/json"
	"errors"
	"strings"
)

// MergeInteractiveModel selects the OpenCode 2 TUI model without replacing
// the caller's provider configuration. Config content can include credentials:
// never return parse diagnostics containing the input or put it in argv.
func MergeInteractiveModel(existing, model string) (string, error) {
	doc := map[string]json.RawMessage{}
	if strings.TrimSpace(existing) != "" {
		if err := json.Unmarshal([]byte(existing), &doc); err != nil || doc == nil {
			return "", errors.New("OPENCODE_CONFIG_CONTENT must be a JSON object")
		}
	}
	doc["model"], _ = json.Marshal(model)
	encoded, err := json.Marshal(doc)
	if err != nil {
		return "", errors.New("could not encode OpenCode configuration")
	}
	return string(encoded), nil
}
