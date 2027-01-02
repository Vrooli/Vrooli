package main

import (
	"maps"
	"slices"
	"sync"
	"time"
)

// Conversation envelope kinds carried over the global SSE channel. These are
// the `event:` field of each SSE frame and the `kind` field of the JSON
// envelope. The terminal WebSocket no longer carries any of these — the global
// hub → /api/v1/events/stream is the single conversation-event channel.
const (
	HubKindConversationEvent          = "conversation_event"
	HubKindConversationEventUpdate    = "conversation_event_update"
	HubKindConversationCaptureChanged = "conversation_capture_changed"
	HubKindConversationOutOfSync      = "conversation_out_of_sync"
	HubKindSessionStatus              = "session_status"
	HubKindDeviceStatus               = "device_status"
	HubKindBrowserAccessChanged       = "browser_access_changed"
	// HubKindSessionActivity carries a session's activity (working, idle,
	// waiting, unknown); see session_activity.go.
	HubKindSessionActivity = "session_activity"
)

// hubRingSize bounds the in-memory replay buffer keyed by global id. A
// reconnecting client presenting a Last-Event-ID newer than the oldest
// retained entry is replayed exactly; one older than the window falls back to
// an out-of-sync nudge. A cursor ahead of the process-local counter means the
// server restarted and requires a full-session backfill. This is a smoothness
// lever, not a correctness lever — the client always has
// GET /conversation?since_sequence=N as the authoritative backfill.
const hubRingSize = 1024

// hubSubscriberBuffer sizes each subscriber's delivery channel. A briefly
// throttled client can absorb a burst without forcing the out-of-sync path;
// when it fills, the publisher drops and signals resync rather than blocking.
const hubSubscriberBuffer = 256

// HubEnvelope is the JSON `data:` payload of every SSE frame. snake_case on the
// wire. Payload is an opaque per-kind object: a conversationEventPayload for
// the event kinds, an empty object for out-of-sync.
type HubEnvelope struct {
	ID        int64       `json:"id"`
	SessionID string      `json:"session_id"`
	Kind      string      `json:"kind"`
	Sequence  int64       `json:"sequence"`
	Payload   interface{} `json:"payload"`
}

// conversationEventPayload is the explicit per-event payload carried inside a
// HubEnvelope for the conversation_event / conversation_event_update kinds. It
// mirrors the camelCase TerminalMessage fields the UI already parses. Built
// explicitly (not via ConversationEvent marshal) because IsUpdate and
// SummarizeError are transient json:"-" fields on ConversationEvent.
type conversationEventPayload struct {
	ID                       string   `json:"id"`
	Source                   string   `json:"source"`
	Role                     string   `json:"role"`
	Text                     string   `json:"text"`
	SpeechParagraphs         []string `json:"speechParagraphs"`
	OriginalSpeechParagraphs []string `json:"originalSpeechParagraphs"`
	Summarized               bool     `json:"summarized"`
	CreatedAt                string   `json:"createdAt"`
	OccurredAt               string   `json:"occurredAt,omitempty"`
	Sequence                 int64    `json:"sequence"`
	SummarizeError           string   `json:"summarizeError,omitempty"`
	Kind                     string   `json:"kind"`
	Author                   string   `json:"author,omitempty"`
	AuthorName               string   `json:"authorName,omitempty"`
	Label                    string   `json:"label,omitempty"`
	ThreadID                 string   `json:"threadId,omitempty"`
}

// hubSubscriber is one connected SSE client. events delivers live + replay
// envelopes; resync wakes the handler to drain coalesced session IDs so it
// can emit a conversation_out_of_sync nudge instead of silently losing the
// gap. The publisher never blocks on a slow subscriber.
type hubSubscriber struct {
	events chan HubEnvelope
	resync chan struct{}
	stop   chan struct{}
	missed map[string]bool // guarded by hub.mu, empty key requests a full repair
}

// ConversationHub is the process-wide conversation event channel. Every
// conversation event (assistant/user append, async summarize update,
// out-of-sync nudge) is published here and fanned out to all SSE subscribers,
// decoupled from any single session's terminal WebSocket. A bounded ring
// buffer keyed by a monotonic global id backs Last-Event-ID replay.
//
// DOC: docs/internal/SEAMS.md#conversation-hub-seam-api
type ConversationHub struct {
	mu          sync.Mutex
	nextID      int64
	ring        []HubEnvelope
	subscribers map[*hubSubscriber]struct{}
	dropCount   int64
	quiescing   bool
}

// NewConversationHub returns a ready-to-use hub with an empty ring buffer.
func NewConversationHub() *ConversationHub {
	return &ConversationHub{
		ring:        make([]HubEnvelope, 0, hubRingSize),
		subscribers: make(map[*hubSubscriber]struct{}),
	}
}

// CloseSubscribers asks connected SSE handlers to return so lifecycle drain
// can finish. The EventSource clients reconnect automatically after restart.
func (h *ConversationHub) CloseSubscribers() {
	h.mu.Lock()
	defer h.mu.Unlock()
	// Close admission to the hub before snapshotting subscribers. A request
	// may have entered HTTP middleware before lifecycle admission closed, then
	// reach Subscribe after this method returns. Marking the hub quiescing makes
	// that late subscriber terminate immediately instead of holding Drain open.
	h.quiescing = true
	for sub := range h.subscribers {
		select {
		case <-sub.stop:
		default:
			close(sub.stop)
		}
	}
}

// OpenSubscribers re-enables subscriptions when a lifecycle attempt resumes
// the same process after a replacement was abandoned.
func (h *ConversationHub) OpenSubscribers() {
	h.mu.Lock()
	h.quiescing = false
	h.mu.Unlock()
}

