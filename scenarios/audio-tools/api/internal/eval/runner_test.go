//go:build audio_lab

package eval

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"audio-tools/internal/ai/sttchain"
	"audio-tools/internal/ai/sttchain/mocks"
	"audio-tools/internal/audioformat"
	"audio-tools/internal/stt"
	"audio-tools/internal/stt/diarization"
	"audio-tools/internal/stt/segmenter/testaudio"
	"audio-tools/internal/stt/strategy"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
	evalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/eval"
	experimentv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/experiment"
)

func TestRunnerBuildCellSpecsUsesDeclaredEngineFactory(t *testing.T) {
	provider := mocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{Stream: true, Strategies: []sttchain.StrategyKind{sttchain.StrategyPassthrough}})
	runner := reportRunner{deps: RunnerDeps{NewProviderForEngine: func(engineID string) sttchain.Provider {
		if engineID == "kyutai" {
			return provider
		}
		return nil
	}}}

	specs, err := runner.buildCellSpecs([]*experimentv1.EvaluationCell{{EngineId: "kyutai", Strategy: "passthrough", Label: "kyutai native"}}, nil)
	require.NoError(t, err)
	require.Len(t, specs, 1)
	require.Equal(t, sttchain.StrategyPassthrough, specs[0].Kind)
	require.Equal(t, "fake", specs[0].ModelID)
	require.Equal(t, "kyutai native", specs[0].Label)
	_, err = runner.buildCellSpecs([]*experimentv1.EvaluationCell{{EngineId: "missing", Strategy: "passthrough"}}, nil)
	require.ErrorContains(t, err, "unavailable engine")
}

func TestRunnerBuildCellSpecsRejectsBatchForStreamingOnlyProvider(t *testing.T) {
	provider := mocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{
		Stream: true, Strategies: []sttchain.StrategyKind{sttchain.StrategyPassthrough},
	})
	runner := reportRunner{deps: RunnerDeps{NewProviderForEngine: func(string) sttchain.Provider { return provider }}}

	_, err := runner.buildCellSpecs([]*experimentv1.EvaluationCell{{EngineId: "sherpa-streaming", Strategy: "batch"}}, nil)
	require.ErrorContains(t, err, `engine "sherpa-streaming" does not support batch transcription`)

	_, err = runner.buildCellSpecs([]*experimentv1.EvaluationCell{{EngineId: "sherpa-streaming", Strategy: "vad_segment"}}, nil)
	require.ErrorContains(t, err, `engine "sherpa-streaming" does not support strategy "vad_segment"`)

	specs, err := runner.buildCellSpecs([]*experimentv1.EvaluationCell{{EngineId: "sherpa-streaming", Strategy: "passthrough"}}, nil)
	require.NoError(t, err)
	require.Len(t, specs, 1)
}

func TestRunnerBuildCellSpecsHonorsEmptyStrategyWhitelist(t *testing.T) {
	provider := mocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{Batch: true})
	runner := reportRunner{deps: RunnerDeps{NewProviderForEngine: func(string) sttchain.Provider { return provider }}}

	specs, err := runner.buildCellSpecs([]*experimentv1.EvaluationCell{{EngineId: "extensible-provider", Strategy: "vad_segment"}}, nil)
	require.NoError(t, err)
	require.Len(t, specs, 1)
}

func TestValidateProviderCellsRejectsUnsupportedBatch(t *testing.T) {
	provider := mocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{Stream: true, Strategies: []sttchain.StrategyKind{sttchain.StrategyPassthrough}})
	deps := RunnerDeps{NewProviderForEngine: func(string) sttchain.Provider { return provider }}
	err := ValidateProviderCells(deps, []*experimentv1.EvaluationCell{{EngineId: "sherpa-streaming", Strategy: "batch"}})
	require.ErrorContains(t, err, "does not support batch transcription")
}

