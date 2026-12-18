//go:build audio_lab

package eval

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"audio-tools/internal/ai/sttchain"
	"audio-tools/internal/ai/sttchain/mocks"
	inteval "audio-tools/internal/eval"
	trustfloor "audio-tools/internal/qualification"

	"github.com/stretchr/testify/require"
	evalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/eval"
	experimentv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/experiment"
	"google.golang.org/protobuf/encoding/protojson"
)

func TestRunReportForCells_ExecutesNativeProviderThroughSegmenter(t *testing.T) {
	provider := mocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{Stream: true, Strategies: []sttchain.StrategyKind{sttchain.StrategyPassthrough}})
	provider.StreamFn = func(_ context.Context, _ sttchain.StreamStart, chunks <-chan sttchain.AudioChunk) (<-chan sttchain.StreamEvent, error) {
		events := make(chan sttchain.StreamEvent, 2)
		go func() {
			for range chunks {
			}
			events <- sttchain.StreamEvent{Kind: sttchain.StreamEventSegment, Segment: &sttchain.SegmentEvent{Text: "native cell"}}
			events <- sttchain.StreamEvent{Kind: sttchain.StreamEventDone, Done: &sttchain.DoneEvent{FinalText: "native cell"}}
			close(events)
		}()
		return events, nil
	}
	report, err := RunReportForCells(context.Background(), Deps{NewProviderForEngine: func(engineID string) sttchain.Provider {
		if engineID == "kyutai" {
			return provider
		}
		return nil
	}}, []inteval.Clip{{ID: "clip", PCM: []byte{0, 0, 0, 0}, SampleRate: 16_000, Format: "pcm_s16le", Reference: "native cell"}}, []*experimentv1.EvaluationCell{{EngineId: "kyutai", Strategy: "passthrough", Label: "kyutai native", ReplayLane: experimentv1.ReplayLane_REPLAY_LANE_DETERMINISTIC, RepeatCount: 1}}, 100, inteval.EvalOptions{})
	require.NoError(t, err)
	require.Len(t, report.PerStrategy, 1)
	require.Equal(t, "kyutai native", report.PerStrategy[0].Label)
	require.Equal(t, 0.0, report.PerStrategy[0].WER)
	require.Equal(t, "kyutai", report.PerStrategy[0].EngineID)
	require.Equal(t, "deterministic", report.PerStrategy[0].ReplayLane)
}

func TestRunReportForClips_ExecutesTheBatchStrategy(t *testing.T) {
	provider := mocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{})
	provider.Result = &sttchain.Result{Text: "expected", Tier: sttchain.TierLocal}
	report, err := RunReportForClips(context.Background(), Deps{
		NewProvider: func() sttchain.Provider { return provider },
	}, []inteval.Clip{{ID: "clip", PCM: []byte{0, 0, 0, 0}, SampleRate: 16_000, Format: "pcm_s16le", Reference: "expected"}}, []*evalv1.EvalStrategy{{Kind: "batch"}}, 0, 100)
	require.NoError(t, err)
	require.Len(t, report.PerStrategy, 1)
	require.Equal(t, 0.0, report.PerStrategy[0].WER)
	require.Equal(t, 1, provider.Calls)
}

