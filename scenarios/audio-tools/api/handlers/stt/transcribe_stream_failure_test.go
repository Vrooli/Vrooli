package stt

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"testing/synctest"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"

	sttpkg "audio-tools/internal/stt"
	"audio-tools/internal/stt/chain"
	"audio-tools/internal/stt/session"
	sttmocks "audio-tools/testsupport/stt/chain/mocks"
	"audio-tools/testsupport/stt/segmenter/testaudio"
	"audio-tools/testsupport/testutil/mocks"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/common"
	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
)

type captureStreamTransport struct {
	events []*sttv1.TranscribeStreamEvent
}

type pendingAdmission struct {
	*sttmocks.FakeProvider
	captureStreamTransport
}

func (p *pendingAdmission) IsAvailable(ctx context.Context) bool {
	<-ctx.Done()
	return false
}

func (p *pendingAdmission) Receive() (*sttv1.TranscribeStreamRequest, error) {
	frame := startMsg("cold-start", "token")
	frame.GetStart().Config = &sttv1.StreamConfig{EngineId: "whisper-local"}
	return frame, nil
}

func TestStreamAdmissionTimeoutSurvivesProviderSelection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &pendingAdmission{FakeProvider: sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{Batch: true})}
		chain := sttchain.NewChain(sttchain.Options{EnableLocal: true, LocalEngines: map[string]sttchain.Provider{"whisper-local": p}})
		h := NewConnectHandler(Deps{Chain: chain, Selector: sttpkg.NewSelector(chain), Logger: mocks.NewFakeLogger(), Clock: schedule.System()})
		begin := time.Now()
		err := h.transcribeStream(context.Background(), p)
		require.Equal(t, streamAdmissionTimeout, time.Since(begin))
		require.Empty(t, p.events)
		require.Zero(t, p.CallCount())
		require.Equal(t, connect.CodeDeadlineExceeded, connect.CodeOf(err))
		var rpcErr *connect.Error
		require.ErrorAs(t, err, &rpcErr)
		require.Equal(t, "timed-out", rpcErr.Meta().Get("Audio-Stream-Admission"))
		require.Equal(t, "stream_deadline_exceeded", webSocketAdmissionFailure(err).GetError().GetCode())
	})
}

