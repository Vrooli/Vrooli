//go:build audio_lab

package eval

import (
	"fmt"
	"math"
	"slices"

	"audio-tools/internal/transcriptmetrics"
)

// TimedWord is one normalized-by-the-scorer reference or recognized word,
// with audio-relative boundaries in seconds. Reference words must come from
// a versioned human-checked alignment; hypotheses may come from a provider.
type TimedWord struct {
	Word      string  `json:"word"`
	Start     float64 `json:"start_seconds"`
	End       float64 `json:"end_seconds"`
	SpeakerID string  `json:"speaker_id,omitempty"`
}

// TimestampDriftResult summarizes timing only for exact lexical matches in
// the deterministic minimum-edit alignment. It is descriptive evidence, not
// a model qualification verdict.
type TimestampDriftResult struct {
	ReferenceWords int     `json:"reference_words"`
	MatchedWords   int     `json:"matched_words"`
	Coverage       float64 `json:"coverage"`
	StartAbsP50Ms  float64 `json:"start_abs_p50_ms"`
	StartAbsP95Ms  float64 `json:"start_abs_p95_ms"`
	EndAbsP50Ms    float64 `json:"end_abs_p50_ms"`
	EndAbsP95Ms    float64 `json:"end_abs_p95_ms"`
	StartBiasMs    float64 `json:"start_bias_ms"`
	EndBiasMs      float64 `json:"end_bias_ms"`
	MaxStartAbsMs  float64 `json:"max_start_abs_ms"`
	MaxEndAbsMs    float64 `json:"max_end_abs_ms"`
	// Drift rates are the least-squares change in signed boundary error over
	// recording time. Unlike absolute-error percentiles, they expose gradual
	// clock/offset creep. They are observed only with at least two distinct
	// reference times and remain descriptive, not a qualification threshold.
	DriftRateObserved   bool    `json:"drift_rate_observed"`
	StartDriftMsPerHour float64 `json:"start_drift_ms_per_hour"`
	EndDriftMsPerHour   float64 `json:"end_drift_ms_per_hour"`
}

// Corpus and replay admit up to 20,000 words per clip. The shared alignment
// uses two bits per cell, so even a full comparison needs at most 100 MB of
// traceback. Apply the same limit before identical-stream shortcuts.
const maxTimestampWords = 20_000

