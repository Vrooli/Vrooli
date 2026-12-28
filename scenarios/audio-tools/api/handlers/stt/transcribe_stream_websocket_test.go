package stt

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"audio-tools/internal/capabilities"
	"audio-tools/internal/logx"
	sttpkg "audio-tools/internal/stt"
	"audio-tools/internal/stt/chain"
	"audio-tools/internal/stt/session"
	sttmocks "audio-tools/testsupport/stt/chain/mocks"
	"audio-tools/testsupport/stt/segmenter/testaudio"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"
	"google.golang.org/protobuf/proto"

	"audio-tools/internal/catalog"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/common"
	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
)

type brokenSpeechSettings struct{ staticStreamConfig }

func (brokenSpeechSettings) Get(context.Context) (string, bool, error) {
	return "", false, errors.New("fixture DB read failed")
}

func TestUnreadableSpeechSettingsStopReadinessAndAdmission(t *testing.T) {
	for name, settings := range map[string]STTStreamConfigRepository{
		"storage error": brokenSpeechSettings{}, "corrupt document": staticStreamConfig{raw: `{"engine_id":`},
		"null document":    staticStreamConfig{raw: `null`},
		"unknown mode":     staticStreamConfig{raw: `{"streaming_mode":"other"}`},
		"unknown strategy": staticStreamConfig{raw: `{"strategy_preference":"other"}`},
	} {
		t.Run(name, func(t *testing.T) {
			provider := observableSTTProvider{sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{Batch: true})}
			chain := sttchain.NewChain(sttchain.Options{EnableLocal: true, LocalEngines: map[string]sttchain.Provider{"whisper-local": provider}})
			reg := catalog.DefaultEngines()
			deps := Deps{Chain: chain, Registry: reg, Selector: sttpkg.NewSelectorWithRegistry(chain, nil, reg),
				Logger: logx.Std{}, Clock: schedule.System(), StreamConfig: settings}
			ctx := context.Background()
			readiness := DictationStreamReadiness(deps)(ctx, nil)
			require.Equal(t, capabilities.StatusUnknown, readiness.Status)
			require.Empty(t, readiness.ProviderID)

			h := NewConnectHandler(deps)
			_, err := h.Transcribe(ctx, connect.NewRequest(&sttv1.TranscribeRequest{Audio: testaudio.SpeechTonePauseTone3s()}))
			require.Equal(t, connect.CodeUnavailable, connect.CodeOf(err))
			require.NotContains(t, err.Error(), "fixture DB read")
			_, err = h.ListEngines(ctx, connect.NewRequest(&sttv1.ListEnginesRequest{}))
			require.Equal(t, connect.CodeUnavailable, connect.CodeOf(err))

			server := httptest.NewServer(http.HandlerFunc(h.serveTranscribeStreamWebSocket))
			t.Cleanup(server.Close)
			conn, _, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):], nil)
			require.NoError(t, err)
			t.Cleanup(func() { _ = conn.Close() })
			writeProtoFrame(t, conn, &sttv1.TranscribeStreamRequest{Payload: &sttv1.TranscribeStreamRequest_Start{Start: &sttv1.StreamStart{
				ProtocolVersion: 2, SessionId: "unreadable-settings", ResumeToken: "unreadable-settings-token",
			}}})
			first := readProtoEvent(t, conn)
			require.Equal(t, "stream_unavailable", first.GetError().GetCode())
			require.Equal(t, readiness.Reason, first.GetError().GetMessage())
			require.Zero(t, provider.CallCount())
		})
	}
}