func TestRunReportForCells_HonorsRealtimeLaneAndRepeatCount(t *testing.T) {
	provider := mocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{Stream: true, Strategies: []sttchain.StrategyKind{sttchain.StrategyPassthrough}})
	var calls atomic.Int32
	provider.StreamFn = func(_ context.Context, _ sttchain.StreamStart, chunks <-chan sttchain.AudioChunk) (<-chan sttchain.StreamEvent, error) {
		calls.Add(1)
		events := make(chan sttchain.StreamEvent, 1)
		go func() {
			for range chunks {
			}
			events <- sttchain.StreamEvent{Kind: sttchain.StreamEventDone, Done: &sttchain.DoneEvent{FinalText: "realtime cell"}}
			close(events)
		}()
		return events, nil
	}
	report, err := RunReportForCells(context.Background(), Deps{NewProviderForEngine: func(engineID string) sttchain.Provider {
		if engineID == "kyutai" {
			return provider
		}
		return nil
	}}, []inteval.Clip{{ID: "clip", PCM: make([]byte, 320), SampleRate: 16_000, Format: "pcm_s16le", Reference: "realtime cell"}}, []*experimentv1.EvaluationCell{{
		EngineId: "kyutai", Strategy: "passthrough", ReplayLane: experimentv1.ReplayLane_REPLAY_LANE_REALTIME, RepeatCount: 2,
	}}, 10, inteval.EvalOptions{Sleep: func(time.Duration) {}})
	require.NoError(t, err)
	require.True(t, report.LatencyMeasured)
	require.Len(t, report.PerStrategy, 1)
	require.Len(t, report.PerStrategy[0].PerClip[0].LatencySamplesMs, 2)
	require.Equal(t, "realtime", report.PerStrategy[0].ReplayLane)
	// Realtime cells intentionally retain one deterministic quality pass plus
	// the requested paced latency repeats. The report keeps those measurements
	// separate while the provider call count proves both lanes executed.
	require.EqualValues(t, 3, calls.Load(), "a realtime cell must retain its deterministic quality pass and paced repeats")
}

func TestRunReportForCells_RejectsUnearnedEvidenceLanes(t *testing.T) {
	cases := []*experimentv1.EvaluationCell{
		{EngineId: "kyutai", Strategy: "passthrough", ReplayLane: experimentv1.ReplayLane_REPLAY_LANE_PRODUCT_PATH, RepeatCount: 1},
		{EngineId: "kyutai", Strategy: "passthrough", ReplayLane: experimentv1.ReplayLane_REPLAY_LANE_DETERMINISTIC, FaultProfile: "provider_busy", RepeatCount: 1},
		{EngineId: "kyutai", Strategy: "passthrough", ReplayLane: experimentv1.ReplayLane_REPLAY_LANE_DETERMINISTIC, PolicyProfile: "speaker-filter", RepeatCount: 1},
	}
	for _, cell := range cases {
		_, err := RunReportForCells(context.Background(), Deps{}, []inteval.Clip{{ID: "clip", PCM: []byte{0, 0}, SampleRate: 16_000}}, []*experimentv1.EvaluationCell{cell}, 100, inteval.EvalOptions{})
		require.Error(t, err)
		require.ErrorContains(t, err, "harness")
	}
}

func TestRunReportForCells_GivesRepeatedDeterministicCellsDistinctStableIDs(t *testing.T) {
	provider := mocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{Stream: true, Strategies: []sttchain.StrategyKind{sttchain.StrategyPassthrough}})
	provider.StreamFn = func(_ context.Context, _ sttchain.StreamStart, chunks <-chan sttchain.AudioChunk) (<-chan sttchain.StreamEvent, error) {
		events := make(chan sttchain.StreamEvent, 1)
		go func() {
			for range chunks {
			}
			events <- sttchain.StreamEvent{Kind: sttchain.StreamEventDone, Done: &sttchain.DoneEvent{FinalText: "repeat"}}
			close(events)
		}()
		return events, nil
	}
	report, err := RunReportForCells(context.Background(), Deps{NewProviderForEngine: func(string) sttchain.Provider { return provider }}, []inteval.Clip{{ID: "clip", PCM: []byte{0, 0}, SampleRate: 16_000, Reference: "repeat"}}, []*experimentv1.EvaluationCell{{
		EngineId: "kyutai", Strategy: "passthrough", ReplayLane: experimentv1.ReplayLane_REPLAY_LANE_DETERMINISTIC, RepeatCount: 2,
	}}, 100, inteval.EvalOptions{})
	require.NoError(t, err)
	require.Len(t, report.PerStrategy, 2)
	require.NotEqual(t, report.PerStrategy[0].Strategy, report.PerStrategy[1].Strategy)
	require.Equal(t, sttchain.StrategyPassthrough, report.PerStrategy[0].BaseStrategy)
	require.Equal(t, sttchain.StrategyPassthrough, report.PerStrategy[1].BaseStrategy)
}