// Publish assigns the next monotonic global id to env, retains it in the ring
// buffer, and fans it out to every subscriber. Non-blocking: a subscriber
// whose buffer is full has the envelope dropped and its resync channel pulsed
// with the dropped event's session id. Returns the assigned global id.
func (h *ConversationHub) Publish(env HubEnvelope) int64 {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.nextID++
	env.ID = h.nextID

	if len(h.ring) >= hubRingSize {
		copy(h.ring, h.ring[1:])
		h.ring[len(h.ring)-1] = env
	} else {
		h.ring = append(h.ring, env)
	}

	for sub := range h.subscribers {
		select {
		case sub.events <- env:
		default:
			h.dropCount++
			// Repeated drops for a busy pane must never crowd out a
			// quiet pane's only update. Bound distinct IDs per subscriber.
			if !sub.missed[""] {
				if env.SessionID == "" || (!sub.missed[env.SessionID] && len(sub.missed) >= hubSubscriberBuffer) {
					clear(sub.missed)
					sub.missed[""] = true
				} else {
					sub.missed[env.SessionID] = true
				}
				select {
				case sub.resync <- struct{}{}:
				default:
				}
			}
		}
	}
	return env.ID
}

// Subscribe registers a new SSE client and returns its handle. If lastEventID
// is > 0, the returned replay slice contains every retained envelope with a
// global id greater than lastEventID, in order, captured atomically with the
// subscription so no live event is missed or duplicated. The bool reports
// whether a gap was detected (lastEventID predates the retained window or is
// ahead of this process's counter). For an ahead cursor, the caller must emit
// an empty-session out-of-sync event to request a full backfill because the new
// process cannot identify every session affected by the reset global counter.
//
// Caller must call Unsubscribe(sub) when the stream ends.
func (h *ConversationHub) Subscribe(lastEventID int64) (sub *hubSubscriber, replay []HubEnvelope, gap bool) {
	h.mu.Lock()
	defer h.mu.Unlock()

	// The global id counter is process-local. After restart, a browser may
	// present a cursor from the previous process that is ahead of every id in
	// this hub. Session IDs retained by the new ring cannot identify all of the
	// old sessions whose durable conversations need backfill.
	resyncAll := lastEventID > h.nextID
	sub = &hubSubscriber{
		events: make(chan HubEnvelope, hubSubscriberBuffer),
		resync: make(chan struct{}, 1),
		stop:   make(chan struct{}),
		missed: make(map[string]bool),
	}
	h.subscribers[sub] = struct{}{}
	if h.quiescing {
		delete(h.subscribers, sub)
		close(sub.stop)
	}

	if lastEventID > 0 {
		oldest := int64(0)
		if len(h.ring) > 0 {
			oldest = h.ring[0].ID
		}
		// A gap exists when the requested resume point is strictly older than
		// the oldest retained entry (its successor fell out of the buffer).
		// lastEventID == oldest-1 means the next entry is still retained, so
		// no gap. An empty ring with a non-zero cursor is also a gap.
		if len(h.ring) == 0 || lastEventID < oldest-1 {
			gap = true
		}
		gap = gap || resyncAll
		for _, env := range h.ring {
			if env.ID > lastEventID {
				replay = append(replay, env)
			}
		}
	}
	return sub, replay, gap
}

// Unsubscribe removes sub from the fan-out. Idempotent. The subscriber's
// channels are owned by the handler goroutine and not closed here — the
// handler simply stops reading them after Unsubscribe returns.
func (h *ConversationHub) Unsubscribe(sub *hubSubscriber) {
	if sub == nil {
		return
	}
	h.mu.Lock()
	delete(h.subscribers, sub)
	h.mu.Unlock()
}

// takeMissed runs after receiving the wakeup. A concurrent publication
// may also have queued another wakeup, in which case that drain is empty.
func (h *ConversationHub) takeMissed(sub *hubSubscriber) []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	ids := slices.Sorted(maps.Keys(sub.missed))
	clear(sub.missed)
	return ids
}

// DropCount returns the running count of envelopes dropped due to full
// subscriber buffers. Test-only.
func (h *ConversationHub) DropCount() int64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.dropCount
}

// publishConversationEvent maps a ConversationEvent onto the global hub. The
// transient IsUpdate flag selects the envelope kind; per-session sequence and
// session id come from the event. This is the single publish path that
// replaced the per-session fan-out's Send.
func (s *Server) publishConversationEvent(event ConversationEvent) {
	if s.hub == nil {
		return
	}
	kind := HubKindConversationEvent
	if event.IsUpdate {
		kind = HubKindConversationEventUpdate
	}
	// A work row (tool call, result, context) only grows the collapsed span
	// in a live view; its text is fetched when that span is opened, so a
	// multi-megabyte tool result never travels to every subscribed phone.
	text := event.Text
	if !isVisibleConversationKind(event.Kind) {
		text = ""
	}
	s.hub.Publish(HubEnvelope{
		SessionID: event.SessionID,
		Kind:      kind,
		Sequence:  event.Sequence,
		Payload: conversationEventPayload{
			ID:                       event.ID,
			Source:                   event.Source,
			Role:                     string(event.Role),
			Text:                     text,
			SpeechParagraphs:         event.SpeechParagraphs,
			OriginalSpeechParagraphs: event.OriginalSpeechParagraphs,
			Summarized:               event.Summarized,
			CreatedAt:                event.CreatedAt.UTC().Format(time.RFC3339),
			OccurredAt:               formatOptionalOccurredAt(event.OccurredAt),
			Sequence:                 event.Sequence,
			SummarizeError:           event.SummarizeError,
			Kind:                     storedConversationKind(event.Kind),
			Author:                   event.Author,
			AuthorName:               event.AuthorName,
			Label:                    event.Label,
			ThreadID:                 event.ThreadID,
		},
	})
}