func TestConnectStreamRequiresVerifiedTailAndProviderCompletion(t *testing.T) {
	for _, tc := range []struct {
		name          string
		ackSequence   int64
		ackEnd        int64
		providerError bool
		omitDone      bool
		wantReason    string
	}{
		{name: "full coverage", ackSequence: 1, ackEnd: 6, wantReason: "completed"},
		{name: "missing tail despite final text", ackSequence: 0, ackEnd: 4, wantReason: "incomplete_coverage"},
		{name: "mismatched tail sample", ackSequence: 1, ackEnd: 10, wantReason: "incomplete_coverage"},
		{name: "provider error after coverage", ackSequence: 1, ackEnd: 6, providerError: true, wantReason: "pipeline_failed"},
		{name: "provider closes without done", ackSequence: 1, ackEnd: 6, omitDone: true, wantReason: "pipeline_failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prov := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{Stream: true, BackendAcknowledgements: true})
			prov.StreamFn = func(_ context.Context, _ sttchain.StreamStart, chunks <-chan sttchain.AudioChunk) (<-chan sttchain.StreamEvent, error) {
				out := make(chan sttchain.StreamEvent, 3)
				go func() {
					defer close(out)
					for range chunks {
					}
					out <- sttchain.StreamEvent{Kind: sttchain.StreamEventAcknowledgement, Acknowledgement: &sttchain.AcknowledgementEvent{
						ReceivedSequence: tc.ackSequence, ReceivedEndSample: tc.ackEnd,
						ProcessedSequence: tc.ackSequence, ProcessedEndSample: tc.ackEnd,
					}}
					if tc.providerError {
						out <- sttchain.StreamEvent{Kind: sttchain.StreamEventError, Error: errors.New("backend failed to finalize")}
					}
					if !tc.omitDone {
						out <- sttchain.StreamEvent{Kind: sttchain.StreamEventDone, Done: &sttchain.DoneEvent{FinalText: "first words"}}
					}
				}()
				return out, nil
			}
			sessions := session.NewRegistry(0)
			chain := sttchain.NewChain(sttchain.Options{LocalEngines: map[string]sttchain.Provider{"test-native": prov}, EnableLocal: true})
			client := newBidiServiceClient(t, Deps{Chain: chain, Selector: sttpkg.NewSelector(newFakeBatchExecutor("unused")), Sessions: sessions,
				StreamConfig: staticStreamConfig{raw: `{"strategy_preference":"passthrough"}`},
			})
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			stream := client.TranscribeStream(ctx)
			start := startMsg("coverage-session", "coverage-token")
			start.GetStart().InputFormat = commonv1.AudioFormat_AUDIO_FORMAT_PCM_S16LE
			start.GetStart().Config = &sttv1.StreamConfig{EngineId: "test-native"}
			first := chunkMsg(0, make([]byte, 8))
			tail := chunkMsg(1, make([]byte, 4))
			tail.GetAudioChunk().StartSample, tail.GetAudioChunk().EndSample = 4, 6
			end := &sttv1.TranscribeStreamRequest{Payload: &sttv1.TranscribeStreamRequest_End{End: &sttv1.StreamEnd{}}}
			require.NoError(t, sendStream(t, stream, start, first, tail, end))
			require.NoError(t, stream.CloseRequest())
			events, err := receiveEvents(t, stream)
			require.NoError(t, err)
			require.GreaterOrEqual(t, len(events), 2)
			ack, done := events[len(events)-2].GetAcknowledgement(), events[len(events)-1].GetDone()
			require.NotNil(t, ack)
			require.NotNil(t, done)
			require.Equal(t, int64(1), ack.GetReceivedSequence())
			require.Equal(t, int64(6), ack.GetReceivedEndSample())
			require.Equal(t, tc.wantReason, done.GetTerminalReason())
			ledger, resumed, err := sessions.Open("coverage-session", "coverage-token")
			require.NoError(t, err)
			require.True(t, resumed)
			if tc.wantReason == "completed" {
				require.Equal(t, int64(1), done.GetProcessedSequence())
				require.Equal(t, int64(6), done.GetProcessedEndSample())
				require.Empty(t, ledger.Snapshot().Replay)
			} else {
				require.Equal(t, int64(-1), done.GetProcessedSequence())
				require.Zero(t, done.GetProcessedEndSample())
				require.Len(t, ledger.Snapshot().Replay, 2)
			}
			require.Equal(t, done.GetProcessedSequence(), ack.GetProcessedSequence())
			require.Equal(t, done.GetProcessedEndSample(), ack.GetProcessedEndSample())
		})
	}
}

func (s *captureStreamTransport) Receive() (*sttv1.TranscribeStreamRequest, error) { return nil, nil }
func (s *captureStreamTransport) Send(event *sttv1.TranscribeStreamEvent) error {
	s.events = append(s.events, event)
	return nil
}
func (s *captureStreamTransport) RequestHeader() http.Header { return make(http.Header) }

func TestLogStreamPumpFailureEmitsSafeStructuredMetadata(t *testing.T) {
	lg := mocks.NewFakeLogger()
	secretMarker := "caller-data-must-not-be-logged"
	err := &streamPumpError{stage: "receive", cause: connect.NewError(connect.CodeUnavailable, errors.New(secretMarker))}
	state := session.MetadataSnapshot{
		ReceivedSequence: 567, ProcessedSequence: -1, RetainedBytes: 18_612_180,
		ReceivedEndSample: 9_306_090, CommittedCount: 60,
	}

	logStreamPumpFailure(lg, err, state)

	require.Len(t, lg.Entries(), 1)
	line := lg.Entries()[0]
	for _, want := range []string{
		"event=stt_stream_input_failure", "stage=receive", "cause_kind=connect_error",
		"connect_code=unavailable", "outcome=error", "received_sequence=567",
		"processed_sequence=-1", "retained_bytes=18612180", "received_end_sample=9306090",
		"committed_segments=60",
	} {
		require.Contains(t, line, want)
	}
	require.NotContains(t, line, secretMarker)
	require.NotContains(t, line, "text=")
	require.NotContains(t, line, "audio=")
	require.NotContains(t, line, "session_id=")
	_, kind, code, outcome := streamPumpFailureMetadata(err)
	require.Equal(t, "connect_error", kind)
	require.Equal(t, "unavailable", code)
	require.Equal(t, "error", outcome)
}

