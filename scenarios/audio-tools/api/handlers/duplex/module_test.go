package duplex

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"

	intduplex "audio-tools/internal/duplex"
	"audio-tools/internal/logx"
	"audio-tools/internal/session"
	duplexfixture "audio-tools/testsupport/duplexfixture"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/schedule"
)

type testLogger struct{}

func (testLogger) Printf(string, ...any) {}

func localCoordinator(t *testing.T) *intduplex.Coordinator {
	t.Helper()
	chain := intduplex.NewLocalChain(intduplex.LocalChainConfig{
		Recognizer:  duplexfixture.NewToneRecognizer(),
		Synthesizer: duplexfixture.NewToneSynthesizer(),
		Responder:   intduplex.ScriptedResponder{Replies: map[string]string{"hello": "hi there"}},
	})
	adapter := intduplex.NewOpenAIRealtimeAdapter("openai-realtime", "gpt-realtime-2.1",
		intduplex.KeySourceFunc(func(context.Context) (string, error) { return "", nil }))
	adapter.URL = "ws://127.0.0.1:1"
	registry, err := intduplex.NewProviderRegistry(
		intduplex.ProviderRegistration{ProviderID: "local-duplex", Provider: chain, ModelID: "local-chain-v1"},
		intduplex.ProviderRegistration{ProviderID: "openai-realtime", Provider: adapter, ModelID: "gpt-realtime-2.1"},
	)
	require.NoError(t, err)
	coord, err := intduplex.NewCoordinator(intduplex.CoordinatorConfig{
		Registry: registry,
		Routes: []intduplex.Route{
			{ID: "local", ProviderID: "local-duplex", ModelID: "local-chain-v1", Kind: intduplex.RouteLocal, Label: "Local chain", Default: true},
			{ID: "openai-realtime", ProviderID: "openai-realtime", ModelID: "gpt-realtime-2.1", Kind: intduplex.RouteHosted, Label: "Hosted ceiling", Ceiling: true},
		},
	})
	require.NoError(t, err)
	return coord
}

func mountRouter(coord *intduplex.Coordinator) *mux.Router {
	router := mux.NewRouter()
	Module(Deps{Coordinator: coord, Logger: logx.Std{}, Clock: schedule.System()}).Mount(router)
	return router
}

func injectHuman(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		principal := identity.Principal{Kind: identity.ActorHuman, Subject: "operator-1", Source: identity.SourceConsumerAccessToken, Verified: true}
		next.ServeHTTP(w, r.WithContext(identity.WithPrincipal(r.Context(), principal)))
	})
}

func TestReadinessRequiresVerifiedHumanAndListsRoutes(t *testing.T) {
	router := mountRouter(localCoordinator(t))
	server := httptest.NewServer(router)
	defer server.Close()
	resp, err := http.Get(server.URL + "/api/v1/duplex/readiness")
	require.NoError(t, err)
	resp.Body.Close()
	require.Equal(t, http.StatusUnauthorized, resp.StatusCode)

	authed := httptest.NewServer(injectHuman(router))
	defer authed.Close()
	resp, err = http.Get(authed.URL + "/api/v1/duplex/readiness")
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var body map[string]any
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&body))
	require.Equal(t, "local", body["default_route"])
	require.Equal(t, false, body["hosted_admission"])
	// This fixture has no hosted admission, so admission field is false; the
	// local route is still listed and configured.
	routesAny, ok := body["routes"].([]any)
	require.True(t, ok)
	require.NotEmpty(t, routesAny)
	budgets := body["budgets"].(map[string]any)
	require.Equal(t, float64(1200), budgets["max_response_ms"])
	require.Equal(t, float64(600), budgets["max_barge_in_ms"])
}

func TestWebSocketSessionStreamsCallerTurnThroughLocalChain(t *testing.T) {
	router := injectHuman(mountRouter(localCoordinator(t)))
	server := httptest.NewServer(router)
	defer server.Close()
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/api/v1/duplex/sessions"
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	require.NoError(t, err)
	defer conn.Close()
	require.NoError(t, conn.WriteJSON(map[string]any{"type": "open", "route_id": "local"}))
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	var ready map[string]any
	require.NoError(t, conn.ReadJSON(&ready))
	require.Equal(t, "ready", ready["type"])
	require.NotEmpty(t, ready["session_id"])

	frames := append(duplexfixture.EncodeToneSpeech("hello", -120, 0.24), duplexfixture.SilenceFrames(34, -120, 3)...)
	go func() {
		for _, frame := range frames {
			_ = conn.WriteMessage(websocket.BinaryMessage, frame)
			time.Sleep(20 * time.Millisecond)
		}
	}()
	sawTranscript := false
	sawOutput := false
	sawComplete := false
	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) && !(sawTranscript && sawOutput && sawComplete) {
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		var evt map[string]any
		if err := conn.ReadJSON(&evt); err != nil {
			break
		}
		if evt["Type"] == "transcript_final" {
			if tf, ok := evt["TranscriptFinal"].(map[string]any); ok && tf["Text"] == "hello" {
				sawTranscript = true
			}
		}
		if evt["Type"] == "audio_output" {
			sawOutput = true
		}
		if evt["Type"] == "audio_response_finished" {
			if ar, ok := evt["AudioResponseFinished"].(map[string]any); ok && ar["Status"] == "complete" {
				sawComplete = true
			}
		}
	}
	require.True(t, sawTranscript, "mounted websocket did not emit the caller's final transcript")
	require.True(t, sawOutput, "mounted websocket did not stream assistant audio")
	require.True(t, sawComplete, "mounted websocket did not finish the assistant response")
}

