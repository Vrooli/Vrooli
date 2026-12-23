// Package opencode holds the OpenCode HTTP integration used by web-console's
// conversation capture: typed models for the `opencode serve` API, a thin
// client (session list, message history, SSE event stream), and a normalizer
// that turns full message history into stable user/assistant emissions.
//
// The HTTP API — not the on-disk SQLite store — is the runtime contract.
// `GET /session/{id}/message` returns full normalized history, so reconciliation
// is idempotent by design; the watcher layers a per-session high-water-mark
// cursor on top so restarts and SSE reconnects do not re-append.
package opencode

import "encoding/json"

// Server identifies a running OpenCode server and which HTTP API it speaks.
// OpenCode 2 uses /api routes, a new event envelope, and HTTP Basic auth.
type Server struct {
	// Done closes when a locally owned capture process exits. Remote servers
	// have no process handle and leave it nil.
	Done     <-chan struct{} `json:"-"`
	URL      string
	Password string
	Major    int
}

// Session is one entry from `GET /session`.
type Session struct {
	ID string `json:"id"`
	// ParentID is set on a subagent (child) session. A child belongs to its
	// parent's conversation, never to a terminal pane of its own.
	ParentID  string `json:"parentID,omitempty"`
	Directory string `json:"directory"`
	Title     string `json:"title"`
	Time      struct {
		Created int64 `json:"created"`
		Updated int64 `json:"updated"`
	} `json:"time"`
	Revert *struct {
		MessageID string `json:"messageID"`
		PartID    string `json:"partID"`
	} `json:"revert,omitempty"`
}

type SessionStatus struct {
	Type string `json:"type"`
}

// MessageInfo is the `info` half of a `GET /session/{id}/message` element.
// Assistant messages carry Time.Completed once finished; a zero Completed means
// the message is still streaming and must not be appended yet.
type MessageInfo struct {
	Finish    string `json:"finish,omitempty"`
	ID        string `json:"id"`
	ParentID  string `json:"parentID"`
	SessionID string `json:"sessionID"`
	Role      string `json:"role"`
	ModelID   string `json:"modelID"`
	Tokens    struct {
		Output    int64 `json:"output"`
		Reasoning int64 `json:"reasoning"`
		Input     int64 `json:"input"`
		Cache     struct {
			Read  int64 `json:"read"`
			Write int64 `json:"write"`
		} `json:"cache"`
	} `json:"tokens"`
	Time struct {
		Created   int64 `json:"created"`
		Completed int64 `json:"completed"`
	} `json:"time"`
}

// Part is one element of a message's `parts` array. Text is prose; tool parts
// retain their native input/state so selected transcript spans can carry them.
type Part struct {
	ID        string          `json:"id"`
	MessageID string          `json:"messageID"`
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	Tool      string          `json:"tool"`
	CallID    string          `json:"callID"`
	Input     json.RawMessage `json:"input"`
	State     json.RawMessage `json:"state"`
}

// MessageWithParts is one element of `GET /session/{id}/message`.
type MessageWithParts struct {
	CreditProvider  string      `json:"-"`
	SuccessfulTools int         `json:"-"` // V2 tool results are separate from text projection.
	Info            MessageInfo `json:"info"`
	Parts           []Part      `json:"parts"`
}

// Event is one `data:` frame from the `GET /event` SSE stream. Properties is
// left as a decoded map so callers can pull sessionID without a type per event.
//
// The global stream (`GET /global/event`) wraps the same event under a
// "payload" key and adds the source directory/project. Payload carries that
// wrapper so decoding one shape covers both streams; the client unwraps it
// before handing the event to callers.
type Event struct {
	Type       string                 `json:"type"`
	Properties map[string]interface{} `json:"properties"`
	Payload    *Event                 `json:"payload,omitempty"`
}

// SessionID extracts the affected session id from an event's properties, looking
// at the common shapes: a top-level "sessionID" or a nested "info.id".
func (e Event) SessionID() string {
	if v, ok := e.Properties["sessionID"].(string); ok && v != "" {
		return v
	}
	if info, ok := e.Properties["info"].(map[string]interface{}); ok {
		if v, ok := info["id"].(string); ok {
			return v
		}
	}
	return ""
}