func TestPipelineFailureCannotBePromotedToSuccessfulEOF(t *testing.T) {
	ledger, err := session.New(session.Config{SessionID: "session-a", ResumeToken: "token-a", MaxBytes: 8})
	require.NoError(t, err)
	_, err = ledger.Receive(session.Chunk{Sequence: 0, StartSample: 0, EndSample: 2, Audio: []byte{1, 2}})
	require.NoError(t, err)

	// The stream path drains runErr after EOF and then enters finishStream. A
	// pipeline failure must make that normal-input EOF explicitly unsuccessful.
	markStreamPipelineFailure(ledger)

	state := ledger.Snapshot()
	require.Equal(t, session.TerminalReason("pipeline_failed"), state.TerminalReason)
	require.Equal(t, int64(-1), state.ProcessedSequence)
	require.Len(t, state.Replay, 1, "unprocessed audio must remain recoverable")
	require.ErrorIs(t, ledger.Complete(), session.ErrTerminal, "EOF completion must not override pipeline failure")
}

func TestResumedStreamPreservesPriorCommitWhenReplayMovesVADBoundary(t *testing.T) {
	registry := session.NewRegistry(0)
	ledger, _, err := registry.Open("resume-segment", "resume-token")
	require.NoError(t, err)
	existing := session.Segment{ID: "resume-segment:0:0:2", Text: "the first transcript", StartSample: 0, EndSample: 2}
	_, err = ledger.Commit(existing)
	require.NoError(t, err)
	segment := &sttchain.SegmentEvent{SegmentID: existing.ID, Text: "a revised transcript", StartSample: 0, EndSample: 3, SpeakerPolicy: "revised"}
	start := &sttchain.StreamStart{SessionID: "resume-segment"}

	committed, err := commitStreamSegment(context.Background(), registry, ledger, start, segment, 0, true)
	require.NoError(t, err)
	require.False(t, committed, "the backfilled segment already owns this identity")
	state := ledger.Snapshot()
	require.Equal(t, session.TerminalNone, state.TerminalReason)
	require.Equal(t, []session.Segment{existing}, state.Committed)
}

func TestResumedStreamBackfillsCommittedSegmentsWithoutChangingCursors(t *testing.T) {
	ledger, err := session.New(session.Config{SessionID: "backfill-session", ResumeToken: "backfill-token", MaxBytes: 16})
	require.NoError(t, err)
	_, err = ledger.Receive(session.Chunk{Sequence: 0, StartSample: 0, EndSample: 1600, Audio: []byte{1, 2}})
	require.NoError(t, err)
	require.NoError(t, ledger.AcknowledgeProcessed(0)) // PCM is compacted, segment remains durable.
	_, err = ledger.Commit(session.Segment{ID: "stable-segment", Text: "recovered words", StartSample: 0, EndSample: 1600})
	require.NoError(t, err)
	before := ledger.Snapshot()

	stream := &captureStreamTransport{}
	delivered := make(map[string]struct{})
	_, err = replayCommittedSegments(stream, ledger, 3, delivered)
	require.NoError(t, err)
	require.Len(t, stream.events, 1)
	segment := stream.events[0].GetSegment()
	require.Equal(t, "stable-segment", segment.GetSegmentId())
	require.Equal(t, "recovered words", segment.GetText())
	require.Equal(t, uint64(3), segment.GetGeneration())
	require.Equal(t, int64(1600), segment.GetEndSample())
	after := ledger.Snapshot()
	require.Equal(t, before.ProcessedSequence, after.ProcessedSequence, "backfill must not roll back or advance the coverage cursor")
	require.Equal(t, before.ReceivedSequence, after.ReceivedSequence)
	require.Equal(t, before.Committed, after.Committed, "replay must not create duplicate durable commits")
	require.Empty(t, after.Replay, "acknowledged PCM remains compacted")

	_, err = ledger.Commit(session.Segment{ID: "late-segment", Text: "finished during handoff", StartSample: 1600, EndSample: 1700})
	require.NoError(t, err)
	_, err = replayCommittedSegments(stream, ledger, 3, delivered)
	require.NoError(t, err)
	require.Len(t, stream.events, 2, "a new backfill only sends segments not yet delivered on this transport")
	require.Equal(t, "late-segment", stream.events[1].GetSegment().GetSegmentId())
}