func TestBrowserTranscribeStreamWebSocketUsesV2AdmissionAndDone(t *testing.T) {
	deps := Deps{
		Chain:        sttchain.NewChain(sttchain.Options{}),
		Selector:     sttpkg.NewSelector(newFakeBatchExecutor("hello")),
		Sessions:     session.NewRegistry(0),
		Logger:       logx.Std{},
		Clock:        schedule.System(),
		StreamConfig: staticStreamConfig{raw: `{"streaming_mode":"off"}`},
	}
	h := NewConnectHandler(deps)
	router := mux.NewRouter()
	router.HandleFunc(BrowserTranscribeStreamWebSocketPath, h.serveTranscribeStreamWebSocket).Methods(http.MethodGet)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)

	conn, _, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):]+BrowserTranscribeStreamWebSocketPath, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })

	start := &sttv1.TranscribeStreamRequest{Payload: &sttv1.TranscribeStreamRequest_Start{Start: &sttv1.StreamStart{
		ProtocolVersion: 2, SessionId: "ws-session", ResumeToken: "ws-token",
	}}}
	writeProtoFrame(t, conn, start)
	accepted := readProtoEvent(t, conn)
	require.Equal(t, "accepted", accepted.GetSessionStatus().GetState())

	end := &sttv1.TranscribeStreamRequest{Payload: &sttv1.TranscribeStreamRequest_End{End: &sttv1.StreamEnd{}}}
	writeProtoFrame(t, conn, end)
	var sawDone bool
	for !sawDone {
		event := readProtoEvent(t, conn)
		if event.GetDone() != nil {
			sawDone = true
		}
	}
}

func TestBrowserTranscribeStreamWebSocketRejectsCrossOrigin(t *testing.T) {
	router := mux.NewRouter()
	router.HandleFunc(BrowserTranscribeStreamWebSocketPath, NewConnectHandler(Deps{Logger: logx.Std{}, Clock: schedule.System()}).serveTranscribeStreamWebSocket).Methods(http.MethodGet)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	dialer := *websocket.DefaultDialer
	headers := http.Header{"Origin": []string{"https://attacker.example"}}
	conn, response, err := dialer.Dial("ws"+server.URL[len("http"):]+BrowserTranscribeStreamWebSocketPath, headers)
	if conn != nil {
		_ = conn.Close()
	}
	require.Error(t, err)
	require.NotNil(t, response)
	require.Equal(t, http.StatusForbidden, response.StatusCode)
}

func TestDictationCompositionMismatchRefusesAdmissionWithReadinessReason(t *testing.T) {
	const model = "sherpa-onnx/streaming-zipformer-en-2023-06-26-int8-composition"
	const attachedDigest = "7f0b7ab5d33f37b3066a8697b5a21575c440bd73acbc47aa03f5bc34c550ac90"
	t.Setenv("AUDIO_SHERPA_MODEL_ID", model)
	var streamRequests atomic.Int32
	native := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz/stt" {
			_, _ = fmt.Fprintf(w, `{"streaming_model_loaded":true,"streaming_composition_sha256":%q}`, attachedDigest)
			return
		}
		streamRequests.Add(1)
		http.NotFound(w, r)
	}))
	t.Cleanup(native.Close)
	chain := sttchain.NewChain(sttchain.Options{EnableLocal: true, LocalEngines: map[string]sttchain.Provider{
		"sherpa-streaming": sttchain.NewSherpaProvider(native.URL),
		"whisper-local":    observableSTTProvider{sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{Batch: true})},
	}})
	registry := catalog.DefaultEngines()
	deps := Deps{Chain: chain, Selector: sttpkg.NewSelectorWithRegistry(chain, nil, registry), Registry: registry,
		Sessions: session.NewRegistry(0), Logger: logx.Std{}, Clock: schedule.System(),
		StreamConfig: staticStreamConfig{raw: `{"engine_id":"sherpa-streaming"}`}}
	readiness := DictationStreamReadiness(deps)(context.Background(), nil)
	require.Equal(t, capabilities.StatusUnavailable, readiness.Status)
	require.Equal(t, "sherpa-stt", readiness.ProviderID)
	require.Contains(t, readiness.Reason, model)
	require.Contains(t, readiness.Reason, "Attach the selected model or configure Audio Tools for the loaded model.")
	require.NotContains(t, readiness.Reason, attachedDigest)
	require.Empty(t, readiness.OperatorCommand)

	router := mux.NewRouter()
	router.HandleFunc(BrowserTranscribeStreamWebSocketPath, NewConnectHandler(deps).serveTranscribeStreamWebSocket).Methods(http.MethodGet)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	conn, _, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):]+BrowserTranscribeStreamWebSocketPath, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	writeProtoFrame(t, conn, &sttv1.TranscribeStreamRequest{Payload: &sttv1.TranscribeStreamRequest_Start{Start: &sttv1.StreamStart{
		ProtocolVersion: 2, SessionId: "mismatch-session", ResumeToken: "mismatch-token",
	}}})
	first := readProtoEvent(t, conn)
	require.Equal(t, "composition_mismatch", first.GetError().GetCode())
	require.Equal(t, readiness.Reason, first.GetError().GetMessage())
	_, _, err = conn.ReadMessage()
	require.Error(t, err)
	require.Zero(t, streamRequests.Load())
}