func TestRunReportForCellsIncompleteRepeatBlocksTheCellOnly(t *testing.T) {
	const private = "private decoder failure"
	var calls atomic.Int32
	provider := func(engine string) sttchain.Provider {
		stub := mocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{
			Stream: true, Strategies: []sttchain.StrategyKind{sttchain.StrategyPassthrough},
		})
		stub.StreamFn = func(_ context.Context, _ sttchain.StreamStart, chunks <-chan sttchain.AudioChunk) (<-chan sttchain.StreamEvent, error) {
			if engine == "kyutai" && calls.Add(1) == 2 {
				return nil, errors.New(private)
			}
			events := make(chan sttchain.StreamEvent, 1)
			go func() {
				defer close(events)
				for range chunks {
				}
				events <- sttchain.StreamEvent{Kind: sttchain.StreamEventDone, Done: &sttchain.DoneEvent{FinalText: "repeat"}}
			}()
			return events, nil
		}
		return stub
	}
	report, err := RunReportForCells(context.Background(), Deps{NewProviderForEngine: provider},
		[]inteval.Clip{{ID: "clip", PCM: []byte{0, 0}, SampleRate: 16_000, Reference: "repeat"}},
		[]*experimentv1.EvaluationCell{
			{EngineId: "kyutai", Strategy: "passthrough", ReplayLane: experimentv1.ReplayLane_REPLAY_LANE_DETERMINISTIC, RepeatCount: 2},
			{EngineId: "other", Strategy: "passthrough", ReplayLane: experimentv1.ReplayLane_REPLAY_LANE_DETERMINISTIC, RepeatCount: 1},
		}, 100, inteval.EvalOptions{})
	require.NoError(t, err)
	require.EqualValues(t, 2, calls.Load())
	require.Len(t, report.PerStrategy, 3)
	sibling, failed, control := report.PerStrategy[0], report.PerStrategy[1], report.PerStrategy[2]
	require.Nil(t, sibling.PerClip[0].Err)
	require.NotEqual(t, sibling.Strategy, failed.Strategy)
	require.Contains(t, sibling.IncompleteReason(), "Completed 1/2 deterministic repeats")
	require.Contains(t, failed.IncompleteReason(), "Completed 0/1 quality passes")
	require.Empty(t, control.IncompleteReason())
	require.Equal(t, string(control.Strategy), report.Summary.WinnerStrategy)
	require.Len(t, report.PromotionVerdicts, 2)
	for _, verdict := range report.PromotionVerdicts {
		require.Equal(t, "passthrough", verdict.Strategy)
		if verdict.EngineID == "kyutai" {
			require.Contains(t, verdict.Reasons, sibling.IncompleteReason())
			require.Contains(t, verdict.Reasons, failed.IncompleteReason())
			require.Contains(t, verdict.Reasons, "missing WER evidence")
		} else {
			require.NotContains(t, verdict.Reasons, "missing WER evidence")
		}
	}
	projected := MetricsOnlyReportToProto(report)
	require.NotContains(t, projected.String(), private)
	for i, row := range projected.GetPerStrategy()[:2] {
		require.Equal(t, trustfloor.ReplayIncompleteVerdict, row.GetVerdict())
		require.Len(t, row.GetWarnings(), 1)
		require.Equal(t, trustfloor.ReplayIncompleteWarningCode, row.GetWarnings()[0].GetCode())
		require.Equal(t, report.PerStrategy[i].IncompleteReason(), row.GetWarnings()[0].GetMessage())
		require.Empty(t, row.GetPerClip()[0].GetError())
	}
	require.Empty(t, projected.GetPerStrategy()[2].GetWarnings())
}

func TestPromotionVerdicts_CreditsDurationButBlocksMissingQualificationCategories(t *testing.T) {
	verdicts := promotionVerdicts(inteval.EvalReport{QualityMeasured: true, PerStrategy: []inteval.StrategyReport{{
		EngineID:   "kyutai",
		Strategy:   sttchain.StrategyPassthrough,
		ReplayLane: "realtime",
		WER:        0.01,
		PerClip: []inteval.ClipResult{{
			AudioDurationMs: 60 * 60 * 1000,
		}},
	}}})
	require.Len(t, verdicts, 1)
	require.Equal(t, "kyutai", verdicts[0].EngineID)
	require.False(t, verdicts[0].Stable)
	require.NotContains(t, verdicts[0].Reasons, "missing duration profile: 60_minutes")
	require.Contains(t, verdicts[0].Reasons, "missing fault profile: provider_busy")
	require.Contains(t, verdicts[0].Reasons, "browser product-path evidence is missing")
	require.Contains(t, verdicts[0].Reasons, "automated operating-system device evidence is missing")
}

