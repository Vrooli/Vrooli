//go:build audio_lab

package report

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"audio-tools/internal/ai/sttchain"
	intcorpus "audio-tools/internal/corpus"
	"audio-tools/internal/corpus/corpustest"
	inteval "audio-tools/internal/eval"
	trustfloor "audio-tools/internal/qualification"
)

func qualityFixtureClips(n int) []intcorpus.Clip {
	clips := make([]intcorpus.Clip, 0, n*3)
	accents := []string{"uk", "us", "south_african"}
	for i := 0; i < n; i++ {
		sourceID := fmt.Sprintf("source-%d", i)
		accent := accents[i%len(accents)]
		speaker := fmt.Sprintf("speaker-%s-%d", accent, (i/len(accents))%intcorpus.RequiredAccentSpeakers)
		for _, condition := range []struct {
			name string
			snr  float64
		}{{"clean", 0}, {"noisy-20", 20}, {"noisy-10", 10}} {
			noise := intcorpus.NoiseClean
			if condition.snr > 0 {
				noise = intcorpus.NoiseNoisy
			}
			text := strings.Repeat("one two three four five six seven eight nine ten ", 5)
			clipID := fmt.Sprintf("%s-%s", sourceID, condition.name)
			clips = append(clips, intcorpus.Clip{
				ID: clipID, SourceID: sourceID, AccentGroup: accent, ReferenceText: text,
				Tags: []string{"accent_" + accent}, CorpusRevision: "voice-pilot-en-v1", LicenseReference: "license-1",
				SpeakerPseudonym: speaker, Split: intcorpus.SplitHeldOut,
				NoiseCondition: noise, SNRDB: condition.snr,
				BlobKey: "fixture/" + clipID, ContentSHA256: intcorpus.ReferenceDigest("synthetic audio " + clipID),
				ReferenceReview: &intcorpus.ReferenceReview{Reviewer: "auditor", Protocol: "listen-v1", ReviewedAt: "2026-06-29T12:00:00Z", ReferenceSHA256: intcorpus.ReferenceDigest(text)},
			})
		}
	}
	return clips
}

func qualityFixtureIDs(clips []intcorpus.Clip) []string {
	ids := make([]string, 0, len(clips))
	for _, clip := range clips {
		ids = append(ids, clip.ID)
	}
	return ids
}

func TestQualityEvidenceFailsClosedForUnreviewedReferences(t *testing.T) {
	clips := qualityFixtureClips(intcorpus.RequiredQualityClips)
	clips[0].ReferenceReview = nil
	evidence := QualityEvidenceForReport(clips, qualityFixtureReport(clips), "build-1", qualityFixtureIDs(clips))
	require.Len(t, evidence, 1)
	require.False(t, evidence[0].Passed)
	require.Contains(t, string(evidence[0].MachineJSON), "has no human-reviewed reference")
}

func qualityFixtureReport(clips []intcorpus.Clip) inteval.EvalReport {
	perClip := make([]inteval.ClipResult, 0, len(clips))
	for _, clip := range clips {
		perClip = append(perClip, inteval.ClipResult{ClipID: clip.ID, Reference: clip.ReferenceText, Hypothesis: clip.ReferenceText, WER: inteval.WERResult{RefWords: len(strings.Fields(clip.ReferenceText))}})
	}
	return inteval.EvalReport{QualityMeasured: true, PerStrategy: []inteval.StrategyReport{{
		Strategy: sttchain.StrategyVADSegment, EngineID: "whisper-local", ModelID: "whisper-medium", PolicyProfile: "default", ReplayLane: "batch", PerClip: perClip,
		Safety: inteval.SafetyGateReport{Passed: true, RetractionFree: true, DroppedSpanFree: true, DroppedSpanThresholdWords: inteval.DefaultDroppedSpanThresholdWords},
	}}}
}

