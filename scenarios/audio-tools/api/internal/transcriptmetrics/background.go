package transcriptmetrics

import "iter"

func triples(text string) iter.Seq2[int, [3]string] {
	return func(yield func(int, [3]string) bool) {
		words := Tokenize(text, DefaultNormalizeOptions())
		for i := 0; i+3 <= len(words); i++ {
			if !yield(i, [3]string(words[i:i+3])) {
				return
			}
		}
	}
}

// BackgroundOverlap measures lexical agreement only. Eligible phrases are
// distinct normalized background triples absent from the target reference.
type BackgroundOverlap struct {
	Eligible int `json:"eligible_triples"`
	Matched  int `json:"matched_triples"`
	Covered  int `json:"covered_output_words"`
}

func CompareBackground(reference, background, hypothesis string) BackgroundOverlap {
	seen := make(map[[3]string]bool)
	for _, k := range triples(background) {
		seen[k] = false
	}
	for _, k := range triples(reference) {
		delete(seen, k)
	}
	result := BackgroundOverlap{Eligible: len(seen)}
	end := 0
	for i, k := range triples(hypothesis) {
		matched, eligible := seen[k]
		if !eligible {
			continue
		}
		if !matched {
			result.Matched++
			seen[k] = true
		}
		// Count each output position once even when adjacent triples match.
		result.Covered += i + 3 - max(i, end)
		end = i + 3
	}
	return result
}