func TestWebSocketHostedRouteRefusesUnverifiedCaller(t *testing.T) {
	router := mountRouter(localCoordinator(t))
	server := httptest.NewServer(router)
	defer server.Close()
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/api/v1/duplex/sessions"
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	require.NoError(t, err)
	defer conn.Close()
	require.NoError(t, conn.WriteJSON(map[string]any{
		"type": "open", "route_id": "openai-realtime", "remote_allowed": true, "consent": true,
		"consent_receipt": "receipt", "budget_micros": 50000,
	}))
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	var reply map[string]any
	require.NoError(t, conn.ReadJSON(&reply))
	require.Equal(t, "error", reply["type"])
	require.Contains(t, reply["error"], "verified human")
}

var _ context.Context
var _ = session.EventTranscriptFinal
var _ = testLogger{}

func TestWebSocketResumeReplaysMissedEventsAfterClientDrop(t *testing.T) {
	chain := intduplex.NewLocalChain(intduplex.LocalChainConfig{
		Recognizer:  duplexfixture.NewToneRecognizer(),
		Synthesizer: duplexfixture.NewToneSynthesizer(),
		Responder:   intduplex.ScriptedResponder{Replies: map[string]string{"hello": "hi there", "again": "after resume"}},
	})
	registry, err := intduplex.NewProviderRegistry(intduplex.ProviderRegistration{ProviderID: "local-duplex", Provider: chain, ModelID: "local-chain-v1"})
	require.NoError(t, err)
	coord, err := intduplex.NewCoordinator(intduplex.CoordinatorConfig{
		Registry: registry,
		Routes:   []intduplex.Route{{ID: "local", ProviderID: "local-duplex", ModelID: "local-chain-v1", Kind: intduplex.RouteLocal, Label: "Local chain", Default: true}},
	})
	require.NoError(t, err)
	router := injectHuman(mountRouter(coord))
	server := httptest.NewServer(router)
	defer server.Close()
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/api/v1/duplex/sessions"

	conn1, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	require.NoError(t, err)
	require.NoError(t, conn1.WriteJSON(map[string]any{"type": "open", "route_id": "local"}))
	_ = conn1.SetReadDeadline(time.Now().Add(5 * time.Second))
	var ready map[string]any
	require.NoError(t, conn1.ReadJSON(&ready))
	sessionID, _ := ready["session_id"].(string)
	require.NotEmpty(t, sessionID)

	frames := append(duplexfixture.EncodeToneSpeech("hello", -120, 0.24), duplexfixture.SilenceFrames(34, -120, 4)...)
	go func() {
		for _, frame := range frames {
			_ = conn1.WriteMessage(websocket.BinaryMessage, frame)
			time.Sleep(20 * time.Millisecond)
		}
	}()
	firstEventID := ""
	completed := false
	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) && !completed {
		_ = conn1.SetReadDeadline(time.Now().Add(2 * time.Second))
		var evt map[string]any
		if err := conn1.ReadJSON(&evt); err != nil {
			break
		}
		if firstEventID == "" {
			firstEventID, _ = evt["EventID"].(string)
		}
		if evt["Type"] == "audio_response_finished" {
			if ar, ok := evt["AudioResponseFinished"].(map[string]any); ok && ar["Status"] == "complete" {
				completed = true
			}
		}
	}
	require.True(t, completed)
	require.NotEmpty(t, firstEventID)
	_ = conn1.Close()
	time.Sleep(100 * time.Millisecond)

	conn2, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	require.NoError(t, err)
	defer conn2.Close()
	require.NoError(t, conn2.WriteJSON(map[string]any{"type": "open", "session_id": sessionID, "from_event_id": firstEventID}))
	_ = conn2.SetReadDeadline(time.Now().Add(5 * time.Second))
	var ready2 map[string]any
	require.NoError(t, conn2.ReadJSON(&ready2))
	require.Equal(t, true, ready2["resumed"])
	require.Equal(t, sessionID, ready2["session_id"])

	replayedFinal := false
	replayedOutput := false
	for i := 0; i < 40 && !(replayedFinal && replayedOutput); i++ {
		_ = conn2.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
		var evt map[string]any
		if err := conn2.ReadJSON(&evt); err != nil {
			break
		}
		if evt["Type"] == "transcript_final" {
			if tf, ok := evt["TranscriptFinal"].(map[string]any); ok && tf["Text"] == "hello" {
				replayedFinal = true
			}
		}
		if evt["Type"] == "audio_output" {
			replayedOutput = true
		}
	}
	require.True(t, replayedFinal, "resume did not replay missed transcript_final")
	require.True(t, replayedOutput, "resume did not replay missed audio_output")
	if h, ok := coord.Resume(sessionID); ok {
		_ = h.Close("test-done")
	}
}
