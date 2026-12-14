package opencode

import (
	"maps"
	"strings"

	"github.com/vrooli/cli-core/agenttranscript"
)

// Cursor checkpoints projected native identities. Provider timestamps can
// collide and streaming replies can become readable out of order. Old
// timestamp-only checkpoints replay identified messages once, relying on
// durable native event deduplication to fill gaps without duplicating rows.
type Cursor struct {
	Seen                   map[string]bool `json:"seen,omitempty"`
	LastUserCreated        int64           `json:"lastUserCreated"`
	LastAssistantCompleted int64           `json:"lastAssistantCompleted"`
}

// Emission is one normalized conversation event to append.
type Emission struct {
	Role      string // "user" or "assistant"
	Text      string
	MessageID string
	TurnID    string
	PartID    string
}

// messageText joins prose parts and renders tool-call parts as selectable
// assistant text, dropping empty and lifecycle-only parts.
func messageText(parts []Part) string {
	shared := make([]agenttranscript.TextPart, 0, len(parts))
	for _, p := range parts {
		if p.Type == "tool" {
			payload := p.Input
			if len(payload) == 0 {
				payload = p.State
			}
			shared = append(shared, agenttranscript.TextPart{Type: "text", Text: agenttranscript.FormatToolEvent(p.Tool, "call", p.CallID, payload)})
		} else {
			shared = append(shared, agenttranscript.TextPart{Type: p.Type, Text: p.Text})
		}
	}
	return agenttranscript.JoinTextParts(shared)
}

// Normalize converts full message history into the emissions newer than cur and
// returns the advanced cursor. It is idempotent: passing the returned cursor
// back over the same (or a superset) history yields no further emissions.
//
// User messages emit on creation; assistant messages emit only once complete
// (Time.Completed != 0) so partial streaming text is never appended.
func Normalize(messages []MessageWithParts, cur Cursor) ([]Emission, Cursor) {
	var out []Emission
	cloned := false
	for _, m := range messages {
		id := m.Info.ID
		if id != "" && cur.Seen[id] {
			continue
		}
		stamp, previous := m.Info.Time.Created, cur.LastUserCreated
		switch m.Info.Role {
		case "assistant":
			stamp, previous = m.Info.Time.Completed, cur.LastAssistantCompleted
		case "user":
		default:
			continue
		}
		if stamp <= 0 || (id == "" && stamp <= previous) {
			continue
		}
		text := messageText(m.Parts)
		if text == "" {
			continue
		}
		if id != "" {
			if !cloned {
				cur.Seen = maps.Clone(cur.Seen)
				if cur.Seen == nil {
					cur.Seen = make(map[string]bool)
				}
				cloned = true
			}
			cur.Seen[id] = true
		}
		turn := id
		if m.Info.Role == "assistant" {
			if m.Info.ParentID != "" {
				turn = m.Info.ParentID
			}
			cur.LastAssistantCompleted = max(previous, stamp)
		} else {
			cur.LastUserCreated = max(previous, stamp)
		}
		out = append(out, Emission{Role: m.Info.Role, Text: text, MessageID: id, TurnID: turn, PartID: firstTextPartID(m.Parts)})
	}
	return out, cur
}

func firstTextPartID(parts []Part) string {
	for _, p := range parts {
		if p.Type == "text" && strings.TrimSpace(p.Text) != "" {
			return p.ID
		}
	}
	return ""
}