// ScoreTimestampDrift aligns recognized words to timed reference words using
// this package's v1 lexical normalization and reports boundary error for
// exact word matches. Unmatched words remain visible through MatchedWords and
// Coverage; they are never treated as zero-drift matches.
func ScoreTimestampDrift(reference, hypothesis []TimedWord) (TimestampDriftResult, error) {
	result := TimestampDriftResult{ReferenceWords: len(reference)}
	if len(reference) == 0 {
		return result, fmt.Errorf("timestamp reference is empty")
	}
	if len(hypothesis) == 0 {
		return result, fmt.Errorf("timestamp hypothesis is empty")
	}
	if len(reference) > maxTimestampWords || len(hypothesis) > maxTimestampWords {
		return result, fmt.Errorf("timestamp comparison exceeds %d words per side", maxTimestampWords)
	}
	refTokens, err := normalizeTimedWords("reference", reference)
	if err != nil {
		return result, err
	}
	hypTokens, err := normalizeTimedWords("hypothesis", hypothesis)
	if err != nil {
		return result, err
	}
	pairs := transcriptmetrics.ExactMatches(refTokens, hypTokens)
	result.MatchedWords = len(pairs)
	result.Coverage = float64(result.MatchedWords) / float64(result.ReferenceWords)
	if len(pairs) == 0 {
		// Coverage is measurable, but boundary error is not. Returning an
		// otherwise zero-valued result would make absent timing evidence look
		// like perfect timing in downstream reports.
		return result, fmt.Errorf("timestamp comparison has no exact lexical matches")
	}
	starts, ends := make([]float64, len(pairs)), make([]float64, len(pairs))
	referenceTimes := make([]float64, len(pairs))
	startAbs, endAbs := make([]float64, len(pairs)), make([]float64, len(pairs))
	for i, pair := range pairs {
		ref, hyp := reference[pair[0]], hypothesis[pair[1]]
		starts[i] = (hyp.Start - ref.Start) * 1000
		ends[i] = (hyp.End - ref.End) * 1000
		referenceTimes[i] = ref.Start
		startAbs[i], endAbs[i] = math.Abs(starts[i]), math.Abs(ends[i])
		result.StartBiasMs += starts[i]
		result.EndBiasMs += ends[i]
		if endAbs[i] > result.MaxEndAbsMs {
			result.MaxEndAbsMs = endAbs[i]
		}
		if startAbs[i] > result.MaxStartAbsMs {
			result.MaxStartAbsMs = startAbs[i]
		}
	}
	denom := float64(len(starts))
	result.StartBiasMs /= denom
	result.EndBiasMs /= denom
	slices.Sort(startAbs)
	slices.Sort(endAbs)
	result.StartAbsP50Ms, result.StartAbsP95Ms = percentileOfSorted(startAbs, 50), percentileOfSorted(startAbs, 95)
	result.EndAbsP50Ms, result.EndAbsP95Ms = percentileOfSorted(endAbs, 50), percentileOfSorted(endAbs, 95)
	result.StartDriftMsPerHour, result.DriftRateObserved = driftRatePerHour(referenceTimes, starts)
	result.EndDriftMsPerHour, _ = driftRatePerHour(referenceTimes, ends)
	for _, value := range []float64{
		result.Coverage, result.StartAbsP50Ms, result.StartAbsP95Ms,
		result.EndAbsP50Ms, result.EndAbsP95Ms, result.StartBiasMs,
		result.EndBiasMs, result.MaxStartAbsMs, result.MaxEndAbsMs,
		result.StartDriftMsPerHour, result.EndDriftMsPerHour,
	} {
		if math.IsNaN(value) || math.IsInf(value, 0) {
			return result, fmt.Errorf("timestamp comparison produced non-finite derived metrics")
		}
	}
	return result, nil
}

// driftRatePerHour fits signed boundary error against reference audio time.
// Centered sums reduce numerical error for long recordings whose timestamps
// are large relative to their drift. A zero rate is meaningful only when the
// observations span at least two distinct reference positions.
func driftRatePerHour(times, errorsMs []float64) (float64, bool) {
	if len(times) < 2 || len(times) != len(errorsMs) {
		return 0, false
	}
	var meanTime, meanError float64
	for i := range times {
		meanTime += times[i]
		meanError += errorsMs[i]
	}
	meanTime /= float64(len(times))
	meanError /= float64(len(errorsMs))
	var covariance, variance float64
	for i := range times {
		dt := times[i] - meanTime
		covariance += dt * (errorsMs[i] - meanError)
		variance += dt * dt
	}
	if variance == 0 {
		return 0, false
	}
	return covariance / variance * 3600, true
}

func normalizeTimedWords(label string, words []TimedWord) ([]string, error) {
	var previousStart, previousEnd float64
	norm := transcriptmetrics.DefaultNormalizeOptions()
	tokens := make([]string, len(words))
	for i, word := range words {
		tokens[i] = transcriptmetrics.Normalize(word.Word, norm)
		if tokens[i] == "" {
			return nil, fmt.Errorf("%s word %d has empty normalized text", label, i)
		}
		if math.IsNaN(word.Start) || math.IsInf(word.Start, 0) || math.IsNaN(word.End) || math.IsInf(word.End, 0) || word.Start < 0 || word.End < word.Start {
			return nil, fmt.Errorf("%s word %d has invalid interval [%v,%v]", label, i, word.Start, word.End)
		}
		if i > 0 && (word.Start < previousStart || word.End < previousEnd) {
			return nil, fmt.Errorf("%s word %d is not monotonically ordered", label, i)
		}
		previousStart, previousEnd = word.Start, word.End
	}
	return tokens, nil
}