func TestBrowserTranscribeStreamWebSocketCloseIsNotCleanInputEOF(t *testing.T) {
	result := make(chan error, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		conn, err := transcribeStreamWebSocketUpgrader.Upgrade(w, req, nil)
		if err != nil {
			result <- err
			return
		}
		defer conn.Close()
		stream := &webSocketTranscribeStream{conn: conn}
		_, err = stream.Receive()
		result <- err
	}))
	t.Cleanup(server.Close)
	conn, _, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):], nil)
	require.NoError(t, err)
	require.NoError(t, conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second)))
	_ = conn.Close()
	require.ErrorIs(t, <-result, io.ErrUnexpectedEOF)
}

func TestBrowserTranscribeStreamWebSocketResumesInterruptedInput(t *testing.T) {
	sessions := session.NewRegistry(0)
	var recoveredAudio [][]byte
	var recoveredMu sync.Mutex
	executor := newFakeBatchExecutor("recovered transcript")
	executor.ExecuteFn = func(_ context.Context, req sttchain.Request) (*sttchain.Result, error) {
		recoveredMu.Lock()
		defer recoveredMu.Unlock()
		recoveredAudio = append(recoveredAudio, append([]byte(nil), req.Audio...))
		return executor.Result, nil
	}
	h := NewConnectHandler(Deps{
		Chain:        sttchain.NewChain(sttchain.Options{}),
		Selector:     sttpkg.NewSelector(executor),
		Sessions:     sessions,
		Logger:       logx.Std{},
		Clock:        schedule.System(),
		StreamConfig: staticStreamConfig{raw: `{"streaming_mode":"off"}`},
	})
	firstClosed := make(chan struct{})
	var requestCount int
	var countMu sync.Mutex
	router := mux.NewRouter()
	router.HandleFunc(BrowserTranscribeStreamWebSocketPath, func(w http.ResponseWriter, req *http.Request) {
		countMu.Lock()
		requestCount++
		ordinal := requestCount
		countMu.Unlock()
		h.serveTranscribeStreamWebSocket(w, req)
		if ordinal == 1 {
			close(firstClosed)
		}
	}).Methods(http.MethodGet)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	url := "ws" + server.URL[len("http"):] + BrowserTranscribeStreamWebSocketPath
	open := func() *websocket.Conn {
		t.Helper()
		conn, _, err := websocket.DefaultDialer.Dial(url, nil)
		require.NoError(t, err)
		return conn
	}
	audio := testaudio.SpeechTonePauseTone3s()

	first := open()
	writeProtoFrame(t, first, startMsg("resume-interrupted", "resume-token"))
	require.Equal(t, "accepted", readProtoEvent(t, first).GetSessionStatus().GetState())
	writeProtoFrame(t, first, chunkMsg(0, audio))
	_ = first.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, "interrupted"), time.Now().Add(time.Second))
	_ = first.Close()
	select {
	case <-firstClosed:
	case <-time.After(3 * time.Second):
		t.Fatal("interrupted stream handler did not return")
	}
	ledger, resumed, err := sessions.Open("resume-interrupted", "resume-token")
	require.NoError(t, err)
	require.True(t, resumed)
	state := ledger.Snapshot()
	require.Equal(t, int64(0), state.ReceivedSequence)
	require.Equal(t, session.TerminalNone, state.TerminalReason, fmt.Sprintf("disconnect must remain resumable: %+v", state))
	require.Empty(t, state.Committed, "input without StreamEnd must not create a final commit")

	second := open()
	defer second.Close()
	writeProtoFrame(t, second, startMsg("resume-interrupted", "resume-token"))
	require.Equal(t, "accepted", readProtoEvent(t, second).GetSessionStatus().GetState())
	// The server must recover its retained interval before accepting traffic.
	// A client retry remains legal and must be deduplicated rather than fed twice.
	writeProtoFrame(t, second, chunkMsg(0, audio))
	writeProtoFrame(t, second, &sttv1.TranscribeStreamRequest{Payload: &sttv1.TranscribeStreamRequest_End{End: &sttv1.StreamEnd{}}})
	var done *sttv1.StreamDone
	for done == nil {
		event := readProtoEvent(t, second)
		done = event.GetDone()
	}
	state = ledger.Snapshot()
	require.Equal(t, session.TerminalCompleted, state.TerminalReason)
	require.Equal(t, int64(0), state.ProcessedSequence)
	require.Len(t, state.Committed, 1)
	require.Equal(t, "recovered transcript", done.GetFinalText())
	recoveredMu.Lock()
	defer recoveredMu.Unlock()
	require.Len(t, recoveredAudio, 1, "only the explicitly ended attempt may run batch recognition")
	require.True(t, bytes.Equal(audio, recoveredAudio[0]), "resume must recover the complete interval without doubling a client retry")
}

