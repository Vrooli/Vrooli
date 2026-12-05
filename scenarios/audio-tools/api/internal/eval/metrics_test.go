//go:build audio_lab

package eval

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"audio-tools/internal/transcriptmetrics"
)

func TestCER_CharacterLevel(t *testing.T) {
	// "kitten" -> "sitten" (1 sub) is the classic Levenshtein example.
	got := CER("kitten", "sitting")
	// kitten->sitting = 3 edits (k->s, e->i, +g). Standard distance.
	require.Equal(t, 3, got.Total())
}

func TestRTF(t *testing.T) {
	require.InDelta(t, 0.5, RTF(500*time.Millisecond, time.Second), 1e-9)
	require.InDelta(t, 2.0, RTF(2*time.Second, time.Second), 1e-9)
	require.Equal(t, 0.0, RTF(time.Second, 0), "undefined audio duration -> 0")
}

func TestPercentile(t *testing.T) {
	samples := []float64{10, 20, 30, 40, 50}
	require.InDelta(t, 30, P50(samples), 1e-9)
	require.InDelta(t, 10, Percentile(samples, 0), 1e-9)
	require.InDelta(t, 50, Percentile(samples, 100), 1e-9)
	// p95 of 5 evenly-spaced samples interpolates between 40 and 50.
	require.InDelta(t, 48, P95(samples), 1e-9)
	require.Equal(t, 0.0, P50(nil), "empty -> 0")
	require.InDelta(t, 7, P50([]float64{7}), 1e-9, "single sample")
	// Percentile must not mutate the caller's slice ordering.
	unsorted := []float64{50, 10, 30}
	_ = P50(unsorted)
	require.Equal(t, []float64{50, 10, 30}, unsorted, "input slice must be untouched")
}

func TestMean(t *testing.T) {
	require.InDelta(t, 20, Mean([]float64{10, 20, 30}), 1e-9)
	require.Equal(t, 0.0, Mean(nil))
}

func TestPartialRevisions(t *testing.T) {
	require.Equal(t, 0, PartialRevisions(nil))
	require.Equal(t, 1, PartialRevisions([]string{"hello"}))
	// "hello" shown, then unchanged, then changed twice -> 3 revisions.
	require.Equal(t, 3, PartialRevisions([]string{"hello", "hello", "hello world", "hello world how"}))
}

func TestMeasurePresentationRecordsPunctuationAndCapitalisation(t *testing.T) {
	got := MeasurePresentation("Hello world! this is Vrooli.")
	require.Equal(t, 5, got.WordCount)
	require.InDelta(t, 0.4, got.PunctuationRate, 1e-9)
	require.InDelta(t, 0.4, got.CapitalisationRate, 1e-9)
}

func TestMeasurePresentationDoesNotInventRatesForEmptyText(t *testing.T) {
	require.Equal(t, PresentationMetrics{}, MeasurePresentation("  \n"))
}

func TestSafetyGates_CleanPasses(t *testing.T) {
	opts := transcriptmetrics.DefaultNormalizeOptions()
	ref := transcriptmetrics.Tokenize("alpha bravo charlie", opts)
	hyp := transcriptmetrics.Tokenize("alpha bravo charlie", opts)
	_, ops := transcriptmetrics.AlignOperations(ref, hyp)

	got := EvaluateSafety(ops, []CommitState{
		{Text: "alpha", AtMs: 100},
		{Text: "alpha bravo", AtMs: 200},
		{Text: "alpha bravo charlie", AtMs: 300},
	}, SafetyOptions{})

	require.True(t, got.Passed)
	require.True(t, got.RetractionFree)
	require.True(t, got.DroppedSpanFree)
	require.Equal(t, 0, got.MaxDroppedSpanWords)
	require.Equal(t, DefaultDroppedSpanThresholdWords, got.DroppedSpanThresholdWords)
}

func TestSafetyGates_DetectsCommittedTextRetraction(t *testing.T) {
	opts := transcriptmetrics.DefaultNormalizeOptions()
	ref := transcriptmetrics.Tokenize("alpha bravo charlie", opts)
	hyp := transcriptmetrics.Tokenize("alpha delta charlie", opts)
	_, ops := transcriptmetrics.AlignOperations(ref, hyp)

	got := EvaluateSafety(ops, []CommitState{
		{Text: "alpha bravo", AtMs: 100},
		{Text: "alpha delta", AtMs: 200},
	}, SafetyOptions{})

	require.False(t, got.Passed)
	require.False(t, got.RetractionFree)
	require.Len(t, got.RetractionEvents, 1)
	require.Equal(t, "alpha bravo", got.RetractionEvents[0].PreviousText)
	require.Equal(t, "alpha delta", got.RetractionEvents[0].CurrentText)
}

func TestSafetyGates_DetectsThresholdSizedDroppedSpan(t *testing.T) {
	opts := transcriptmetrics.DefaultNormalizeOptions()
	ref := transcriptmetrics.Tokenize("one two three four five six", opts)
	hyp := transcriptmetrics.Tokenize("one six", opts)
	_, ops := transcriptmetrics.AlignOperations(ref, hyp)

	got := EvaluateSafety(ops, []CommitState{{Text: "one six", AtMs: 100}}, SafetyOptions{
		DroppedSpanThresholdWords: 4,
	})

	require.False(t, got.Passed)
	require.True(t, got.RetractionFree)
	require.False(t, got.DroppedSpanFree)
	require.Equal(t, 4, got.MaxDroppedSpanWords)
}