func TestQualityEvidenceForReportPassesOnlyCompleteQualifiedCell(t *testing.T) {
	clips := qualityFixtureClips(intcorpus.RequiredQualityClips)
	for i := range clips {
		if clips[i].NoiseCondition == intcorpus.NoiseNoisy {
			clips[i].SNRDB += 0.005 // Inside the corpus owner's tolerance, away from exact equality.
		}
	}
	clips[0].AccentGroup, clips[0].Tags = "uk", nil
	clips = corpustest.ReviewedClips(t, clips)
	evidence := QualityEvidenceForReport(clips, qualityFixtureReport(clips), "build-1", qualityFixtureIDs(clips))
	require.Len(t, evidence, 1)
	require.True(t, evidence[0].Passed, "%s", evidence[0].MachineJSON)
	var machine map[string]any
	require.NoError(t, json.Unmarshal(evidence[0].MachineJSON, &machine))
	acceptance := machine["acceptance"].(map[string]any)
	claim := acceptance["corpus-quality"].(map[string]any)
	require.Equal(t, true, claim["in_band"])
	require.Equal(t, "UNQUALIFIED", machine["device_profile"], "batch replay must not infer a native D2 profile")
	quality := machine["quality_measurement"].(map[string]any)
	require.Equal(t, trustfloor.CorpusQualityMeasurementSchema, quality["schema_version"])
	metrics := quality["metrics"].([]any)
	require.Len(t, metrics, 12)
	names := make([]string, 0, len(metrics))
	for _, raw := range metrics {
		names = append(names, raw.(map[string]any)["name"].(string))
	}
	require.Equal(t, []string{
		"clean", "noisy_20db", "noisy_10db",
		"accent_noise:uk:clean", "accent_noise:uk:20db", "accent_noise:uk:10db",
		"accent_noise:us:clean", "accent_noise:us:20db", "accent_noise:us:10db",
		"accent_noise:south_african:clean", "accent_noise:south_african:20db", "accent_noise:south_african:10db",
	}, names)
}

func TestQualityEvidenceRejectsOutOfBandNoiseMetadata(t *testing.T) {
	clips := qualityFixtureClips(intcorpus.RequiredQualityClips)
	clips[1].SNRDB = 20.02
	evidence := QualityEvidenceForReport(clips, qualityFixtureReport(clips), "build-1", qualityFixtureIDs(clips))
	require.Len(t, evidence, 1)
	require.False(t, evidence[0].Passed)
	require.Contains(t, string(evidence[0].MachineJSON), "has noisy condition without 20 or 10 dB SNR")
}

func TestQualityEvidenceFailsAccentSubgroupWhileAggregateNoisePasses(t *testing.T) {
	clips := corpustest.ReviewedClips(t, qualityFixtureClips(intcorpus.RequiredQualityClips))
	report := qualityFixtureReport(clips)
	for i, clip := range clips {
		if (i/3)%3 == 0 && clip.NoiseCondition == intcorpus.NoiseClean {
			report.PerStrategy[0].PerClip[i].WER.EditCounts.Substitutions = 150
			break
		}
	}
	evidence := QualityEvidenceForReport(clips, report, "build-1", qualityFixtureIDs(clips))
	require.Len(t, evidence, 1)
	require.False(t, evidence[0].Passed)
	var machine map[string]any
	require.NoError(t, json.Unmarshal(evidence[0].MachineJSON, &machine))
	quality := machine["quality_measurement"].(map[string]any)
	metrics := quality["metrics"].([]any)
	byName := map[string]map[string]any{}
	for _, raw := range metrics {
		metric := raw.(map[string]any)
		byName[metric["name"].(string)] = metric
	}
	require.Less(t, byName["clean"]["wer"].(float64), trustfloor.CorpusQualityCleanMaxWER)
	require.Greater(t, byName["accent_noise:uk:clean"]["wer"].(float64), trustfloor.CorpusQualityCleanMaxWER)
	require.Contains(t, quality["reasons"], "accent_noise:uk:clean WER 0.1500 exceeds 0.1000")
}

