package agenttranscript

import (
	"bytes"
	"encoding/json"
)

// CodexRolloutPayload is the shared native record payload shape. Runner
// lifecycle interpretation stays with the consumer; these fields describe the
// JSON wire format so consumers do not maintain separate schema copies.
type CodexRolloutPayload struct {
	Type string `json:"type"`
	CodexRolloutSessionMeta
	Role       string                `json:"role"`
	Content    json.RawMessage       `json:"content"`
	Metadata   *CodexMessageMetadata `json:"internal_chat_message_metadata_passthrough"`
	Message    string                `json:"message"`
	TurnID     string                `json:"turn_id"`
	ThreadID   string                `json:"thread_id"`
	Name       string                `json:"name"`
	Arguments  string                `json:"arguments"`
	Input      string                `json:"input"`
	CallID     string                `json:"call_id"`
	Output     json.RawMessage       `json:"output"`
	Item       json.RawMessage       `json:"item"`
	Model      string                `json:"model"`
	Reason     string                `json:"reason"`
	Info       *CodexTokenCountInfo  `json:"info"`
	RateLimits CodexRateLimits       `json:"rate_limits"`
}

// CodexMessageMetadata captures message content kinds and provenance from a
// native rollout record.
type CodexMessageMetadata struct {
	ContentItemKinds    []string `json:"content_item_kinds"`
	ContentItemMetadata []struct {
		Provenance struct {
			Type string `json:"type"`
		} `json:"provenance"`
	} `json:"content_item_metadata"`
}

// SourceEvidence returns the message item kinds and their provider provenance.
func (m *CodexMessageMetadata) SourceEvidence() (kinds, provenance []string) {
	if m == nil {
		return nil, nil
	}
	for _, item := range m.ContentItemMetadata {
		if item.Provenance.Type != "" {
			provenance = append(provenance, item.Provenance.Type)
		}
	}
	return m.ContentItemKinds, provenance
}

// CodexTokenCountInfo is the native token_count info object.
type CodexTokenCountInfo struct {
	LastTokenUsage  *CodexUsage `json:"last_token_usage"`
	TotalTokenUsage *CodexUsage `json:"total_token_usage"`
}

// CodexUsage is the native input/output usage counter shape.
type CodexUsage struct {
	InputTokens           int `json:"input_tokens"`
	CachedInputTokens     int `json:"cached_input_tokens,omitempty"`
	CacheWriteInputTokens int `json:"cache_write_input_tokens,omitempty"`
	OutputTokens          int `json:"output_tokens"`
}

// CodexRateLimitWindow contains only bounded metadata Codex reports; it does
// not imply an absolute token ceiling.
type CodexRateLimitWindow struct {
	UsedPercent   *float64 `json:"used_percent,omitempty"`
	WindowMinutes int64    `json:"window_minutes,omitempty"`
	ResetAt       int64    `json:"reset_at,omitempty"`
	ResetsAt      int64    `json:"resets_at,omitempty"`
}

// CodexRateLimits keeps window-shaped entries and skips newer scalar siblings.
type CodexRateLimits map[string]CodexRateLimitWindow

func (m *CodexRateLimits) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil
	}
	out := CodexRateLimits{}
	for key, value := range raw {
		trimmed := bytes.TrimSpace(value)
		if len(trimmed) == 0 || trimmed[0] != '{' {
			continue
		}
		var window CodexRateLimitWindow
		if json.Unmarshal(trimmed, &window) == nil && (window.UsedPercent != nil || window.WindowMinutes != 0) {
			out[key] = window
		}
	}
	*m = out
	return nil
}
