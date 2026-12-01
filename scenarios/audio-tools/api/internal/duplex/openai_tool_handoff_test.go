package duplex

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"audio-tools/internal/session"
	"github.com/gorilla/mux"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"
)

func TestLiveWebSocketHandoffRefusesToolsWithoutReplayingAfterInterruption(t *testing.T) {
	for _, target := range []string{"client", "responses"} {
		t.Run(target, func(t *testing.T) {
			commands := make(chan []string, 1)
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, "Bearer fixture-key", r.Header.Get("Authorization"))
				upgrader := websocket.Upgrader{}
				ws, err := upgrader.Upgrade(w, r, nil)
				if !assert.NoError(t, err) {
					return
				}
				defer ws.Close()
				_ = ws.SetReadDeadline(time.Now().Add(4 * time.Second))
				var observed []string
				defer func() { commands <- observed }()
				send := func(event any) { assert.NoError(t, ws.WriteJSON(event)) }
				var command liveEvent
				if !assert.NoError(t, ws.ReadJSON(&command)) {
					return
				}
				assert.Equal(t, "session.start", command.Type)
				observed = append(observed, command.Type)
				send(liveEvent{Type: "session.started"})
				offer := func(id, eventID string) {
					send(map[string]any{
						"type": "session.delegation.created", "event_id": eventID,
						"delegation":     map[string]any{"id": id, "target": target, "type": "delegation"},
						"untrusted_task": "private-fixture desire, not an authorized command",
					})
				}
				for ws.ReadJSON(&command) == nil {
					observed = append(observed, command.Type)
					switch command.Type {
					case "session.input_audio.append":
						offer("del_existing", "offer_1")
						if target == "client" {
							offer("del_existing", "offer_replayed_under_new_event")
							send(liveEvent{Type: "session.output_transcript.delta", Delta: "I heard you."})
						}
					case "session.output_audio.fixture.play":
						offer("del_interrupted", "during_fixture")
						send(liveEvent{Type: "session.output_audio.fixture.played", ClientEventID: command.EventID})
						offer("del_interrupted", "after_fixture")
						offer("del_existing", "replay_after_interrupt")
						offer("del_fresh", "new_after_interrupt")
						send(liveEvent{Type: "session.input_transcript.delta", Delta: "after interruption"})
					case "session.close":
						send(map[string]any{"type": "session.closed", "session": map[string]any{"id": "receipt"}, "usage": map[string]any{"seconds": 1}})
						return
					default:
						t.Errorf("unexpected upstream command %q", command.Type)
						return
					}
				}
			}))
			defer upstream.Close()
			budget := NewBudget(20000)
			hold, err := budget.Reserve(20000)
			require.NoError(t, err)
			provider := &OpenAILiveProvider{Keys: testKey{"fixture-key"}, URL: "ws" + strings.TrimPrefix(upstream.URL, "http")}
			coordinator, err := NewCoordinator(provider, reserveAdmissionStub{reservation: hold})
			require.NoError(t, err)
			router := mux.NewRouter()
			HTTPModule(coordinator)(router)
			site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				principal := identity.Principal{
					Kind: identity.ActorHuman, Subject: "human-fixture", Verified: true,
					Source: identity.SourceConsumerAccessToken,
				}
				router.ServeHTTP(w, r.WithContext(identity.WithPrincipal(r.Context(), principal)))
			}))
			defer site.Close()
			ws, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(site.URL, "http")+"/api/v1/duplex/sessions",
				http.Header{"Cookie": {"access_token=fixture-session"}})
			require.NoError(t, err)
			defer ws.Close()
			require.NoError(t, ws.SetReadDeadline(time.Now().Add(4*time.Second)))
			require.NoError(t, ws.WriteJSON(openMessage{Type: "open", ProviderID: openAILiveProviderID, Model: "gpt-live-1.1", BudgetMicros: 20000}))
			var ready map[string]string
			require.NoError(t, ws.ReadJSON(&ready))
			require.Equal(t, "ready", ready["type"])
			require.NoError(t, ws.WriteJSON(clientMessage{Type: "audio", AudioBase64: "AAA=", Format: "pcm_s16le", SampleRate: 24000}))
			readEvent := func() session.SessionEvent {
				var e session.SessionEvent
				require.NoError(t, ws.ReadJSON(&e))
				return e
			}
			want := []string{"session.start", "session.input_audio.append"}
			if target == "responses" {
				event := readEvent()
				require.Equal(t, session.EventProviderError, event.Type)
				require.Equal(t, "OpenAI Live offered an unsupported delegation", event.ProviderError.Message)
			} else {
				notice := readEvent()
				require.Equal(t, session.EventTool, notice.Type)
				require.Equal(t, &session.ToolEvent{Name: handoffUnavailable, PayloadJSON: "{}"}, notice.Tool)
				require.NotEmpty(t, notice.EventID)
				require.NotContains(t, notice.EventID, "offer_1")
				require.Equal(t, session.EventAssistantDelta, readEvent().Type, "duplicate offer must not be published")
				require.NoError(t, ws.WriteJSON(clientMessage{Type: "barge_in"}))
				var handoffs, interrupts int
				for i := 0; i < 3; i++ {
					event := readEvent()
					switch event.Type {
					case session.EventTool:
						handoffs++
						require.Equal(t, notice.Tool, event.Tool)
					case session.EventBargeInCancel:
						interrupts++
					case session.EventTranscriptDelta:
						require.Equal(t, "after interruption", event.TranscriptDelta.Text)
					default:
						t.Fatalf("unexpected event %q", event.Type)
					}
				}
				require.Equal(t, 1, handoffs, "only a genuinely new post-interruption offer may show a refusal")
				require.Equal(t, 1, interrupts)
				// A forged approval is unsupported and closes before any tool
				// argument or authorization could cross the supplier boundary.
				require.NoError(t, ws.WriteJSON(map[string]string{"type": "tool_approve", "tool": "execute", "args": "fixture payload"}))
				var refusal map[string]string
				require.NoError(t, ws.ReadJSON(&refusal))
				require.Equal(t, "unsupported client message type", refusal["message"])
				want = append(want, "session.output_audio.fixture.play")
			}
			select {
			case got := <-commands:
				require.Equal(t, append(want, "session.close"), got)
			case <-time.After(4 * time.Second):
				t.Fatal("provider did not close")
			}
			require.Eventually(t, func() bool { return budget.Snapshot().SpentMicros == 834 }, time.Second, 5*time.Millisecond)
		})
	}
}

