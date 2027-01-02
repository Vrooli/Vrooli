package duplex

import (
	"bytes"
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"

	intduplex "audio-tools/internal/duplex"
	"audio-tools/internal/session"
	"audio-tools/testsupport/duplexfixture"
)

func browserSocket(t *testing.T, coordinator *intduplex.Coordinator) *websocket.Conn {
	t.Helper()
	server := httptest.NewServer(injectHuman(mountRouter(coordinator)))
	t.Cleanup(server.Close)
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/api/v1/duplex/sessions", nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(2*time.Second)))
	return conn
}

func TestBrowserPCMStreamPreservesTimeAndRepliesInPlaybackFormat(t *testing.T) {
	conn := browserSocket(t, localCoordinator(t))
	require.NoError(t, conn.WriteJSON(map[string]any{
		"type": "open", "route_id": "local", "provider_id": "local-duplex",
		"model": "local-chain-v1", "budget_micros": 0, "playback_sample_rate": 24000,
	}))
	var ready map[string]any
	require.NoError(t, conn.ReadJSON(&ready))
	require.Equal(t, "local", ready["route_id"])
	// The browser sends 24 kHz chunks with arbitrary boundaries while the
	// voice activity detector and recognizer process 20 ms at 16 kHz.
	frames := append(duplexfixture.EncodeToneSpeech("hello", -120, 0.24), duplexfixture.SilenceFrames(34, -120, 3)...)
	pcm := intduplex.ResamplePCM16Mono(bytes.Join(frames, nil), 16000, 24000)
	for seq := 0; len(pcm) > 0; seq++ {
		n := min(1024, len(pcm))
		require.NoError(t, conn.WriteJSON(map[string]any{
			"type": "audio", "format": "pcm_s16le", "sample_rate": 24000, "sequence": seq,
			"audio_base64": pcm[:n],
		}))
		pcm = pcm[n:]
	}
	var transcript string
	for {
		var event session.SessionEvent
		require.NoError(t, conn.ReadJSON(&event))
		switch event.Type {
		case session.EventTranscriptFinal:
			transcript = event.TranscriptFinal.Text
		case session.EventAudioOutput:
			require.Equal(t, "hello", transcript)
			require.Equal(t, "pcm_s16le", event.AudioOutput.Format)
			require.EqualValues(t, 24000, event.AudioOutput.SampleRate)
			require.Len(t, event.AudioOutput.Bytes, 960)
			require.NoError(t, conn.WriteJSON(map[string]string{"type": "close"}))
			return
		}
	}
}

func TestBrowserResumeRequiresOriginalPrincipal(t *testing.T) {
	coordinator := localCoordinator(t)
	owner := identity.Principal{Kind: identity.ActorHuman, Subject: "original", Source: identity.SourceConsumerAccessToken, Verified: true}
	ctx := identity.WithPrincipal(context.Background(), owner)
	handle, err := coordinator.Open(ctx, intduplex.Request{})
	require.NoError(t, err)
	defer handle.Close("test")
	conn := browserSocket(t, coordinator)
	require.NoError(t, conn.WriteJSON(map[string]string{"type": "open", "session_id": handle.ID()}))
	var reply map[string]any
	require.NoError(t, conn.ReadJSON(&reply))
	require.Equal(t, "error", reply["type"])
	require.NotContains(t, reply, "session_id")
}