func TestPromotionVerdicts_RejectsObservedSafetyFailure(t *testing.T) {
	verdicts := promotionVerdicts(inteval.EvalReport{QualityMeasured: true, PerStrategy: []inteval.StrategyReport{{
		EngineID:   "whisper-local",
		Strategy:   sttchain.StrategyPassthrough,
		ReplayLane: "realtime",
		WER:        0.01,
		Safety:     inteval.SafetyGateReport{Passed: false},
		PerClip: []inteval.ClipResult{{
			AudioDurationMs: 60 * 60 * 1000,
		}},
	}}})
	require.Len(t, verdicts, 1)
	require.Contains(t, verdicts[0].Reasons, "dropped-span rate exceeds trust threshold")
}

func TestPromotionVerdicts_DoesNotCreditDeterministicDurationAsRealtimeEvidence(t *testing.T) {
	verdicts := promotionVerdicts(inteval.EvalReport{QualityMeasured: true, PerStrategy: []inteval.StrategyReport{{
		EngineID:   "kyutai",
		Strategy:   sttchain.StrategyPassthrough,
		ReplayLane: "deterministic",
		WER:        0.01,
		PerClip: []inteval.ClipResult{{
			AudioDurationMs: 60 * 60 * 1000,
		}},
	}}})
	require.Len(t, verdicts, 1)
	require.Contains(t, verdicts[0].Reasons, "missing duration profile: 60_minutes")
}

func TestReportToProto_MapsScalingAnalysis(t *testing.T) {
	report := inteval.EvalReport{
		QualityMeasured:   true,
		PromotionVerdicts: []inteval.PromotionVerdict{{EngineID: "kyutai", Stable: false, Reasons: []string{"automated operating-system device evidence is missing"}}},
		PerStrategy: []inteval.StrategyReport{{
			Label:      "batch",
			EngineID:   "kyutai",
			ReplayLane: "realtime",
			Scaling: inteval.ScalingAnalysis{
				LatencyClassification: "linear",
				ComputeClassification: "superlinear",
				Confidence:            "medium",
				Reasons:               []string{"duration sweep has enough points"},
				Warnings: []inteval.ReportWarning{{
					Code:     "superlinear_compute_growth",
					Severity: "warning",
					Message:  "Compute grows faster than duration.",
				}},
				LatencyFit: inteval.ScalingModelFit{
					Metric:         "finalization_latency_p95_ms",
					Unit:           "ms",
					Model:          "linear",
					SlopePerSecond: 12,
					Intercept:      40,
					RSquared:       0.91,
					SampleCount:    3,
					Exponent:       1.05,
					ExponentR2:     0.89,
					Reason:         "linear fit was strongest",
				},
				MetricFits: []inteval.ScalingModelFit{{
					Metric:      "wer",
					Unit:        "rate",
					Model:       "linear",
					RSquared:    0.82,
					SampleCount: 3,
					Exponent:    1.1,
					ExponentR2:  0.8,
				}},
				Points: []inteval.ScalingPoint{{
					ClipID:                         "long-form-60s",
					RealizedDurationMs:             60_000,
					WER:                            0.02,
					FinalizationLatencyP95Ms:       500,
					FinalizationLatencySampleCount: 2,
					WhisperCalls:                   6,
					WhisperAudioSeconds:            90,
					ProviderLatencyMs:              1_200,
					RTF:                            0.02,
				}},
			},
		}},
	}

	got := ReportToProto(report)
	require.Len(t, got.GetPerStrategy(), 1)
	require.Len(t, got.GetPromotionVerdicts(), 1)
	require.Equal(t, "kyutai", got.GetPromotionVerdicts()[0].GetEngineId())
	require.False(t, got.GetPromotionVerdicts()[0].GetStable())
	require.Equal(t, "kyutai", got.GetPerStrategy()[0].GetEngineId())
	require.Equal(t, "realtime", got.GetPerStrategy()[0].GetReplayLane())
	scaling := got.GetPerStrategy()[0].GetScaling()
	require.NotNil(t, scaling)
	require.Equal(t, "linear", scaling.GetLatencyClassification())
	require.Equal(t, "superlinear", scaling.GetComputeClassification())
	require.Equal(t, "medium", scaling.GetConfidence())
	require.Equal(t, "duration sweep has enough points", scaling.GetReasons()[0])
	require.Equal(t, "superlinear_compute_growth", scaling.GetWarnings()[0].GetCode())
	require.Equal(t, "finalization_latency_p95_ms", scaling.GetLatencyFit().GetMetric())
	require.InDelta(t, 12, scaling.GetLatencyFit().GetSlopePerSecond(), 1e-9)
	require.Equal(t, "ms", scaling.GetLatencyFit().GetUnit())
	require.InDelta(t, 1.05, scaling.GetLatencyFit().GetExponent(), 1e-9)
	require.InDelta(t, 0.89, scaling.GetLatencyFit().GetExponentRSquared(), 1e-9)
	require.Len(t, scaling.GetMetricFits(), 1)
	require.Equal(t, "wer", scaling.GetMetricFits()[0].GetMetric())
	require.Len(t, scaling.GetPoints(), 1)
	point := scaling.GetPoints()[0]
	require.Equal(t, "long-form-60s", point.GetClipId())
	require.EqualValues(t, 60_000, point.GetRealizedDurationMs())
	require.InDelta(t, 1_200, point.GetProviderLatencyMs(), 1e-9)
}