func TestLiveDelegationBoundsAndTerminalErrors(t *testing.T) {
	require.False(t, validDelegationID(""))
	require.False(t, validDelegationID(strings.Repeat("a", 129)))
	require.False(t, validDelegationID("invalid/id"))
	t.Run("unsupported backend event only closes once", func(t *testing.T) {
		sink := &eventSink{events: make(chan Event, 3)}
		conn := &openAILiveConn{sink: sink}
		conn.mapEvent(liveEvent{Type: "response.event"})
		conn.mapEvent(liveEvent{Type: "decision.event"})
		conn.mapEvent(liveEvent{Type: "session.delegation.created"})
		require.Len(t, sink.events, 1)
		require.EqualError(t, (<-sink.events).Err, "OpenAI Live offered an unsupported backend")
	})
	t.Run("unique offers have a finite budget", func(t *testing.T) {
		sink := &eventSink{events: make(chan Event, maxLiveDelegations+2)}
		conn := &openAILiveConn{sink: sink, delegationIDs: make(map[string]struct{})}
		for i := range maxLiveDelegations {
			conn.delegationIDs[strconv.Itoa(i)] = struct{}{}
		}
		var event liveEvent
		event.Type = "session.delegation.created"
		event.Delegation.ID = "overflow"
		event.Delegation.Target = "client"
		event.Delegation.Type = "delegation"
		conn.mapEvent(event)
		conn.mapEvent(event)
		require.Len(t, conn.delegationIDs, maxLiveDelegations)
		require.Len(t, sink.events, 1)
		require.EqualError(t, (<-sink.events).Err, "OpenAI Live delegation limit reached")
	})
}