func TestBatchSessionPropagatesProviderErrors(t *testing.T) {
	providerErr := errors.New("streaming-only provider")
	provider := mocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{Batch: true, Strategies: []sttchain.StrategyKind{sttchain.StrategyBuffered}})
	provider.Err = providerErr
	for _, tc := range []struct {
		name        string
		provider    *mocks.FakeProvider
		wantErrText string
	}{
		{name: "provider error", provider: provider, wantErrText: "batch transcription failed"},
		{name: "nil result", provider: mocks.NewFakeProviderBuilder(sttchain.TierLocal).WithTraits(sttchain.ProviderTraits{Batch: true, Strategies: []sttchain.StrategyKind{sttchain.StrategyBuffered}}).Build(), wantErrText: "batch transcription returned no result"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.name == "nil result" {
				tc.provider.TranscribeFn = func(context.Context, sttchain.Request) (*sttchain.Result, error) { return nil, nil }
			}
			session := batchSession(NewMeteredProvider(tc.provider, 32_000), "pcm_s16le")
			chunks := make(chan sttchain.AudioChunk)
			close(chunks)
			events := make(chan sttchain.StreamEvent, 2)

			err := session(context.Background(), chunks, events)
			require.ErrorContains(t, err, tc.wantErrText)
			_, ok := <-events
			require.False(t, ok, "events must close when the batch session fails")
			if tc.name == "provider error" {
				require.ErrorIs(t, err, providerErr)
			}
		})
	}
}

type recordingDiarizationClient struct {
	t     *testing.T
	calls int
	turns []diarization.Turn
}

func (c *recordingDiarizationClient) Diarize(_ context.Context, audio io.Reader, filename string) ([]diarization.Turn, error) {
	c.calls++
	require.Equal(c.t, "reference.wav", filename)
	wav, err := io.ReadAll(audio)
	require.NoError(c.t, err)
	require.Equal(c.t, "RIFF", string(wav[:4]))
	return c.turns, nil
}

func TestRunnerPreparesDiarizationForReviewedSpeakerReference(t *testing.T) {
	client := &recordingDiarizationClient{t: t, turns: []diarization.Turn{{Start: 0, End: .5, Speaker: 1}}}
	runner := reportRunner{deps: RunnerDeps{Diarization: client}}
	clip := Clip{
		ID: "speaker-reference", PCM: make([]byte, 32000), SampleRate: audioformat.CanonicalSampleRate, Format: "pcm_s16le",
		Reference: "hello", TimedReference: []TimedWord{{Word: "hello", Start: 0, End: .5, SpeakerID: "alice"}},
		TimingProvenance:       &TimingReferenceProvenance{Status: "human_reviewed", SourceReference: "clip:sha256:test", Reviewer: "reviewer", ReviewMethod: "listen", ReviewedAt: "2026-11-20T22:00:00Z"},
		AttributionReviewValid: true,
	}
	got := runner.prepareDiarization(context.Background(), []Clip{clip})[0]
	require.Equal(t, 1, client.calls)
	require.True(t, got.DiarizationAttempted)
	require.Equal(t, []DiarizationTurn{{SpeakerID: "speaker_1", Start: 0, End: .5}}, got.DiarizationTurns)
	require.Empty(t, got.DiarizationSkipReason)
}

func TestRunReportForCellsValidatesAllCellsBeforeDiarization(t *testing.T) {
	client := &recordingDiarizationClient{t: t}
	clip := Clip{
		ID: "speaker-reference", PCM: make([]byte, 32000), SampleRate: audioformat.CanonicalSampleRate, Format: "pcm_s16le",
		Reference: "hello", TimedReference: []TimedWord{{Word: "hello", Start: 0, End: .5, SpeakerID: "alice"}},
		TimingProvenance: &TimingReferenceProvenance{Status: "human_reviewed", SourceReference: "clip:sha256:test", Reviewer: "reviewer", ReviewMethod: "listen", ReviewedAt: "2026-11-20T22:00:00Z"},
	}
	_, err := RunReportForCells(context.Background(), RunnerDeps{Diarization: client}, []Clip{clip}, []*experimentv1.EvaluationCell{{Strategy: "unknown"}}, 200, DefaultEvalOptions())
	require.Error(t, err)
	require.Zero(t, client.calls, "invalid cells must fail before running the diarizer")
}