func TestBrowserTranscribeStreamWebSocketResumesNativeSpeechWithoutCommittingAbortedTail(t *testing.T) {
	sessions := session.NewRegistry(0)
	provider := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{Stream: true, BackendAcknowledgements: true})
	var nativeCalls atomic.Int32
	provider.StreamFn = func(_ context.Context, start sttchain.StreamStart, chunks <-chan sttchain.AudioChunk) (<-chan sttchain.StreamEvent, error) {
		nativeCalls.Add(1)
		if !start.Dictation {
			t.Error("dictation intent lost on native stream start or resume")
		}
		out := make(chan sttchain.StreamEvent, 16)
		go func() {
			defer close(out)
			var last sttchain.AudioChunk
			for chunk := range chunks {
				last = chunk
				if chunk.Sequence == 0 {
					text := "1. First sentence."
					if start.Generation > 0 {
						text = "Recomputed first sentence."
					}
					out <- sttchain.StreamEvent{Kind: sttchain.StreamEventSegment, Segment: &sttchain.SegmentEvent{
						SegmentID: "first-endpoint", Text: text, StartSample: 0, EndSample: 2,
					}}
				}
				if chunk.Sequence == 1 {
					out <- sttchain.StreamEvent{Kind: sttchain.StreamEventPartial, Partial: &sttchain.PartialEvent{Text: "2. The quick brown"}}
				}
				out <- sttchain.StreamEvent{Kind: sttchain.StreamEventAcknowledgement, Acknowledgement: &sttchain.AcknowledgementEvent{
					ReceivedSequence: int64(chunk.Sequence), ProcessedSequence: int64(chunk.Sequence),
					ReceivedEndSample: chunk.EndSample, ProcessedEndSample: chunk.EndSample,
				}}
			}
			tail, final := "2. The quick brown, flash.", "1. First sentence. 2. The quick brown, flash."
			if last.Sequence == 2 {
				tail, final = "2. The quick brown fox jumps.", "Recomputed first sentence. 2. The quick brown fox jumps."
			}
			// Like the native adapter, this worker can still finish the partial
			// prefix when its input closes during teardown.
			out <- sttchain.StreamEvent{Kind: sttchain.StreamEventSegment, Segment: &sttchain.SegmentEvent{
				SegmentID: "tail-endpoint", Text: tail, StartSample: 2, EndSample: last.EndSample,
			}}
			out <- sttchain.StreamEvent{Kind: sttchain.StreamEventDone, Done: &sttchain.DoneEvent{FinalText: final}}
		}()
		return out, nil
	}
	alternate := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{Stream: true})
	var alternateCalls atomic.Int32
	alternate.StreamFn = func(context.Context, sttchain.StreamStart, <-chan sttchain.AudioChunk) (<-chan sttchain.StreamEvent, error) {
		alternateCalls.Add(1)
		return nil, fmt.Errorf("resume selected an unrelated recognizer")
	}
	chain := sttchain.NewChain(sttchain.Options{LocalEngines: map[string]sttchain.Provider{
		"test-native": provider, "alternate-native": alternate,
	}, EnableLocal: true})
	h := NewConnectHandler(Deps{
		Chain: chain, Selector: sttpkg.NewSelector(newFakeBatchExecutor("unused")), Sessions: sessions,
		StreamConfig: staticStreamConfig{raw: `{"strategy_preference":"passthrough"}`}, Logger: logx.Std{}, Clock: schedule.System(),
	})
	closed := make(chan struct{}, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		h.serveTranscribeStreamWebSocket(w, req)
		closed <- struct{}{}
	}))
	t.Cleanup(server.Close)
	open := func(generation uint64) *websocket.Conn {
		t.Helper()
		conn, _, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):], nil)
		require.NoError(t, err)
		t.Cleanup(func() { _ = conn.Close() })
		require.NoError(t, conn.SetReadDeadline(time.Now().Add(5*time.Second)))
		start := startMsg("native-replay", "replay-token")
		start.GetStart().Dictation = true
		start.GetStart().InputFormat = commonv1.AudioFormat_AUDIO_FORMAT_PCM_S16LE
		start.GetStart().Config = &sttv1.StreamConfig{EngineId: "test-native"}
		if generation > 0 {
			start.GetStart().Config.EngineId = "alternate-native"
		}
		start.GetStart().Generation = generation
		writeProtoFrame(t, conn, start)
		require.Equal(t, "accepted", readProtoEvent(t, conn).GetSessionStatus().GetState())
		return conn
	}
	writeChunk := func(conn *websocket.Conn, sequence uint64) {
		t.Helper()
		chunk := chunkMsg(sequence, make([]byte, 4))
		chunk.GetAudioChunk().StartSample, chunk.GetAudioChunk().EndSample = int64(sequence)*2, int64(sequence+1)*2
		writeProtoFrame(t, conn, chunk)
	}
	first := open(0)
	writeChunk(first, 0)
	writeChunk(first, 1)
	require.Equal(t, "1. First sentence.", readProtoEvent(t, first).GetSegment().GetText())
	require.NotNil(t, readProtoEvent(t, first).GetAcknowledgement())
	require.Equal(t, "2. The quick brown", readProtoEvent(t, first).GetPartial().GetText())
	require.Equal(t, int64(1), readProtoEvent(t, first).GetAcknowledgement().GetProcessedSequence())
	require.NoError(t, first.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(4001, "test interruption"), time.Now().Add(time.Second)))
	_ = first.Close()
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("interrupted stream handler did not release the transport")
	}
	ledger, _, err := sessions.Open("native-replay", "replay-token")
	require.NoError(t, err)
	require.Equal(t, []session.Segment{{ID: "first-endpoint", Text: "1. First sentence.", EndSample: 2}}, ledger.CommittedSegments())

	second := open(1)
	backfill := readProtoEvent(t, second).GetSegment()
	require.Equal(t, "first-endpoint", backfill.GetSegmentId())
	require.Equal(t, "1. First sentence.", backfill.GetText())
	writeChunk(second, 2)
	writeProtoFrame(t, second, &sttv1.TranscribeStreamRequest{Payload: &sttv1.TranscribeStreamRequest_End{End: &sttv1.StreamEnd{}}})
	var segments []string
	for {
		frame := readProtoEvent(t, second)
		if segment := frame.GetSegment(); segment != nil {
			segments = append(segments, segment.GetText())
		}
		if done := frame.GetDone(); done != nil {
			require.Equal(t, "completed", done.GetTerminalReason())
			require.Equal(t, int64(6), done.GetProcessedEndSample())
			require.Equal(t, "1. First sentence.\n2. The quick brown fox jumps.", done.GetFinalText())
			break
		}
	}
	require.Equal(t, []string{"2. The quick brown fox jumps."}, segments, "only the new endpoint is emitted after backfill")

	// The client can lose the final response after the ledger completes.
	// A later socket should get the saved response without a decoder call.
	third := open(2)
	require.Equal(t, "1. First sentence.", readProtoEvent(t, third).GetSegment().GetText())
	require.Equal(t, "2. The quick brown fox jumps.", readProtoEvent(t, third).GetSegment().GetText())
	require.Equal(t, int64(6), readProtoEvent(t, third).GetAcknowledgement().GetProcessedEndSample())
	require.Equal(t, "1. First sentence.\n2. The quick brown fox jumps.", readProtoEvent(t, third).GetDone().GetFinalText())
	require.Equal(t, int32(2), nativeCalls.Load())
	require.Zero(t, alternateCalls.Load(), "a reconnect must preserve the native route")
}

