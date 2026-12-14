package main

import (
	"bufio"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Open before the recovered provider runs. The returned assertion compares
// browser-facing live and replay frames against the durable replacement turn.
func observeRecoveryStream(t *testing.T, srv *Server, sessionID string) func([]ConversationEvent) {
	t.Helper()
	return observeRecoveryWithLoss(t, srv, sessionID, nil)
}

func observeRecoveryWithLoss(t *testing.T, srv *Server, sessionID string, loseOwner func()) func([]ConversationEvent) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(srv.handleEventStream))
	t.Cleanup(server.Close)
	client := server.Client()
	client.Timeout = 90 * time.Second
	open := func(cursor string) (func(ConversationEvent) string, func()) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL+"/api/v1/events/stream?heartbeat=event", nil)
		if err != nil {
			t.Fatal(err)
		}
		if cursor != "" {
			req.Header.Set("Last-Event-ID", cursor)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		closeStream := func() { resp.Body.Close() }
		t.Cleanup(closeStream)
		if resp.Header.Get("Content-Type") != "text/event-stream" {
			t.Fatal("expected event stream")
		}
		lines := bufio.NewScanner(resp.Body)
		return func(want ConversationEvent) string {
			t.Helper()
			timeout := time.AfterFunc(4*time.Second, func() { resp.Body.Close() })
			defer timeout.Stop()
			var id, kind, data string
			for lines.Scan() {
				line := lines.Text()
				if line != "" {
					field, value, _ := strings.Cut(line, ":")
					switch field {
					case "id":
						id = value
					case "event":
						kind = value
					case "data":
						data = value
					}
					continue
				}
				if kind == "heartbeat" || kind == HubKindConversationCaptureChanged || kind == "" {
					id, kind, data = "", "", ""
					continue
				}
				var got struct {
					ID        int64                    `json:"id"`
					SessionID string                   `json:"session_id"`
					Kind      string                   `json:"kind"`
					Sequence  int64                    `json:"sequence"`
					Payload   conversationEventPayload `json:"payload"`
				}
				if err := json.Unmarshal([]byte(data), &got); err != nil {
					t.Fatal(err)
				}
				if kind != HubKindConversationEvent || got.Kind != kind || got.ID <= 0 || strconv.FormatInt(got.ID, 10) != id ||
					got.SessionID != want.SessionID || got.Sequence != want.Sequence ||
					got.Payload.ID != want.ID || got.Payload.Text != want.Text || got.Payload.Role != string(want.Role) {
					t.Fatalf("expected recovered %s row %d on %s, got %s row %d on %s (cursor %s)", want.Role, want.Sequence, want.SessionID, kind, got.Sequence, got.SessionID, id)
				}
				return id
			}
			t.Fatalf("no stream frame for %s row %d: %v", want.SessionID, want.Sequence, lines.Err())
			return ""
		}, closeStream
	}
	live, disconnect := open("")
	verifyBrowser := observeRecoveryBrowser(t, srv, sessionID, loseOwner)
	return func(turn []ConversationEvent) {
		t.Helper()
		if len(turn) != 2 {
			t.Fatalf("expected prompt and reply, got %d rows", len(turn))
		}
		// The archive and a reconnect with an expired SSE cursor use the
		// projected history. Verify the exact suffix, including transport IDs.
		query := ConversationProjectionQuery{SinceSequence: turn[0].Sequence - 1, Limit: 50}
		page, err := srv.conversations.repository.(conversationProjector).ListProjectionPage(t.Context(), turn[0].SessionID, query)
		if err != nil {
			t.Fatal(err)
		}
		if len(page.State.Events) != 2 || page.HasMore {
			t.Fatalf("unexpected recovered Messages page: %s", projectionShape(page.State.Events))
		}
		for i, got := range page.State.Events {
			if got.ID != turn[i].ID || got.Sequence != turn[i].Sequence || got.Text != turn[i].Text {
				t.Fatalf("Messages projection disagrees at row %d", i)
			}
		}
		verifyBrowser()
		prompt := live(turn[0])
		reply := live(turn[1])
		disconnect()
		replay, closeReplay := open(prompt)
		defer closeReplay()
		if replay(turn[1]) != reply {
			t.Fatal("reply changed cursor during replay")
		}
	}
}

func TestRecoveryStreamMatchesStoredTurn(t *testing.T) {
	srv := &Server{hub: NewConversationHub(), conversations: NewConversationStore()}
	ctx := t.Context()
	srv.conversations.AppendUserEvent(ctx, "replacement", codexTailerSource, "first question")
	srv.conversations.AppendAssistantEvent(ctx, "replacement", codexTailerSource, "first response")
	observe := observeRecoveryStream(t, srv, "")
	srv.hub.Publish(HubEnvelope{SessionID: "replacement", Kind: HubKindConversationCaptureChanged})
	prompt, _ := srv.conversations.AppendUserEvent(ctx, "replacement", codexTailerSource, "continue")
	reply, _ := srv.conversations.AppendAssistantEvent(ctx, "replacement", codexTailerSource, "first line\nsecond line")
	srv.publishConversationEvent(prompt)
	srv.publishConversationEvent(reply)
	observe([]ConversationEvent{prompt, reply})
}
