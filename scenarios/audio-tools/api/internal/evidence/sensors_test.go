package evidence

import (
	"math"
	"testing"

	"github.com/stretchr/testify/require"
)

func goodToneSamples(durationMs int, baseHz, phase float64) []float64 {
	sr := 16000
	n := sr * durationMs / 1000
	out := make([]float64, n)
	for i := range out {
		t := float64(i) / float64(sr)
		out[i] = 0.22*math.Sin(2*math.Pi*baseHz*t+phase) +
			0.10*math.Sin(2*math.Pi*(baseHz*2)*t+phase) +
			0.05*math.Sin(2*math.Pi*(baseHz*3)*t+phase)
	}
	return out
}

func goodWAV(t *testing.T) []byte {
	t.Helper()
	return WAVFromSamples(goodToneSamples(1500, 220, 0), 16000)
}

func TestSensorsDictateAccuracyPassAndReject(t *testing.T) {
	cfg := DefaultSensors()
	good, err := EvaluateTake(cfg, EvaluateInput{
		Job: JobDictate, AudioWAV: goodWAV(t), LatencyMs: 120,
		ReferenceText:  "the quick brown fox jumps over the lazy dog",
		HypothesisText: "The quick brown fox jumps over the lazy dog!",
	})
	require.NoError(t, err)
	require.True(t, good.Passed)
	byMetric := map[string]Reading{}
	for _, r := range good.Readings {
		byMetric[r.Metric] = r
	}
	require.Equal(t, 0.0, byMetric["wer"].Value)
	require.Equal(t, 1.0, byMetric["zero_edit_rate"].Value)
	require.Equal(t, "quality", byMetric["wer"].Kind)

	bad, err := EvaluateTake(cfg, EvaluateInput{
		Job: JobDictate, AudioWAV: goodWAV(t), LatencyMs: 120,
		ReferenceText:  "the quick brown fox jumps over the lazy dog",
		HypothesisText: "the quick brown fox",
	})
	require.NoError(t, err)
	require.False(t, bad.Passed)
}

func TestSensorsDefectFloorRejectsDeliberatelyDamagedAudio(t *testing.T) {
	cfg := DefaultSensors()
	good := goodWAV(t)
	goodEval, err := EvaluateTake(cfg, EvaluateInput{Job: JobSpeak, AudioWAV: good})
	require.NoError(t, err)
	require.True(t, goodEval.Passed, "good speech-like take must pass the defect floor")

	samples := goodToneSamples(1500, 220, 0)
	damaged := map[string][]float64{}
	silence := make([]float64, len(samples))
	damaged["silence"] = silence
	clipped := make([]float64, len(samples))
	copy(clipped, samples)
	for i := range clipped {
		clipped[i] = math.Max(-0.99, math.Min(0.99, clipped[i]*12))
	}
	damaged["clipped"] = clipped
	dc := make([]float64, len(samples))
	for i, v := range samples {
		dc[i] = v + 0.35
	}
	damaged["dc_offset"] = dc
	drop := make([]float64, len(samples))
	copy(drop, samples)
	for i := 2000; i < 5000; i++ {
		drop[i] = 0
	}
	damaged["dropout"] = drop
	quiet := make([]float64, len(samples))
	for i, v := range samples {
		quiet[i] = v * 0.01
	}
	damaged["low_level"] = quiet
	for name, values := range damaged {
		wav := WAVFromSamples(values, 16000)
		result, err := EvaluateTake(cfg, EvaluateInput{Job: JobSpeak, AudioWAV: wav})
		require.NoError(t, err, name)
		require.False(t, result.Passed, "%s damaged take must fail defect floor", name)
		failed := false
		for _, r := range result.Readings {
			if r.Kind == "defect_floor" && !r.Passed {
				failed = true
			}
		}
		require.True(t, failed, "%s must name at least one failed defect-floor reading", name)
	}
}

func TestSensorsCloneMatchPassAndRejectDifferentVoice(t *testing.T) {
	cfg := DefaultSensors()
	target := WAVFromSamples(goodToneSamples(1500, 220, 0), 16000)
	same := WAVFromSamples(goodToneSamples(1500, 220, 0.25), 16000)
	different := WAVFromSamples(goodToneSamples(1500, 660, 0.25), 16000)
	good, err := EvaluateTake(cfg, EvaluateInput{Job: JobClone, AudioWAV: same, TargetWAV: target, LatencyMs: 100})
	require.NoError(t, err)
	require.True(t, good.Passed)
	bad, err := EvaluateTake(cfg, EvaluateInput{Job: JobClone, AudioWAV: different, TargetWAV: target, LatencyMs: 100})
	require.NoError(t, err)
	require.False(t, bad.Passed)
}

func TestSensorsConversationTurnTakingPassAndReject(t *testing.T) {
	cfg := DefaultSensors()
	good, err := EvaluateTake(cfg, EvaluateInput{
		Job: JobConverse, AudioWAV: goodWAV(t),
		Conversation: &ConversationRecord{
			ResponseLatenciesMs:  []float64{350, 520, 700},
			BargeInLatenciesMs:   []float64{180, 240},
			MissedTurns:          0,
			Interruptions:        2,
			IgnoredInterruptions: 0,
		},
	})
	require.NoError(t, err)
	require.True(t, good.Passed)
	bad, err := EvaluateTake(cfg, EvaluateInput{
		Job: JobConverse, AudioWAV: goodWAV(t),
		Conversation: &ConversationRecord{
			ResponseLatenciesMs:  []float64{4500},
			BargeInLatenciesMs:   []float64{2500},
			MissedTurns:          2,
			Interruptions:        3,
			IgnoredInterruptions: 3,
		},
	})
	require.NoError(t, err)
	require.False(t, bad.Passed)
}

func TestNaturalnessIsDefectFloorOnly(t *testing.T) {
	cfg := DefaultSensors()
	result, err := EvaluateTake(cfg, EvaluateInput{Job: JobSpeak, AudioWAV: goodWAV(t)})
	require.NoError(t, err)
	seenNaturalness := false
	for _, r := range result.Readings {
		if r.Metric == "naturalness_floor" {
			seenNaturalness = true
			require.Equal(t, "defect_floor", r.Kind)
			require.Equal(t, false, r.Detail["ranking"])
		}
	}
	require.True(t, seenNaturalness, "naturalness metric should exist only as a defect floor")
}
