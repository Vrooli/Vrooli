package main

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// hubHeartbeatInterval is how often the SSE handler writes a heartbeat to
// keep idle proxies (Cloudflare tunnel ~100s default) and load balancers from
// reaping the connection. A package var so tests can shrink it.
var hubHeartbeatInterval = 15 * time.Second

// handleEventStream serves the process-wide conversation event channel as
// Server-Sent Events. The browser opens ONE stream for ALL sessions; unread
// badges and conversation deltas no longer depend on any per-session terminal
// WebSocket being open.
//
// Resume: honors a Last-Event-ID request header or ?last_event_id=<globalId>
// query param (header wins). On resume, buffered envelopes newer than the
// cursor are replayed before the live tail; a cursor older than the retained
// window yields a conversation_out_of_sync nudge per affected session so the
// client backfills via GET /conversation?since_sequence=N.
//
// [REQ:P0-002b] streaming I/O — conversation side-channel.
// DOC: docs/concepts/ARCHITECTURE.md#terminal-io
func (s *Server) handleEventStream(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeRequestCatalogError(w, r, "events.stream", "internal_error", "The event stream is unavailable")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	// Defeat proxy buffering (nginx/Cloudflare) so frames flush immediately.
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	// EventSource hides comments. Opted-in clients use a named event to detect
	// half-open connections. Omit id so it never replaces the replay cursor.
	pulse := []byte(":hb\n\n")
	observe := r.URL.Query().Get("heartbeat") == "event"
	if observe {
		pulse = []byte("event:heartbeat\ndata:{}\n\n")
	}
	// Register before the initial flush so a snapshot fetched on open
	// cannot miss an intervening write. No ID: reconnects fetch a fresh layout.
	var workspaceChanged <-chan struct{}
	if s.events != nil {
		var unsubscribe func()
		workspaceChanged, unsubscribe = s.events.SubscribeWorkspace()
		defer unsubscribe()
	}
	lastEventID := parseLastEventID(r)

	sub, replay, gap := s.hub.Subscribe(lastEventID)
	defer s.hub.Unsubscribe(sub)
	select {
	case <-sub.stop:
		return
	default:
	}

	// Advertise support immediately, even when there is no conversation traffic.
	if observe {
		if _, err := w.Write(pulse); err != nil {
			logEventStreamWriteFailure(r, err)
			return
		}
	}

	// A quiet session may have no entries left in the retained ring.
	// Only the client knows every conversation that needs backfill.
	if gap {
		written, err := writeOutOfSyncFrame(w, "")
		logEventStreamWriteFailure(r, err)
		if !written {
			return
		}
		flusher.Flush()
	}

	for _, env := range replay {
		written, err := writeEnvelopeFrame(w, env)
		logEventStreamWriteFailure(r, err)
		if !written {
			return
		}
	}
	// Flush headers even on an idle stream. EventSource starts its history
	// repair on open, so subscribe before flushing to cover concurrent writes.
	if !gap || len(replay) > 0 {
		flusher.Flush()
	}

	heartbeat := time.NewTicker(hubHeartbeatInterval)
	defer heartbeat.Stop()

	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case <-sub.stop:
			return
		case <-workspaceChanged:
			if _, err := w.Write([]byte("event:workspace_changed\ndata:{}\n\n")); err != nil {
				logEventStreamWriteFailure(r, err)
				return
			}
			flusher.Flush()
		case env := <-sub.events:
			written, err := writeEnvelopeFrame(w, env)
			logEventStreamWriteFailure(r, err)
			if !written {
				return
			}
			flusher.Flush()
		case <-sub.resync:
			for _, sid := range s.hub.takeMissed(sub) {
				written, err := writeOutOfSyncFrame(w, sid)
				logEventStreamWriteFailure(r, err)
				if !written {
					return
				}
			}
			flusher.Flush()
		case <-heartbeat.C:
			if _, err := w.Write(pulse); err != nil {
				logEventStreamWriteFailure(r, err)
				return
			}
			flusher.Flush()
		}
	}
}

// parseLastEventID resolves the resume cursor from the Last-Event-ID header
// (preferred) or the ?last_event_id= query param. Returns 0 when absent or
// unparseable (meaning: stream live only, no replay).
func parseLastEventID(r *http.Request) int64 {
	raw := strings.TrimSpace(r.Header.Get("Last-Event-ID"))
	if raw == "" {
		raw = strings.TrimSpace(r.URL.Query().Get("last_event_id"))
	}
	if raw == "" {
		return 0
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id < 0 {
		return 0
	}
	return id
}

// writeEnvelopeFrame writes one SSE frame (id/event/data) for env. Marshal
// failures are logged and skipped; write failures tear down the stream.
func writeEnvelopeFrame(w http.ResponseWriter, env HubEnvelope) (bool, error) {
	data, err := json.Marshal(env)
	if err != nil {
		return true, err
	}
	var b strings.Builder
	// An SSE id of "0" would overwrite EventSource's Last-Event-ID. A
	// recovery notice has no position in the replay ring, so omit the field.
	if env.ID > 0 {
		b.WriteString("id:")
		b.WriteString(strconv.FormatInt(env.ID, 10))
		b.WriteByte('\n')
	}
	b.WriteString("event:")
	b.WriteString(env.Kind)
	b.WriteString("\ndata:")
	b.Write(data)
	b.WriteString("\n\n")
	_, err = w.Write([]byte(b.String()))
	return err == nil, err
}

// writeOutOfSyncFrame writes a conversation_out_of_sync frame for sessionID
// (empty session id means "refetch all").
func writeOutOfSyncFrame(w http.ResponseWriter, sessionID string) (bool, error) {
	return writeEnvelopeFrame(w, HubEnvelope{
		SessionID: sessionID,
		Kind:      HubKindConversationOutOfSync,
		Payload:   struct{}{},
	})
}

func logEventStreamWriteFailure(r *http.Request, err error) {
	if err != nil && r.Context().Err() == nil {
		logRequestCatalogFailure(r, "events.stream", "internal_error", http.StatusOK, false, err)
	}
}