func TestReportToProto_MapsClipEvidenceAndSafetyTimeline(t *testing.T) {
	report := inteval.EvalReport{PerStrategy: []inteval.StrategyReport{{
		Strategy: "overlap_agree", Label: "Overlap", EngineID: "kyutai", ModelID: "stream", PolicyProfile: "speaker-filter", ReplayLane: "realtime", FaultProfile: "busy",
		EditCounts: inteval.EditCounts{Substitutions: 1, Insertions: 2, Deletions: 3}, RefWords: 8, WhisperCalls: 4, WhisperAudioSeconds: 3.5, RTF: 0.4,
		Safety:           inteval.SafetyGateReport{Passed: false, RetractionFree: false, DroppedSpanFree: false, MaxDroppedSpanWords: 3, DroppedSpanThresholdWords: 2, Reasons: []string{"dropped"}, RetractionEvents: []inteval.RetractionEvent{{PreviousText: "a", CurrentText: "b", AtMs: 10}}},
		StageAttribution: inteval.StageAttribution{IngressLostWords: 1, StrategyLostWords: 2, EgressLostWords: 3, EgressRejectEvents: 4, Notes: []string{"trace"}},
		LengthCurves:     []inteval.LengthBucketCurve{{Bucket: "short", MinDurationMs: 1, MaxDurationMs: 2, ClipCount: 1, WER: 0.5, FinalizationLatencyP95Ms: 7, MeanTimeToFirstCommitMs: 3, MaxDroppedSpanWords: 2}},
		PerClip: []inteval.ClipResult{{
			ClipID: "clip", Reference: "reference", Hypothesis: "hypothesis", WER: inteval.WERResult{EditCounts: inteval.EditCounts{Substitutions: 1, Insertions: 1}, RefWords: 2, HypWords: 2},
			NormalizedReference: "ref", NormalizedHypothesis: "hyp", EditOperations: []inteval.EditOperation{{Kind: "substitution", ReferenceToken: "ref", HypothesisToken: "hyp", ReferenceIndex: 1, HypothesisIndex: 2}},
			CommitTimeline: []inteval.CommitState{{Text: "partial", AtMs: 2, AudioEndMs: 3}}, LatencySamplesMs: []float64{5, 9}, Err: errors.New("provider timeout"),
			Safety: inteval.SafetyGateReport{Passed: true}, AudioDurationMs: 20, TimeToFirstCommitMs: 4, CommitCount: 1,
		}},
	}}}

	got := ReportToProto(report).GetPerStrategy()[0]
	require.Equal(t, "provider timeout", got.GetPerClip()[0].GetError())
	require.Equal(t, "substitution", got.GetPerClip()[0].GetEditOperations()[0].GetKind())
	require.Equal(t, "partial", got.GetPerClip()[0].GetCommitTimeline()[0].GetText())
	require.Equal(t, int32(3), got.GetSafety().GetMaxDroppedSpanWords())
	require.Equal(t, int32(1), got.GetStageAttribution().GetIngressLostWords())
	require.Len(t, got.GetLengthCurves(), 1)
}

