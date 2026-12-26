package stt

import (
	"context"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	sttpkg "audio-tools/internal/stt"
	"audio-tools/internal/stt/chain"
	sttmocks "audio-tools/testsupport/stt/chain/mocks"
	"audio-tools/internal/stt/session"
	"audio-tools/internal/stt/streamidle"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/common"
	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
)

type replayTestTimer struct {
	mu       sync.Mutex
	now      time.Duration
	deadline time.Duration
	tick     chan time.Time
	reset    chan struct{}
	stopped  bool
}

func (t *replayTestTimer) C() <-chan time.Time { return t.tick }
func (t *replayTestTimer) Stop() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.stopped = true
}

func (t *replayTestTimer) Reset(d time.Duration) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.deadline = t.now + d
	select {
	case <-t.tick:
	default:
	}
	select {
	case t.reset <- struct{}{}:
	default:
	}
}

func (t *replayTestTimer) advance(d time.Duration) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.now += d
	if !t.stopped && t.now >= t.deadline {
		select {
		case t.tick <- time.Time{}:
		default:
		}
	}
}

func TestTranscribeStream_RetainedReplayHasItsOwnProgressWatchdog(t *testing.T) {
	const retained = 360
	for _, tc := range []struct {
		name         string
		stalled      bool
		clientStalls bool
	}{
		{name: "progress_over_input_deadline"},
		{name: "stalled_replay_keeps_ledger_resumable", stalled: true},
		{name: "resumed_stream_uses_fresh_client_deadline", clientStalls: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 7*time.Second)
			defer cancel()

			spool := t.TempDir()
			sessions, err := session.NewDiskRegistry(spool, 0)
			require.NoError(t, err)
			ledger, _, err := sessions.Open("long-replay", "replay-token")
			require.NoError(t, err)
			for seq := 0; seq < retained; seq++ {
				_, err := ledger.Receive(session.Chunk{
					Sequence: uint64(seq), StartSample: int64(seq * 800), EndSample: int64((seq + 1) * 800), Audio: make([]byte, 1600),
				})
				require.NoError(t, err)
			}
			bound := session.Segment{ID: "existing", Text: "already committed", EndSample: 800}
			_, err = ledger.Commit(bound)
			require.NoError(t, err)
			require.NoError(t, sessions.Persist(ledger))

			allowed := make(chan struct{}, retained+1)
			seen := make(chan sttchain.AudioChunk, retained+1)
			native := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{Stream: true, BackendAcknowledgements: true})
			native.StreamFn = func(runCtx context.Context, _ sttchain.StreamStart, chunks <-chan sttchain.AudioChunk) (<-chan sttchain.StreamEvent, error) {
				results := make(chan sttchain.StreamEvent, 2)
				go func() {
					defer close(results)
					var last sttchain.AudioChunk
					for chunk := range chunks {
						select {
						case <-runCtx.Done():
							return
						case <-allowed:
						}
						last = chunk
						seen <- chunk
					}
					if runCtx.Err() == nil {
						results <- sttchain.StreamEvent{Kind: sttchain.StreamEventAcknowledgement, Acknowledgement: &sttchain.AcknowledgementEvent{
							ReceivedSequence: int64(last.Sequence), ProcessedSequence: int64(last.Sequence),
							ReceivedEndSample: last.EndSample, ProcessedEndSample: last.EndSample,
						}}
						results <- sttchain.StreamEvent{Kind: sttchain.StreamEventDone, Done: &sttchain.DoneEvent{}}
					}
				}()
				return results, nil
			}

			timers := make(chan *replayTestTimer, 2)
			client := newBidiServiceClient(t, Deps{
				Chain:    sttchain.NewChain(sttchain.Options{EnableLocal: true, LocalEngines: map[string]sttchain.Provider{"test-native": native}}),
				Selector: sttpkg.NewSelector(newFakeBatchExecutor("unused")), Sessions: sessions,
				StreamConfig: staticStreamConfig{raw: `{"strategy_preference":"passthrough"}`},
				StreamIdleTimerFactory: func(d time.Duration) streamidle.Timer {
					timer := &replayTestTimer{deadline: d, tick: make(chan time.Time, 1), reset: make(chan struct{}, 1)}
					timers <- timer
					return timer
				},
			})
			stream := client.TranscribeStream(ctx)
			start := startMsg("long-replay", "replay-token")
			start.GetStart().Generation = 1
			start.GetStart().InputFormat = commonv1.AudioFormat_AUDIO_FORMAT_PCM_S16LE
			start.GetStart().InputSampleRateHz = 16000
			start.GetStart().Config = &sttv1.StreamConfig{EngineId: "test-native"}
			require.NoError(t, stream.Send(start))
			timer := waitReplayValue(t, ctx, timers)
			if tc.stalled {
				// Let any initial pipeline buffering finish. Virtual deadlines
				// outlast those bursts; no recognizer input is ever released.
				go func() {
					ticks := time.NewTicker(time.Millisecond)
					defer ticks.Stop()
					for {
						select {
						case <-ctx.Done():
							return
						case <-ticks.C:
							timer.advance(31 * time.Second)
						}
					}
				}()
				_, err := receiveEvents(t, stream)
				require.Equal(t, connect.CodeUnavailable, connect.CodeOf(err))
				require.ErrorContains(t, err, "retained audio replay stalled")
				reopened, err := session.NewDiskRegistry(spool, 0)
				require.NoError(t, err)
				restored, resumed, err := reopened.Open("long-replay", "replay-token")
				require.NoError(t, err)
				require.True(t, resumed)
				state := restored.Snapshot()
				require.Equal(t, session.TerminalNone, state.TerminalReason)
				require.Len(t, state.Replay, retained)
				require.Equal(t, retained*1600, state.RetainedBytes)
				require.Equal(t, []session.Segment{bound}, state.Committed)
				require.Equal(t, "backend_restart", webSocketAdmissionFailure(errStreamReplayStalled).GetError().GetCode())
				return
			}

			for i := 0; i < 3; i++ {
				timer.advance(20 * time.Second)
				select {
				case <-timer.reset:
				default:
				}
				for n := 0; n < 100; n++ {
					allowed <- struct{}{}
				}
				for n := 0; n < 100; n++ {
					chunk := waitReplayValue(t, ctx, seen)
					require.Equal(t, uint64(i*100+n), chunk.Sequence)
					require.Equal(t, int64(800*(i*100+n+1)), chunk.EndSample)
				}
				select {
				case <-timer.reset:
				case <-time.After(150 * time.Millisecond):
					// Advancing again reproduces the old absolute expiry when
					// the watchdog ignores already-observed replay progress.
					timer.advance(20 * time.Second)
					_, err := receiveEvents(t, stream)
					t.Fatalf("retained replay progress did not refresh the watchdog: %v", err)
				}
			}
			for n := 300; n <= retained; n++ {
				allowed <- struct{}{}
			}
			if tc.clientStalls {
				inputTimer := waitReplayValue(t, ctx, timers)
				require.NotSame(t, timer, inputTimer)
				inputTimer.advance(31 * time.Second)
				_, err := receiveEvents(t, stream)
				require.NoError(t, err)
				require.Equal(t, session.TerminalReason("input_idle_timeout"), ledger.MetadataSnapshot().TerminalReason)
				return
			}
			fresh := chunkMsg(retained, make([]byte, 1600))
			fresh.GetAudioChunk().StartSample = retained * 800
			fresh.GetAudioChunk().EndSample = (retained + 1) * 800
			end := &sttv1.TranscribeStreamRequest{Payload: &sttv1.TranscribeStreamRequest_End{End: &sttv1.StreamEnd{}}}
			require.NoError(t, sendStream(t, stream, fresh, end))
			require.NoError(t, stream.CloseRequest())
			events, err := receiveEvents(t, stream)
			require.NoError(t, err)
			require.NotEmpty(t, events)
			done := events[len(events)-1].GetDone()
			require.NotNil(t, done)
			require.Equal(t, "completed", done.GetTerminalReason())
			require.Equal(t, int64(retained), done.GetProcessedSequence())
			require.Equal(t, int64((retained+1)*800), done.GetProcessedEndSample())
			require.Equal(t, []session.Segment{bound}, ledger.CommittedSegments())
			require.Empty(t, ledger.Snapshot().Replay)
		})
	}
}

func waitReplayValue[T any](t *testing.T, ctx context.Context, ch <-chan T) T {
	t.Helper()
	select {
	case value := <-ch:
		return value
	case <-ctx.Done():
		t.Fatal(ctx.Err())
		var zero T
		return zero
	}
}