func TestBrowserTranscribeStreamWebSocketBackfillsCommittedSegmentBeforeAudio(t *testing.T) {
	const sessionID = "ws-backfill-session"
	const resumeToken = "ws-backfill-token"
	sessions := session.NewRegistry(0)
	ledger, resumed, err := sessions.Open(sessionID, resumeToken)
	require.NoError(t, err)
	require.False(t, resumed)
	_, err = ledger.Receive(session.Chunk{Sequence: 0, StartSample: 0, EndSample: 1600, Audio: []byte{1, 2}})
	require.NoError(t, err)
	require.NoError(t, ledger.AcknowledgeProcessed(0)) // compacts the producing PCM interval.
	_, err = ledger.Commit(session.Segment{ID: "stable-ws-segment", Text: "committed before disconnect", StartSample: 320, EndSample: 1600})
	require.NoError(t, err)
	before := ledger.Snapshot()
	require.Empty(t, before.Replay)
	require.Equal(t, int64(0), before.ProcessedSequence)

	h := NewConnectHandler(Deps{
		Chain: sttchain.NewChain(sttchain.Options{}), Selector: sttpkg.NewSelector(newFakeBatchExecutor("must not run")),
		Sessions: sessions, Logger: logx.Std{}, Clock: schedule.System(),
		StreamConfig: staticStreamConfig{raw: `{"streaming_mode":"off"}`},
	})
	returned := make(chan struct{})
	router := mux.NewRouter()
	router.HandleFunc(BrowserTranscribeStreamWebSocketPath, func(w http.ResponseWriter, req *http.Request) {
		h.serveTranscribeStreamWebSocket(w, req)
		close(returned)
	}).Methods(http.MethodGet)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	url := "ws" + server.URL[len("http"):] + BrowserTranscribeStreamWebSocketPath
	conn, _, err := websocket.DefaultDialer.Dial(url, nil)
	require.NoError(t, err)
	start := startMsg(sessionID, resumeToken)
	start.GetStart().Generation = 9
	writeProtoFrame(t, conn, start)
	accepted := readProtoEvent(t, conn)
	require.Equal(t, "accepted", accepted.GetSessionStatus().GetState())

	// No new PCM is sent: the next event must be backfilled from the durable
	// ledger, proving that acknowledged/compacted audio cannot strand a commit.
	replayed := readProtoEvent(t, conn)
	segment := replayed.GetSegment()
	require.NotNil(t, segment)
	require.Equal(t, "stable-ws-segment", segment.GetSegmentId())
	require.Equal(t, "committed before disconnect", segment.GetText())
	require.Equal(t, int64(320), segment.GetStartSample())
	require.Equal(t, int64(1600), segment.GetEndSample())
	require.Equal(t, uint64(9), segment.GetGeneration())
	after := ledger.Snapshot()
	require.Equal(t, before.ReceivedSequence, after.ReceivedSequence)
	require.Equal(t, before.ProcessedSequence, after.ProcessedSequence)
	require.Equal(t, before.Replay, after.Replay)
	require.Equal(t, before.Committed, after.Committed, "backfill must not append a duplicate commit")

	_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, "done"), time.Now().Add(time.Second))
	_ = conn.Close()
	select {
	case <-returned:
	case <-time.After(3 * time.Second):
		t.Fatal("resumed WebSocket handler did not return")
	}
}