func TestReportToProto_PersistsTimestampDriftAndUnavailableReason(t *testing.T) {
	report := inteval.EvalReport{PerStrategy: []inteval.StrategyReport{{PerClip: []inteval.ClipResult{
		{
			ClipID: "reviewed", TimestampDrift: &inteval.TimestampDriftResult{
				ReferenceWords: 10000, MatchedWords: 9800, Coverage: .98,
				StartAbsP50Ms: 42, StartAbsP95Ms: 181, EndAbsP50Ms: 51, EndAbsP95Ms: 207,
				StartBiasMs: 17, EndBiasMs: -23, MaxStartAbsMs: 340, MaxEndAbsMs: 410,
				DriftRateObserved: true, StartDriftMsPerHour: 75, EndDriftMsPerHour: -40,
			},
			TimestampReference: &inteval.TimingReferenceProvenance{
				Status: "human_reviewed", SourceReference: "ami-longform-v1", Reviewer: "reviewer-1",
				ReviewMethod: "full-audio-boundary-check", ReviewedAt: "2026-11-22T15:00:00Z",
			},
		},
		{ClipID: "unreviewed", TimestampDriftSkipReason: "timed_reference_not_human_reviewed", TimestampReference: &inteval.TimingReferenceProvenance{Status: "aligner_only", SourceReference: "ami-draft-v1"}},
	}}}}

	encoded, err := protojson.Marshal(ReportToProto(report))
	require.NoError(t, err)
	var persisted evalv1.EvalReport
	require.NoError(t, protojson.Unmarshal(encoded, &persisted))
	clips := persisted.GetPerStrategy()[0].GetPerClip()
	require.Len(t, clips, 2)
	got := clips[0]
	require.Equal(t, int32(10000), got.GetTimestampDrift().GetReferenceWords())
	require.Equal(t, int32(9800), got.GetTimestampDrift().GetMatchedWords())
	require.InDelta(t, 75, got.GetTimestampDrift().GetStartDriftMsPerHour(), 1e-9)
	require.Equal(t, "human_reviewed", got.GetTimestampReference().GetStatus())
	require.Equal(t, "ami-longform-v1", got.GetTimestampReference().GetSourceReference())
	require.Nil(t, clips[1].GetTimestampDrift(), "unreviewed references must not serialize a numeric score")
	require.Equal(t, "timed_reference_not_human_reviewed", clips[1].GetTimestampDriftSkipReason())
	require.Equal(t, "aligner_only", clips[1].GetTimestampReference().GetStatus())
}

func TestReportToProtoSurfacesWordDiarizationMetricAndPolicy(t *testing.T) {
	report := inteval.EvalReport{
		NormalizationPolicy: inteval.NormalizationPolicy{WordDiarizationPolicy: "WDER policy"},
		PerStrategy: []inteval.StrategyReport{{
			WordDiarizationMeasured: true, WordDiarizationErrorRate: .5, DiarizationReferenceWords: 2, DiarizationErrors: 1,
			PerClip: []inteval.ClipResult{{ClipID: "clip", WordDiarization: &inteval.WordDiarizationScore{ReferenceWords: 2, MatchedWords: 1, Errors: 1, ErrorRate: .5, Coverage: .5}}},
		}},
	}

	full := ReportToProto(report)
	require.Equal(t, "WDER policy", full.GetNormalizationPolicy().GetWordDiarizationPolicy())
	row := full.GetPerStrategy()[0]
	require.True(t, row.GetWordDiarizationMeasured())
	require.Equal(t, .5, row.GetWordDiarizationErrorRate())
	require.Equal(t, int32(2), row.GetDiarizationReferenceWords())
	require.Equal(t, int32(1), row.GetDiarizationErrors())
	clip := row.GetPerClip()[0]
	require.NotNil(t, clip.GetWordDiarization())
	require.Equal(t, int32(2), clip.GetWordDiarization().GetReferenceWords())
	require.Equal(t, .5, clip.GetWordDiarization().GetErrorRate())

	metricsOnly := MetricsOnlyReportToProto(report)
	require.Equal(t, .5, metricsOnly.GetPerStrategy()[0].GetWordDiarizationErrorRate())
	require.Equal(t, .5, metricsOnly.GetPerStrategy()[0].GetPerClip()[0].GetWordDiarization().GetErrorRate())
}