func TestStreamEmptyVoicedTailReportsIncompleteCoverage(t *testing.T) {
	prov := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{Batch: true})
	prov.TranscribeFn = func(_ context.Context, req sttchain.Request) (*sttchain.Result, error) {
		text := ""
		if len(req.Audio) >= 15000*32 {
			text = "Only part"
		}
		return &sttchain.Result{Text: text, ProviderID: "whisper-local", ModelID: "whisper-small", Tier: sttchain.TierLocal}, nil
	}
	chain := sttchain.NewChain(sttchain.Options{LocalEngines: map[string]sttchain.Provider{"whisper-local": prov}, EnableLocal: true})
	client := newBidiServiceClient(t, Deps{Chain: chain, Selector: sttpkg.NewSelector(newFakeBatchExecutor("unused")), Sessions: session.NewRegistry(0), StreamConfig: staticStreamConfig{raw: `{"strategy_preference":"vad"}`}})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	stream := client.TranscribeStream(ctx)
	start := startMsg("tail-test", "tail-token")
	start.GetStart().InputFormat = commonv1.AudioFormat_AUDIO_FORMAT_PCM_S16LE
	start.GetStart().Config = &sttv1.StreamConfig{EngineId: "whisper-local"}
	require.NoError(t, sendStream(t, stream, start))
	for i := range 16 {
		chunk := chunkMsg(uint64(i), testaudio.SineSamples(440, 1000))
		chunk.GetAudioChunk().StartSample = int64(i * 16000)
		chunk.GetAudioChunk().EndSample = int64((i + 1) * 16000)
		require.NoError(t, sendStream(t, stream, chunk))
	}
	require.NoError(t, sendStream(t, stream, &sttv1.TranscribeStreamRequest{Payload: &sttv1.TranscribeStreamRequest_End{End: &sttv1.StreamEnd{}}}))
	require.NoError(t, stream.CloseRequest())
	events, err := receiveEvents(t, stream)
	require.NoError(t, err)
	require.NotEmpty(t, events)
	done := events[len(events)-1].GetDone()
	require.Equal(t, "Only part", done.GetFinalText())
	require.Equal(t, "incomplete_coverage", done.GetTerminalReason())
}

type resumeFailedNativeTurn struct{ captureStreamTransport }

func (s *resumeFailedNativeTurn) Receive() (*sttv1.TranscribeStreamRequest, error) {
	return startMsg("failed-native", "token"), nil
}

func TestNativeFailedReconnectDeliversSavedFailureWithoutDecodingAgain(t *testing.T) {
	records := session.NewRegistry(0)
	l, _, err := records.Open("failed-native", "token")
	require.NoError(t, err)
	_, err = l.BindNativeRoute(session.NativeRoute{EngineID: "sherpa-streaming", ModelID: "fixture"})
	require.NoError(t, err)
	_, err = l.Receive(session.Chunk{Sequence: 0, EndSample: 1, Audio: []byte{1, 2}})
	require.NoError(t, err)
	l.Fail("pipeline_failed")
	before := l.Snapshot()
	chain := sttchain.NewChain(sttchain.Options{})
	h := NewConnectHandler(Deps{Chain: chain, Selector: sttpkg.NewSelector(chain), Sessions: records, Logger: mocks.NewFakeLogger(), Clock: schedule.System()})
	s := &resumeFailedNativeTurn{}
	require.NoError(t, h.transcribeStream(t.Context(), s))
	require.Len(t, s.events, 3)
	require.Equal(t, "accepted", s.events[0].GetSessionStatus().GetState())
	require.Equal(t, int64(-1), s.events[1].GetAcknowledgement().GetProcessedSequence())
	require.Equal(t, "pipeline_failed", s.events[2].GetDone().GetTerminalReason())
	require.Empty(t, s.events[2].GetDone().GetFinalText())
	require.Equal(t, before, l.Snapshot())
}