func TestQualityEvidenceFailsClosedWhenAccentNoiseSubgroupIsMissing(t *testing.T) {
	clips := qualityFixtureClips(intcorpus.RequiredQualityClips)
	for i := range clips {
		if clips[i].AccentGroup == "uk" && clips[i].NoiseCondition == intcorpus.NoiseClean {
			clips[i].Tags = nil
			clips[i].AccentGroup = ""
		}
	}
	evidence := QualityEvidenceForReport(corpustest.ReviewedClips(t, clips), qualityFixtureReport(clips), "build-1", qualityFixtureIDs(clips))
	require.Len(t, evidence, 1)
	require.False(t, evidence[0].Passed)
	var machine map[string]any
	require.NoError(t, json.Unmarshal(evidence[0].MachineJSON, &machine))
	quality := machine["quality_measurement"].(map[string]any)
	require.Contains(t, quality["reasons"], "report has no measured accent_noise:uk:clean subgroup")
	metrics := quality["metrics"].([]any)
	for _, raw := range metrics {
		metric := raw.(map[string]any)
		if metric["name"] == "accent_noise:uk:clean" {
			require.Equal(t, false, metric["available"])
			require.NotContains(t, metric, "wer")
		}
	}
}

func TestQualityEvidenceUsesCanonicalStrategyForExplicitCell(t *testing.T) {
	clips := qualityFixtureClips(intcorpus.RequiredQualityClips)
	report := qualityFixtureReport(clips)
	report.PerStrategy[0].Strategy = "whisper-local/vad_segment/realtime"
	report.PerStrategy[0].BaseStrategy = "vad_segment"
	report.PerStrategy[0].ReplayLane = "realtime"
	evidence := QualityEvidenceForReport(clips, report, "build-1", qualityFixtureIDs(clips))
	require.Len(t, evidence, 1)
	require.Equal(t, "vad_segment", evidence[0].Strategy)
	var machine map[string]any
	require.NoError(t, json.Unmarshal(evidence[0].MachineJSON, &machine))
	cell := machine["provider_cell"].(map[string]any)
	require.Equal(t, "vad_segment", cell["strategy"])
	require.Equal(t, "D1", machine["device_profile"])
}

func TestQualityEvidenceResolvesCanonicalModelFromRuntimeID(t *testing.T) {
	clips := corpustest.ReviewedClips(t, qualityFixtureClips(intcorpus.RequiredQualityClips))
	report := qualityFixtureReport(clips)
	report.PerStrategy[0].EngineID = "sherpa-streaming"
	report.PerStrategy[0].ModelID = "sherpa-onnx/streaming-zipformer-en-2023-06-26"
	evidence := QualityEvidenceForReport(clips, report, "build-1", qualityFixtureIDs(clips))
	require.Len(t, evidence, 1)
	require.True(t, evidence[0].Passed, evidence[0].MachineJSON)
	require.Equal(t, "sherpa-zipformer-en-2023-06-26", evidence[0].ModelID)
	var machine map[string]any
	require.NoError(t, json.Unmarshal(evidence[0].MachineJSON, &machine))
	cell := machine["provider_cell"].(map[string]any)
	require.Equal(t, "sherpa-zipformer-en-2023-06-26", cell["model_id"])
	require.NotContains(t, string(evidence[0].MachineJSON), "model id is not declared in the model catalog")
}

func TestQualityEvidenceForReportScopesCohortToMeasuredClips(t *testing.T) {
	measured := corpustest.ReviewedClips(t, qualityFixtureClips(intcorpus.RequiredQualityClips))
	legacy := intcorpus.Clip{ID: "legacy", ReferenceText: "legacy", CorpusRevision: "old"}
	all := append(append([]intcorpus.Clip{}, measured...), legacy)
	evidence := QualityEvidenceForReport(all, qualityFixtureReport(measured), "build-1", qualityFixtureIDs(measured))
	require.Len(t, evidence, 1)
	require.True(t, evidence[0].Passed, evidence[0].MachineJSON)
	var machine map[string]any
	require.NoError(t, json.Unmarshal(evidence[0].MachineJSON, &machine))
	quality := machine["quality_measurement"].(map[string]any)
	corpus := quality["corpus"].(map[string]any)
	require.Equal(t, float64(intcorpus.RequiredQualityClips), corpus["clip_count"])
}

func TestQualityEvidenceRejectsReportThatOmitsSelectedClip(t *testing.T) {
	clips := corpustest.ReviewedClips(t, qualityFixtureClips(intcorpus.RequiredQualityClips))
	report := qualityFixtureReport(clips)
	report.PerStrategy[0].PerClip = report.PerStrategy[0].PerClip[:len(report.PerStrategy[0].PerClip)-1]
	evidence := QualityEvidenceForReport(clips, report, "build-1", qualityFixtureIDs(clips))
	require.Len(t, evidence, 1)
	require.False(t, evidence[0].Passed)
	require.Contains(t, string(evidence[0].MachineJSON), "report omits selected corpus clip")
}