func TestMetricsOnlyReportToProtoRetainsReviewedMetricsAndRemovesTranscriptFields(t *testing.T) {
	report := inteval.EvalReport{
		QualityMeasured:     true,
		LatencyMeasured:     true,
		Summary:             inteval.EvalReportSummary{WinnerLabel: "private winner details", Reasons: []string{"private summary reason"}},
		Warnings:            []inteval.ReportWarning{{Code: "private_warning", Message: "private warning text", Severity: "warning"}},
		NormalizationPolicy: inteval.NormalizationPolicy{WERPolicy: "private normalization policy"},
		PromotionVerdicts:   []inteval.PromotionVerdict{{EngineID: "private engine", Stable: true, Reasons: []string{"private promotion reason"}}},
		PerStrategy: []inteval.StrategyReport{{
			Strategy: "vad_segment", Label: "PRIVATE-EVAL-TRANSCRIPT-SENTINEL [neural VAD threshold 0.25] / noise:fan/6db", EngineID: "whisper-stt", ModelID: "whisper-tiny.en",
			WER: 0.125, RefWords: 8, Reasons: []string{"private strategy reason"},
			PerClip: []inteval.ClipResult{{
				ClipID: "private-clip", Reference: "private reference transcript", Hypothesis: "private hypothesis transcript",
				NormalizedReference: "private normalized reference", NormalizedHypothesis: "private normalized hypothesis",
				WER:             inteval.WERResult{EditCounts: inteval.EditCounts{Substitutions: 1}, RefWords: 8, HypWords: 7},
				AudioDurationMs: 12_000, TimestampDriftSkipReason: "missing timing data",
			}},
		}},
	}

	got := MetricsOnlyReportToProto(report)
	require.Equal(t, "metrics_only", got.GetRetentionMode())
	require.True(t, got.GetQualityMeasured())
	require.True(t, got.GetLatencyMeasured())
	require.Empty(t, got.GetSummary().GetWinnerLabel())
	require.Empty(t, got.GetWarnings())
	require.Nil(t, got.GetNormalizationPolicy())
	require.Empty(t, got.GetPromotionVerdicts())
	require.Len(t, got.GetPerStrategy(), 1)
	strategy := got.GetPerStrategy()[0]
	require.Equal(t, 0.125, strategy.GetWer())
	require.Equal(t, "whisper-stt", strategy.GetEngineId())
	require.Equal(t, "whisper-tiny.en", strategy.GetModelId())
	require.Equal(t, "neural VAD threshold 0.25", strategy.GetLabel(), "threshold identity must survive while arbitrary label text is removed")
	require.Empty(t, strategy.GetReasons())
	require.Len(t, strategy.GetPerClip(), 1)
	clip := strategy.GetPerClip()[0]
	require.Equal(t, 0.125, clip.GetWer())
	require.EqualValues(t, 12_000, clip.GetAudioDurationMs())
	require.Equal(t, "missing timing data", clip.GetTimestampDriftSkipReason())
	require.Empty(t, clip.GetClipId())
	require.Empty(t, clip.GetReference())
	require.Empty(t, clip.GetHypothesis())
	require.Empty(t, clip.GetNormalizedReference())
	require.Empty(t, clip.GetNormalizedHypothesis())
}

func TestMetricsOnlyStrategyLabelRetainsOnlyValidatedThreshold(t *testing.T) {
	require.Equal(t, "neural VAD threshold 0.5", metricsOnlyStrategyLabel("private prefix [neural VAD threshold default (0.5)] / noise condition"))
	require.Empty(t, metricsOnlyStrategyLabel("private transcript content"))
	require.Empty(t, metricsOnlyStrategyLabel("private prefix [neural VAD threshold 1.5]"))
}
