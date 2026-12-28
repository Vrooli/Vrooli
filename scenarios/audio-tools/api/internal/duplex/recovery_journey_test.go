package duplex_test

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/schedule"

	transport "audio-tools/handlers/duplex"
	"audio-tools/internal/duplex"
	"audio-tools/internal/logx"
	"audio-tools/internal/session"
)

// LPBS owns the isolated wallet, the interruption between debit and receipt,
// and the final recovery assertions. Exercise the same hosted socket, admission,
// provider adapter and credit client as an Audio Tools conversation.
func TestDuplexRecoveryJourneyClient(t *testing.T) {
	base := os.Getenv("VROOLI_JOURNEY_DUPLEX_LPBS")
	if base == "" {
		t.Skip("started by TestJoinedHostedDuplexCreditRecovery")
	}
	target, err := url.Parse(base)
	require.NoError(t, err)
	require.Equal(t, "http", target.Scheme)
	require.True(t, net.ParseIP(target.Hostname()).IsLoopback(), "LPBS fixture must be on loopback")

	provider := newJourneyProvider(t)
	adapter := provider.adapter
	registry, err := duplex.NewProviderRegistry(duplex.ProviderRegistration{
		ProviderID: adapter.ProviderID, ModelID: adapter.Model, Provider: adapter,
	})
	require.NoError(t, err)
	consent := new(journeyConsent)
	capacity := duplex.CapacityFunc(func(context.Context, duplex.CapacityRequest) (duplex.CapacityLease, error) {
		return journeyLease{}, nil
	})
	serve := func() (*httptest.Server, *duplex.Coordinator) {
		t.Helper()
		wallet, err := duplex.NewLPBSWallet(base, journeyToken{}, nil)
		require.NoError(t, err)
		coord, err := duplex.NewCoordinator(duplex.CoordinatorConfig{
			Registry: registry, ConsentRecheckInterval: 20 * time.Millisecond,
			Admission: duplex.NewAdmissionPolicy(3000, nil, consent, capacity, wallet),
			Routes: []duplex.Route{
				{ID: "local", Kind: duplex.RouteLocal, Default: true},
				{ID: adapter.ProviderID, ProviderID: adapter.ProviderID, ModelID: adapter.Model, Kind: duplex.RouteHosted},
			},
		})
		require.NoError(t, err)
		router := mux.NewRouter()
		transport.Module(transport.Deps{Coordinator: coord, Logger: logx.Std{}, Clock: schedule.System()}).Mount(router)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") == "Bearer duplex-fixture-user" {
				r = r.WithContext(identity.WithPrincipal(r.Context(), identity.Principal{
					Verified: true, Kind: identity.ActorHuman, Subject: "actor", Source: identity.SourceConsumerAccessToken,
				}))
			}
			router.ServeHTTP(w, r)
		}))
		t.Cleanup(server.Close)
		return server, coord
	}
	connect := func(server *httptest.Server, want string) (*websocket.Conn, string) {
		t.Helper()
		socket, _, err := websocket.DefaultDialer.DialContext(t.Context(), "ws"+strings.TrimPrefix(server.URL, "http")+"/api/v1/duplex/sessions",
			http.Header{"Authorization": {"Bearer duplex-fixture-user"}})
		require.NoError(t, err)
		t.Cleanup(func() { _ = socket.Close() })
		require.NoError(t, socket.SetReadDeadline(time.Now().Add(10*time.Second)))
		require.NoError(t, socket.WriteJSON(map[string]any{
			"type": "open", "route_id": adapter.ProviderID, "remote_allowed": true, "consent": true,
			"consent_receipt": "fixture-consent", "budget_micros": 3000,
		}))
		var reply struct {
			Type, Error string
			SessionID   string `json:"session_id"`
		}
		require.NoError(t, socket.ReadJSON(&reply))
		require.Equal(t, want, reply.Type, reply.Error)
		if want == "error" {
			require.Contains(t, reply.Error, "HTTP 402")
		}
		return socket, reply.SessionID
	}

	server, coordinator := serve()
	socket, id := connect(server, "ready")
	handle, ok := coordinator.Resume(id)
	require.True(t, ok)
	connect(server, "error")
	require.EqualValues(t, 1, provider.opens.Load(), "the competing hold must fail before provider contact")

	read := func(want session.EventType) session.SessionEvent {
		t.Helper()
		var event session.SessionEvent
		require.NoError(t, socket.ReadJSON(&event))
		require.Equal(t, want, event.Type)
		return event
	}
	frame := []byte{1, 0, 2, 0}
	require.NoError(t, socket.WriteMessage(websocket.BinaryMessage, frame))
	require.Equal(t, "hello", read(session.EventTranscriptFinal).TranscriptFinal.Text)
	read(session.EventAudioResponseStarted)
	require.Equal(t, frame, read(session.EventAudioOutput).AudioOutput.Bytes)
	read(session.EventAudioResponseFinished)
	read(session.EventAssistantFinal)

	consent.revoked.Store(true)
	require.Equal(t, duplex.ErrConsentInvalid.Error(), read(session.EventProviderError).ProviderError.Message)
	require.Equal(t, "consent-revoked", read(session.EventClosed).Closed.Reason)
	// The close event precedes wallet finalization. Join the coordinator's
	// idempotent Close before starting another authenticated caller.
	require.NoError(t, handle.Close("already-closed"))
	provider.requireDisconnected(t)
	server.Close()
	consent.revoked.Store(false)
	restarted, _ := serve()
	connect(restarted, "error")
	require.EqualValues(t, 1, provider.opens.Load(), "a full budget must no longer fit after measured usage")
}

