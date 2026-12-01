package stt

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"audio-tools/internal/ai/sttchain"
	"audio-tools/internal/logx"
	"audio-tools/internal/modelcatalog"
	sttpkg "audio-tools/internal/stt"
	"audio-tools/internal/stt/session"
	"audio-tools/internal/sttengine"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/api-core/storage"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/common"
	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
	sttconnect "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt/stt_v1connect"
)

const retainedTestModel = "sherpa-onnx/streaming-zipformer-en-2023-06-26-int8-composition"

type nativeTurnCapture struct {
	captureStreamTransport
	ctx    context.Context
	onSend func(*sttv1.TranscribeStreamEvent)
}

func (s *nativeTurnCapture) Receive() (*sttv1.TranscribeStreamRequest, error) {
	<-s.ctx.Done()
	return nil, s.ctx.Err()
}

func (s *nativeTurnCapture) Send(event *sttv1.TranscribeStreamEvent) error {
	s.onSend(event)
	return s.captureStreamTransport.Send(event)
}

func TestRetainedNativeAttachmentDoesNotResendRetiredPartial(t *testing.T) {
	start := &sttv1.StreamStart{}
	ledger, err := session.New(session.Config{SessionID: "segment-scope", ResumeToken: "fixture", MaxBytes: 1024})
	require.NoError(t, err)
	_, err = ledger.BindNativeRoute(session.NativeRoute{EngineID: "test", ModelID: "fixture", StartContract: nativeStartContract(start)})
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	turn := &nativeTurn{ctx: ctx, cancel: cancel, ledger: ledger, idle: time.Second, finished: make(chan struct{})}
	require.NoError(t, turn.Send(protoSessionStatus(&sttchain.SessionStatusEvent{State: "accepted"})))
	require.NoError(t, turn.Send(protoPartial(&sttchain.PartialEvent{Text: "retired preview", SegmentLocal: true})))
	committed := session.Segment{ID: "1", Text: "committed text", EndSample: 1600}
	stream := &nativeTurnCapture{ctx: ctx, onSend: func(event *sttv1.TranscribeStreamEvent) {
		switch {
		case event.GetSessionStatus().GetState() == "accepted":
			// The writer has already snapshotted the previous partial.
			// Commit while it sends acceptance, then publish the new preview.
			_, err := ledger.Commit(committed)
			require.NoError(t, err)
			require.NoError(t, turn.Send(protoNativeCommit(committed, 1)))
			require.NoError(t, turn.Send(protoPartial(&sttchain.PartialEvent{Text: "next preview", SegmentLocal: true})))
		case event.GetPartial().GetText() == "next preview":
			require.NoError(t, turn.Send(protoDone(&sttchain.DoneEvent{FinalText: committed.Text})))
			turn.complete(nil)
		}
	}}
	require.NoError(t, turn.attach(ctx, stream, start))
	require.Len(t, stream.events, 4)
	require.Equal(t, "accepted", stream.events[0].GetSessionStatus().GetState())
	require.Equal(t, "committed text", stream.events[1].GetSegment().GetText())
	require.Equal(t, "next preview", stream.events[2].GetPartial().GetText())
	require.Equal(t, "committed text", stream.events[3].GetDone().GetFinalText())
	require.Nil(t, turn.partial)
}