func TestEvaluationCellStrategySupportsProviderNeutralStrategies(t *testing.T) {
	for _, strategy := range []string{"batch", "buffered_fallback", "vad_segment", "overlap_agree", "passthrough"} {
		_, _, _, ok := evaluationCellStrategy(strategy)
		require.Truef(t, ok, "strategy %q must remain executable", strategy)
	}
	_, _, _, ok := evaluationCellStrategy("unknown")
	require.False(t, ok)
}

func TestRunnerLegacyOverlapUsesResolvedEvaluationEngine(t *testing.T) {
	provider := mocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{
		Batch:      true,
		Strategies: []sttchain.StrategyKind{sttchain.StrategyOverlapAgree},
	})
	provider.TranscribeFn = func(context.Context, sttchain.Request) (*sttchain.Result, error) {
		return &sttchain.Result{Text: "hello", Tier: sttchain.TierLocal, Latency: time.Millisecond}, nil
	}
	runner := reportRunner{deps: RunnerDeps{
		NewProvider: func() sttchain.Provider { return provider },
	}}

	specs, err := runner.buildSpecs([]*evalv1.EvalStrategy{{Kind: "overlap_agree"}}, nil)
	require.NoError(t, err)
	require.Len(t, specs, 1)

	clip := Clip{
		ID:         "legacy-overlap",
		PCM:        append(testaudio.VoicedSamples(1000, 1000), testaudio.SilenceSamples(1200)...),
		SampleRate: testaudio.SampleRateHz,
		Reference:  "hello",
	}
	session, meter := specs[0].BuildSession(clip)
	require.NotNil(t, session)
	Replay(context.Background(), clip, ReplayOptions{Mode: ModeDeterministic, ChunkMs: 100}, session)

	// A legacy --strategies request has no explicit engine id. The harness
	// must still bind its resolved evaluation engine to the LocalEngines map;
	// otherwise Segmenter selects BufferedFallback and makes exactly one
	// terminal batch call instead of exercising OverlapAgree.
	require.GreaterOrEqual(t, meter.Snapshot().Calls, 2)
}

func TestRunnerLegacyStrategiesCarryProviderIdentity(t *testing.T) {
	provider := mocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{Batch: true})
	runner := reportRunner{deps: RunnerDeps{
		NewProvider: func() sttchain.Provider { return provider },
	}}

	specs, err := runner.buildSpecs([]*evalv1.EvalStrategy{{Kind: "vad_segment"}}, nil)
	require.NoError(t, err)
	require.Len(t, specs, 1)
	require.Equal(t, "whisper-local", specs[0].EngineID)
	require.Equal(t, "fake", specs[0].ModelID)
}

func TestRunnerBuildSpecsExpandsNeuralVADGridWithoutChangingBatchRows(t *testing.T) {
	provider := mocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{Batch: true})
	runner := reportRunner{deps: RunnerDeps{NewProvider: func() sttchain.Provider { return provider }}}
	specs, err := runner.buildSpecs([]*evalv1.EvalStrategy{{Kind: "batch"}, {Kind: "vad_segment"}}, []float64{0.25, 0.7})
	require.NoError(t, err)
	require.Len(t, specs, 3)
	require.Equal(t, "batch", specs[0].Label)
	require.Equal(t, "vad_segment [neural VAD threshold 0.25]", specs[1].Label)
	require.Equal(t, "vad_segment [neural VAD threshold 0.7]", specs[2].Label)
	variants := thresholdVariants("vad_segment", []float64{0, 1})
	require.Equal(t, []probabilityThresholdVariant{{value: 0, set: true}, {value: 1, set: true}}, variants)
	require.Equal(t, []probabilityThresholdVariant{{value: strategy.DefaultSpeechActivityThreshold, isDefault: true}}, thresholdVariants("vad_segment", nil), "empty grid must preserve the explicit product-default report identity")
}

func TestDenoiseIsRecipeScopedAndRejectsBufferedExecution(t *testing.T) {
	deps := RunnerDeps{Defaults: stt.Defaults()}
	deps.Defaults.DenoiseEnabled = true
	runner := reportRunner{deps: deps}
	require.True(t, runner.streamConfigForEngine("vad", "whisper-local").DenoiseEnabled)

	_, err := RunReportForClipsWithOptions(context.Background(), RunnerDeps{
		NewProvider: func() sttchain.Provider { return mocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{}) },
	}, []Clip{{ID: "fixture", PCM: []byte{0, 0}, SampleRate: 16000, Reference: "hello"}}, []*evalv1.EvalStrategy{{Kind: "batch"}}, 0, 100, EvalOptions{QualityPass: true, DenoiseEnabled: true})
	require.ErrorContains(t, err, "does not run the FFT ingress denoiser")
}