type journeyToken struct{}

func (journeyToken) Token(context.Context) (string, error) { return "duplex-fixture-app", nil }

type journeyLease struct{}

func (journeyLease) Release(context.Context) error { return nil }

type journeyConsent struct{ revoked atomic.Bool }

func (c *journeyConsent) Verify(_ context.Context, subject, receipt, source string) error {
	if c.revoked.Load() || subject != "actor" || receipt != "fixture-consent" || source != "audio-tools-openai-realtime" {
		return duplex.ErrConsentInvalid
	}
	return nil
}

type journeyProvider struct {
	adapter      *duplex.RealtimeAdapter
	opens        atomic.Int32
	disconnected chan error
}

func newJourneyProvider(t *testing.T) *journeyProvider {
	t.Helper()
	fixture := &journeyProvider{disconnected: make(chan error, 1)}
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fixture.opens.Add(1)
		if r.URL.Query().Get("model") != "gpt-realtime-2.1" || r.Header.Get("Authorization") != "Bearer fixture-provider" {
			http.Error(w, "unexpected provider handshake", http.StatusBadRequest)
			return
		}
		var upgrader websocket.Upgrader
		socket, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer socket.Close()
		_ = socket.SetReadDeadline(time.Now().Add(15 * time.Second))
		var message struct{ Type, Audio string }
		if socket.ReadJSON(&message) != nil || message.Type != "session.update" {
			return
		}
		if socket.WriteJSON(map[string]string{"type": "session.updated"}) != nil {
			return
		}
		if socket.ReadJSON(&message) != nil || message.Type != "input_audio_buffer.append" || message.Audio == "" {
			return
		}
		for _, event := range []any{
			map[string]string{"type": "conversation.item.input_audio_transcription.completed", "transcript": "hello"},
			map[string]string{"type": "response.audio.delta", "response_id": "synthetic-duplex-final", "audio": message.Audio},
			map[string]any{"type": "response.done", "response": map[string]any{
				"id": "synthetic-duplex-final", "status": "completed", "usage": map[string]int{"input_tokens": 3, "output_tokens": 2},
			}},
		} {
			if socket.WriteJSON(event) != nil {
				return
			}
		}
		// Keep the provider open until the consent monitor closes the session.
		_, _, err = socket.ReadMessage()
		fixture.disconnected <- err
	}))
	t.Cleanup(provider.Close)
	adapter := duplex.NewOpenAIRealtimeAdapter("openai-realtime", "gpt-realtime-2.1",
		duplex.KeySourceFunc(func(context.Context) (string, error) { return "fixture-provider", nil }))
	adapter.URL = "ws" + strings.TrimPrefix(provider.URL, "http")
	adapter.Reconnect = false
	// A sub-second call bills the adapter's one-second minimum. Freeze the
	// clock so a slow or race-instrumented build cannot change that charge.
	adapter.Clock = func() time.Time { return time.Unix(1700000000, 0) }
	adapter.Pricing = &duplex.RealtimePricing{ActiveMicrosPerMinute: 17 * 60}
	fixture.adapter = adapter
	return fixture
}

func (p *journeyProvider) requireDisconnected(t *testing.T) {
	t.Helper()
	select {
	case err := <-p.disconnected:
		require.True(t, websocket.IsCloseError(err, websocket.CloseAbnormalClosure, websocket.CloseNormalClosure), "provider socket still open: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("provider socket remained open after session teardown")
	}
}

type journeyEvents chan duplex.Event

func (events journeyEvents) Emit(event duplex.Event) { events <- event }

// Exercise the reader/Close handoff under -race without the LPBS harness.
// Closing must interrupt a pending read even when the provider remains silent.
func TestRealtimeCloseInterruptsProviderRead(t *testing.T) {
	provider := newJourneyProvider(t)
	events := make(journeyEvents, 8)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	conn, err := provider.adapter.Open(ctx, duplex.Request{}, events)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	require.NoError(t, conn.SendAudio(ctx, session.AudioFrame{Bytes: []byte{1, 0, 2, 0}}))
	for {
		select {
		case event := <-events:
			require.NoError(t, event.Err)
			if event.Value.Type == session.EventAssistantFinal {
				require.NoError(t, conn.Close())
				provider.requireDisconnected(t)
				return
			}
		case <-ctx.Done():
			t.Fatal("provider response never completed")
		}
	}
}