func TestRetainedNativeOwnerCrossesWebSocketAndConnect(t *testing.T) {
	t.Setenv("AUDIO_SHERPA_MODEL_ID", retainedTestModel)
	model, ok := modelcatalog.Default().ByEngineModelID("sherpa-streaming", retainedTestModel)
	require.True(t, ok)
	var nativeStarts, nativeEnds atomic.Int32
	frames := make(chan byte, 16)
	allowFirstAck := make(chan struct{})
	receiverGone := make(chan int32, 8)
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/stream" {
			_ = json.NewEncoder(w).Encode(map[string]any{"streaming_model_loaded": true, "streaming_composition_sha256": model.RuntimeCompositionSHA256})
			return
		}
		upgrader := websocket.Upgrader{}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		incarnation := nativeStarts.Add(1)
		defer func() { receiverGone <- incarnation }()
		var start map[string]any
		if conn.ReadJSON(&start) != nil || start["composition_sha256"] != model.RuntimeCompositionSHA256 {
			return
		}
		if conn.WriteJSON(map[string]any{"type": "ready", "composition_sha256": model.RuntimeCompositionSHA256}) != nil {
			return
		}
		var count int
		for {
			op, data, err := conn.ReadMessage()
			if err != nil {
				return
			}
			if op == websocket.TextMessage {
				nativeEnds.Add(1)
				if incarnation == 2 {
					return // Resource disappears after accepting the durable end marker.
				}
				_ = conn.WriteJSON(map[string]any{"type": "done"})
				return
			}
			frames <- data[0]
			count++
			if count == 1 {
				<-allowFirstAck // Browser loses frame 0's acknowledgement.
			}
			if conn.WriteJSON(map[string]any{"type": "segment", "text": []string{"First.", "Second.", "Third."}[count-1],
				"start_ms": (count - 1) * 50, "end_ms": count * 50}) != nil {
				return
			}
			if conn.WriteJSON(map[string]any{"type": "processed", "processed_batches": count}) != nil {
				return
			}
		}
	}))
	t.Cleanup(provider.Close)
	releaseFirst := false
	defer func() {
		if !releaseFirst {
			close(allowFirstAck)
		}
	}()

	registry := sttengine.Default()
	chain := sttchain.NewChain(sttchain.Options{EnableLocal: true, LocalEngines: map[string]sttchain.Provider{
		"sherpa-streaming": sttchain.NewSherpaProvider(provider.URL),
	}})
	dataRoot := t.TempDir()
	roots := filerouting.New(storage.Paths{DataDir: dataRoot})
	sessions, err := session.NewRoutedDiskRegistry(roots, 0)
	require.NoError(t, err)
	lifetime := NewNativeTurnLifetime(context.Background())
	h := NewConnectHandler(Deps{Chain: chain, Selector: sttpkg.NewSelectorWithRegistry(chain, nil, registry), Registry: registry,
		Sessions: sessions, Logger: logx.Std{}, Clock: schedule.System(), NativeTurnLifetime: lifetime,
		StreamConfig: staticStreamConfig{raw: `{"engine_id":"sherpa-streaming","strategy_preference":"passthrough"}`}})
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		require.NoError(t, lifetime.Close(ctx))
	})
	mux := http.NewServeMux()
	mux.HandleFunc(BrowserTranscribeStreamWebSocketPath, h.serveTranscribeStreamWebSocket)
	path, connectHandler := sttconnect.NewSTTServiceHandler(h)
	mux.Handle(path, connectHandler)
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := identity.WithPrincipal(r.Context(), identity.Principal{
			Kind: identity.ActorHuman, Subject: r.Header.Get("X-Test-Principal"), Verified: true, Issuer: "fixture",
		})
		mux.ServeHTTP(w, r.WithContext(ctx))
	}))
	server.EnableHTTP2 = true
	server.StartTLS()
	t.Cleanup(server.Close)

	sessionID := "retained-mixed"
	start := func(token string) *sttv1.TranscribeStreamRequest {
		msg := startMsg(sessionID, token)
		msg.GetStart().InputFormat = commonv1.AudioFormat_AUDIO_FORMAT_PCM_S16LE
		msg.GetStart().InputSampleRateHz = 16000
		msg.GetStart().Config = &sttv1.StreamConfig{EngineId: "sherpa-streaming"}
		return msg
	}
	chunk := func(seq uint64) *sttv1.TranscribeStreamRequest {
		audio := make([]byte, 1600)
		audio[0] = byte(seq + 1)
		msg := chunkMsg(seq, audio)
		msg.GetAudioChunk().StartSample = int64(seq) * 800
		msg.GetAudioChunk().EndSample = int64(seq+1) * 800
		return msg
	}
	ws := func(actor, token string) *websocket.Conn {
		dialer := *websocket.DefaultDialer
		dialer.TLSClientConfig = server.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
		dialer.TLSClientConfig.NextProtos = []string{"http/1.1"}
		conn, _, err := dialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+BrowserTranscribeStreamWebSocketPath,
			http.Header{"X-Test-Principal": {actor}})
		require.NoError(t, err)
		t.Cleanup(func() { _ = conn.Close() })
		require.NoError(t, conn.SetReadDeadline(time.Now().Add(4*time.Second)))
		writeProtoFrame(t, conn, start(token))
		return conn
	}

	first := ws("initiator", "token")
	accepted := readProtoEvent(t, first).GetSessionStatus()
	require.Equal(t, "accepted", accepted.GetState())
	writeProtoFrame(t, first, chunk(0))
	select {
	case frame := <-frames:
		require.EqualValues(t, 1, frame)
	case <-time.After(3 * time.Second):
		t.Fatal("first native input never arrived")
	}
	require.NoError(t, first.Close())
	marker := filepath.Join(dataRoot, "stt-session-spool", sessionID+".native-replay")
	claim, err := os.ReadFile(marker)
	require.NoError(t, err)
	require.Empty(t, claim, "the detached recognizer keeps its full claim during grace")

	// Raw principal headers cannot change the original actor. One correct
	// token with a different verified actor cannot detach the owner.
	denied := ws("different", "token")
	require.Equal(t, "stream_failed_precondition", readProtoEvent(t, denied).GetError().GetCode())
	require.NoError(t, denied.Close())
	require.EqualValues(t, 1, nativeStarts.Load())
	require.Zero(t, nativeEnds.Load())

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	client := sttconnect.NewSTTServiceClient(server.Client(), server.URL).TranscribeStream(ctx)
	client.RequestHeader().Set("X-Test-Principal", "initiator")
	require.NoError(t, client.Send(start("token")))
	event, err := client.Receive()
	require.NoError(t, err)
	require.Greater(t, event.GetSessionStatus().GetGeneration(), accepted.GetGeneration())
	claim, err = os.ReadFile(marker)
	require.NoError(t, err)
	require.Empty(t, claim, "hot reattachment must reuse the existing active claim")
	require.NoError(t, client.Send(chunk(0))) // Already queued upstream while the first ack was withheld.
	require.NoError(t, client.Send(chunk(1)))
	close(allowFirstAck)
	releaseFirst = true
	for {
		event, err = client.Receive()
		require.NoError(t, err)
		if event.GetAcknowledgement().GetProcessedEndSample() == 1600 {
			break
		}
	}
	require.NoError(t, client.CloseRequest()) // Half-close without End keeps the owner live.
	require.NoError(t, client.CloseResponse())

	third := ws("initiator", "token")
	require.Equal(t, "accepted", readProtoEvent(t, third).GetSessionStatus().GetState())
	writeProtoFrame(t, third, chunk(2))
	writeProtoFrame(t, third, &sttv1.TranscribeStreamRequest{Payload: &sttv1.TranscribeStreamRequest_End{End: &sttv1.StreamEnd{}}})
	var segments []string
	for {
		event := readProtoEvent(t, third)
		if segment := event.GetSegment(); segment != nil {
			segments = append(segments, segment.GetText())
			require.EqualValues(t, len(segments)*800, segment.GetEndSample())
		}
		if done := event.GetDone(); done != nil {
			require.Equal(t, "completed", done.GetTerminalReason())
			require.EqualValues(t, 2400, done.GetProcessedEndSample())
			break
		}
	}
	require.Equal(t, []string{"First.", "Second.", "Third."}, segments)
	for _, expected := range []byte{2, 3} {
		select {
		case actual := <-frames:
			require.Equal(t, expected, actual)
		default:
			t.Fatal("native input was omitted")
		}
	}
	require.Empty(t, frames)
	require.EqualValues(t, 1, nativeStarts.Load())
	require.EqualValues(t, 1, nativeEnds.Load())
	require.Eventually(t, func() bool {
		h.nativeTurns.mu.Lock()
		defer h.nativeTurns.mu.Unlock()
		return len(h.nativeTurns.turns) == 0
	}, time.Second, time.Millisecond)
	select {
	case <-receiverGone:
	case <-time.After(time.Second):
		t.Fatal("native socket did not close")
	}

	sessionID = "retained-cold-after-end"
	lost := ws("initiator", "token")
	require.Equal(t, "accepted", readProtoEvent(t, lost).GetSessionStatus().GetState())
	writeProtoFrame(t, lost, chunk(0))
	writeProtoFrame(t, lost, &sttv1.TranscribeStreamRequest{Payload: &sttv1.TranscribeStreamRequest_End{End: &sttv1.StreamEnd{}}})
	for {
		event := readProtoEvent(t, lost)
		if event.GetError() != nil {
			require.Equal(t, "backend_restart", event.GetError().GetCode())
			break
		}
		require.Nil(t, event.GetDone(), "resource death cannot manufacture a successful final")
	}
	require.NoError(t, lost.Close())
	cold := ws("initiator", "token")
	require.Equal(t, "accepted", readProtoEvent(t, cold).GetSessionStatus().GetState())
	// The replacement must consume durable PCM from zero and recover End,
	// even though the consumer never transmits any more PCM or StreamEnd.
	var coldSegments int
	for {
		event := readProtoEvent(t, cold)
		if event.GetSegment() != nil {
			coldSegments++
		}
		if done := event.GetDone(); done != nil {
			require.Equal(t, "completed", done.GetTerminalReason())
			require.EqualValues(t, 800, done.GetProcessedEndSample())
			require.Equal(t, "First.", done.GetFinalText())
			break
		}
	}
	require.Equal(t, 1, coldSegments)
	require.EqualValues(t, 3, nativeStarts.Load())
	require.EqualValues(t, 3, nativeEnds.Load())
	require.Len(t, frames, 2)
	require.EqualValues(t, 1, <-frames)
	require.EqualValues(t, 1, <-frames)

	sessionID = "retained-shutdown"
	detached := ws("initiator", "token")
	require.Equal(t, "accepted", readProtoEvent(t, detached).GetSessionStatus().GetState())
	writeProtoFrame(t, detached, chunk(0))
	for readProtoEvent(t, detached).GetAcknowledgement().GetProcessedEndSample() != 800 {
	}
	require.NoError(t, detached.Close())
	stop, stopCancel := context.WithTimeout(t.Context(), time.Second)
	defer stopCancel()
	require.NoError(t, lifetime.Close(stop))
	for observed := int32(0); observed != 4; {
		select {
		case observed = <-receiverGone:
		case <-stop.Done():
			t.Fatal("API shutdown left detached native recognizer running")
		}
	}
	require.EqualValues(t, 4, nativeStarts.Load())
	require.EqualValues(t, 3, nativeEnds.Load(), "owner shutdown cannot emit clean native end")
	boundActor := nativeStreamActor(identity.WithPrincipal(t.Context(), identity.Principal{
		Kind: identity.ActorHuman, Subject: "initiator", Verified: true, Issuer: "fixture",
	}))
	ledger, recovered, err := sessions.OpenStreamContext(t.Context(), sessionID, "token", boundActor)
	require.NoError(t, err)
	require.True(t, recovered)
	require.Len(t, ledger.Snapshot().Replay, 1)
	require.Equal(t, session.TerminalNone, ledger.MetadataSnapshot().TerminalReason)

}

func TestNativeTurnShutdownCancelsAndJoinsWithoutRequestValues(t *testing.T) {
	type foreignKey struct{}
	lifetime := NewNativeTurnLifetime(context.Background())
	registry := session.NewRegistry(0)
	ctx := context.WithValue(t.Context(), foreignKey{}, "request-only")
	root, release, err := lifetime.begin()
	require.NoError(t, err)
	owner, err := registry.OwnerContext(root, ctx)
	require.NoError(t, err)
	require.Nil(t, owner.Value(foreignKey{}))
	released := make(chan struct{})
	go func() {
		<-owner.Done()
		close(released)
		release()
	}()
	stop, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	require.NoError(t, lifetime.Close(stop))
	require.Equal(t, context.Canceled, owner.Err())
	require.Error(t, func() error { _, _, err := lifetime.begin(); return err }())
	select {
	case <-released:
	default:
		t.Fatal("shutdown returned before owner exit")
	}
}