func writeProtoFrame(t *testing.T, conn *websocket.Conn, request *sttv1.TranscribeStreamRequest) {
	t.Helper()
	data, err := proto.Marshal(request)
	require.NoError(t, err)
	require.NoError(t, conn.WriteMessage(websocket.BinaryMessage, data))
}

func readProtoEvent(t *testing.T, conn *websocket.Conn) *sttv1.TranscribeStreamEvent {
	t.Helper()
	_, data, err := conn.ReadMessage()
	require.NoError(t, err)
	event := new(sttv1.TranscribeStreamEvent)
	require.NoError(t, proto.Unmarshal(data, event))
	return event
}

func TestBrowserReviewNeverCommitsSuppressedPhrase(t *testing.T) {
	resetSpeakerCfg()
	t.Cleanup(resetSpeakerCfg)
	exec := newFakeBatchExecutor("Thank you.")
	exec.Result.Confidence = &sttchain.Confidence{NoSpeechProb: .05, AvgLogProb: -.2}
	h := NewConnectHandler(Deps{Chain: sttchain.NewChain(sttchain.Options{}), Selector: sttpkg.NewSelector(exec),
		Sessions: session.NewRegistry(0), Logger: logx.Std{}, Clock: schedule.System(),
		StreamConfig: staticStreamConfig{raw: `{"streaming_mode":"off"}`}})
	server := httptest.NewServer(http.HandlerFunc(h.serveTranscribeStreamWebSocket))
	t.Cleanup(server.Close)
	conn, _, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):], nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(5*time.Second)))
	start := startMsg("review-turn", "review-token")
	start.GetStart().Dictation = true
	start.GetStart().InputFormat = commonv1.AudioFormat_AUDIO_FORMAT_PCM_S16LE
	writeProtoFrame(t, conn, start)
	require.Equal(t, "accepted", readProtoEvent(t, conn).GetSessionStatus().GetState())
	writeProtoFrame(t, conn, chunkMsg(0, make([]byte, 3200)))
	writeProtoFrame(t, conn, &sttv1.TranscribeStreamRequest{Payload: &sttv1.TranscribeStreamRequest_End{End: &sttv1.StreamEnd{}}})
	for {
		event := readProtoEvent(t, conn)
		require.Nil(t, event.GetSegment())
		if done := event.GetDone(); done != nil {
			require.Empty(t, done.FinalText)
			require.Equal(t, "Thank you.", done.ReviewText)
			require.EqualValues(t, 1600, done.ProcessedEndSample)
			return
		}
	}
}