func TestEvaluatorUsesConfiguredNeuralVADEndpointAndFallsBackWhenUnset(t *testing.T) {
	for _, tc := range []struct {
		name       string
		configured bool
	}{
		{name: "configured endpoint", configured: true},
		{name: "unset endpoint uses energy fallback"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var connections atomic.Int32
			var scoredFrames atomic.Int32
			server := newSpeechActivityEvalServer(t, &connections, &scoredFrames)
			defer server.Close()

			endpoint := ""
			if tc.configured {
				endpoint = server.URL
			}
			provider := mocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{Batch: true, Strategies: []sttchain.StrategyKind{sttchain.StrategyVADSegment}})
			deps := RunnerDeps{NewProvider: func() sttchain.Provider { return provider }, SpeechActivityURL: endpoint}
			clip := Clip{ID: "neural-vad-route", PCM: make([]byte, 16000*2), SampleRate: 16000, Format: "pcm_s16le"}
			_, err := RunReportForClipsWithOptions(context.Background(), deps, []Clip{clip}, []*evalv1.EvalStrategy{{Kind: "vad_segment"}}, 0, 100, EvalOptions{QualityPass: true})
			require.NoError(t, err)
			if tc.configured {
				require.EqualValues(t, 1, connections.Load(), "experiment runner must inject its configured endpoint into the selector")
				require.Greater(t, scoredFrames.Load(), int32(0), "configured endpoint must score incoming PCM frames")
			} else {
				require.Zero(t, connections.Load(), "unset endpoint must preserve the energy-only route")
			}
		})
	}
}

func newSpeechActivityEvalServer(t *testing.T, connections, scoredFrames *atomic.Int32) *httptest.Server {
	t.Helper()
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		var start struct {
			Type string `json:"type"`
		}
		if err := conn.ReadJSON(&start); err != nil || start.Type != "start" {
			return
		}
		connections.Add(1)
		if err := conn.WriteJSON(map[string]any{
			"type": "ready", "protocol_version": 1, "sample_rate": 16000,
			"format": "pcm_s16le", "session_id": "eval-test", "frame_samples": 512,
			"frame_ms": 32, "max_frames_per_message": 8,
		}); err != nil {
			return
		}
		var cursor int64
		for {
			kind, data, err := conn.ReadMessage()
			if err != nil {
				return
			}
			if kind == websocket.TextMessage {
				var message struct {
					Type string `json:"type"`
				}
				if json.Unmarshal(data, &message) != nil {
					return
				}
				switch message.Type {
				case "close":
					_ = conn.WriteJSON(map[string]any{"type": "closed", "discarded_samples": 0})
					return
				case "reset":
					cursor = 0
					if conn.WriteJSON(map[string]any{"type": "reset", "sample_cursor": cursor}) != nil {
						return
					}
				default:
					return
				}
				continue
			}
			if kind != websocket.BinaryMessage || len(data) < 4 || (len(data)-4)%(512*2) != 0 {
				return
			}
			sequence := binary.BigEndian.Uint32(data[:4])
			frames := (len(data) - 4) / (512 * 2)
			scores := make([]map[string]any, frames)
			for i := 0; i < frames; i++ {
				start := cursor + int64(i*512)
				scores[i] = map[string]any{"start_sample": start, "end_sample": start + 512, "probability": 0.1}
			}
			acceptedStart, acceptedEnd := cursor, cursor+int64(frames*512)
			if err := conn.WriteJSON(map[string]any{
				"type": "scores", "sequence": sequence,
				"accepted_start_sample": acceptedStart, "accepted_end_sample": acceptedEnd,
				"scores": scores,
			}); err != nil {
				return
			}
			cursor = acceptedEnd
			scoredFrames.Add(int32(frames))
		}
	}))
}