func TestQualityEvidenceRetainsFailedReceiptForIncompleteCorpus(t *testing.T) {
	clips := qualityFixtureClips(1)
	evidence := QualityEvidenceForReport(clips, qualityFixtureReport(clips), "unknown", qualityFixtureIDs(clips))
	require.Len(t, evidence, 1)
	require.False(t, evidence[0].Passed)
	var machine map[string]any
	require.NoError(t, json.Unmarshal(evidence[0].MachineJSON, &machine))
	claim := machine["acceptance"].(map[string]any)["corpus-quality"].(map[string]any)
	require.Equal(t, false, claim["in_band"])
	require.NotEmpty(t, machine["quality_measurement"])
}

func TestQualityEvidenceRejectsSafetyFailureEvenWhenWERIsInBand(t *testing.T) {
	clips := corpustest.ReviewedClips(t, qualityFixtureClips(intcorpus.RequiredQualityClips))
	report := qualityFixtureReport(clips)
	report.PerStrategy[0].Safety = inteval.SafetyGateReport{
		RetractionFree: true, DroppedSpanFree: false, MaxDroppedSpanWords: 27,
		DroppedSpanThresholdWords: inteval.DefaultDroppedSpanThresholdWords,
		Reasons:                   []string{"max contiguous dropped span is 27 words (threshold 4)"},
	}
	evidence := QualityEvidenceForReport(clips, report, "build-1", qualityFixtureIDs(clips))
	require.Len(t, evidence, 1)
	require.False(t, evidence[0].Passed)
	var machine map[string]any
	require.NoError(t, json.Unmarshal(evidence[0].MachineJSON, &machine))
	claim := machine["acceptance"].(map[string]any)["corpus-quality"].(map[string]any)
	require.Equal(t, false, claim["in_band"])
	require.Equal(t, false, claim["negative_controls_passed"])
	quality := machine["quality_measurement"].(map[string]any)
	require.Contains(t, quality["reasons"], "report safety gate failed")
}

func TestQualityEvidenceRejectsReportsWithoutSafetyObservation(t *testing.T) {
	clips := corpustest.ReviewedClips(t, qualityFixtureClips(intcorpus.RequiredQualityClips))
	report := qualityFixtureReport(clips)
	report.PerStrategy[0].Safety = inteval.SafetyGateReport{}
	evidence := QualityEvidenceForReport(clips, report, "build-1", qualityFixtureIDs(clips))
	require.Len(t, evidence, 1)
	require.False(t, evidence[0].Passed)
	var machine map[string]any
	require.NoError(t, json.Unmarshal(evidence[0].MachineJSON, &machine))
	claim := machine["acceptance"].(map[string]any)["corpus-quality"].(map[string]any)
	require.Equal(t, false, claim["in_band"])
}

func TestQualityEvidenceExcludesMetricsFromFailedReplay(t *testing.T) {
	clips := corpustest.ReviewedClips(t, qualityFixtureClips(intcorpus.RequiredQualityClips))
	report := qualityFixtureReport(clips)
	require.True(t, QualityEvidenceForReport(clips, report, "build-1", qualityFixtureIDs(clips))[0].Passed)
	const private = "private provider payload"
	row := &report.PerStrategy[0]
	row.PerClip[0].Err = errors.New(private)
	evidence := QualityEvidenceForReport(clips, report, "build-1", qualityFixtureIDs(clips))
	require.Len(t, evidence, 1)
	require.False(t, evidence[0].Passed)
	require.NotContains(t, string(evidence[0].MachineJSON), private)
	var machine map[string]any
	require.NoError(t, json.Unmarshal(evidence[0].MachineJSON, &machine))
	claim := machine["acceptance"].(map[string]any)["corpus-quality"].(map[string]any)
	require.Equal(t, false, claim["in_band"])
	require.Equal(t, false, claim["negative_controls_passed"])
	quality := machine["quality_measurement"].(map[string]any)
	require.Contains(t, quality["reasons"], trustfloor.ReplayIncompleteReason(1, len(clips)))
	require.Empty(t, quality["metrics"])
}
