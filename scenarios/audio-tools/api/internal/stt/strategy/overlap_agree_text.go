package strategy

import (
	"strings"

	voice "audio-tools/internal/stt/pipeline"
	"audio-tools/internal/text/normalizer"
)

// mergeAgreed requires a common prefix or a suffix overlap while the
// recognizer is still processing the same growing audio window.
func mergeAgreed(committed, agreed string) (string, string, bool) {
	return mergeTranscript(committed, agreed, false)
}

// appendAfterAdvance also allows an entirely new phrase after the cursor
// advances or at final flush, when there is no next hypothesis to wait for.
func appendAfterAdvance(committed, agreed string) (string, string, bool) {
	return mergeTranscript(committed, agreed, true)
}

func mergeTranscript(committed, agreed string, allowDivergence bool) (string, string, bool) {
	candidate := strings.TrimSpace(agreed)
	if committed == "" {
		return candidate, candidate, true
	}
	if candidate == "" {
		return committed, "", true
	}
	// A complete replay of the growing window can exceed the rolling prompt.
	// Compare whole words, preserving the already published spelling. Never
	// strip a partial token ("go" from "gone") as a repeated prefix.
	old, next := strings.Fields(committed), strings.Fields(candidate)
	common := 0
	for common < min(len(old), len(next)) {
		a, b := old[common], next[common]
		if a != b {
			normalized := voice.NormalizeToken(a)
			if normalized == "" || normalized != voice.NormalizeToken(b) {
				break
			}
		}
		common++
	}
	extends := common == len(old)
	if extends {
		_, candidate = normalizer.SplitWords(candidate, common)
	} else if !allowDivergence && common == len(next) {
		return committed, "", true
	}
	// A provider may echo a bounded piece of its prompt after the prefix.
	tail, overlaps := voice.OverlapTail(committed, candidate, maxPromptOverlapWords)
	if !extends && !allowDivergence && !overlaps {
		return committed, "", false
	}
	merged := normalizer.JoinSegments(committed, tail)
	return merged, strings.TrimPrefix(merged, committed), true
}

// longestAgreedPrefix returns the longest token-level prefix common to
// every transcript in `runs`, when at least `commitRuns` runs are
// present. Token-level (whitespace-separated) so partial words don't
// commit until the next iteration confirms them.
//
// Comparison is normalized via pipeline.NormalizeToken (case-insensitive
// + trailing-punctuation stripped) because Whisper jitters
// capitalization and punctuation across calls even when the underlying
// audio is identical (it re-decides sentence boundaries as more audio
// arrives). Without normalization, "Hello world" vs "hello world."
// would yield zero agreement and the algorithm would never commit.
// Use the longest hypothesis for spelling and punctuation. Earlier cuts
// often add a period in mid-sentence. Equal lengths keep the first form.
//
// When maxTokens > 0 the comparison is capped at that many tokens — the
// agreement walk only considers the first maxTokens positions. This
// bounds variance accumulation on long uncommitted buffers: each
// settle attempt asks Whisper to be self-consistent over a fixed text
// length regardless of utterance duration. maxTokens <= 0 means
// unbounded (entire prefix is considered).
func longestAgreedPrefix(runs []string, commitRuns int, maxTokens int) string {
	if len(runs) < commitRuns {
		return ""
	}
	tokens := make([][]string, len(runs))
	for i, r := range runs {
		tokens[i] = strings.Fields(r)
	}
	surface := 0
	minLen := len(tokens[0])
	for index, t := range tokens {
		if len(t) > len(tokens[surface]) {
			surface = index
		}
		if len(t) < minLen {
			minLen = len(t)
		}
	}
	if maxTokens > 0 && minLen > maxTokens {
		minLen = maxTokens
	}
	agreed := 0
	for i := 0; i < minLen; i++ {
		head := voice.NormalizeToken(tokens[0][i])
		ok := true
		for j := 1; j < len(tokens); j++ {
			if voice.NormalizeToken(tokens[j][i]) != head {
				ok = false
				break
			}
		}
		if !ok {
			break
		}
		agreed++
	}
	prefix, _ := normalizer.SplitWords(runs[surface], agreed)
	return voice.NormalizeTranscriptText(prefix)
}
