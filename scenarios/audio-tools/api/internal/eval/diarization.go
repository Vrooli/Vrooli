//go:build audio_lab

package eval

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"audio-tools/internal/ai/sttchain"
	"audio-tools/internal/transcriptmetrics"
)

const (
	maxDiarizationReferenceSpeakers  = 64
	maxDiarizationHypothesisSpeakers = 8
)

// DiarizationTurn is an anonymous speaker interval returned by the recording
// diarizer. Intervals may overlap.
type DiarizationTurn struct {
	SpeakerID string  `json:"speaker_id"`
	Start     float64 `json:"start_seconds"`
	End       float64 `json:"end_seconds"`
}

// WordDiarizationScore is word diarization error rate (WDER) over reference
// words that have a reviewed speaker ID. Exact lexical matches use the same
// normalization as WER. Unmatched reference words, missing hypothesis labels,
// and speaker confusions are errors. Speaker labels are anonymous, so an
// optimal one-to-one mapping is chosen independently for each clip. Each
// mapped speaker's words are aligned in start-time order, so arbitrary ordering
// between overlapping speakers cannot create lexical deletions. Overlapping
// reference words count independently. Coverage is lexical-match coverage of
// the annotated reference words.
type WordDiarizationScore struct {
	ReferenceWords int     `json:"reference_words"`
	MatchedWords   int     `json:"matched_words"`
	Errors         int     `json:"errors"`
	ErrorRate      float64 `json:"error_rate"`
	Coverage       float64 `json:"coverage"`
}

// ScoreWordDiarization computes clip-level WDER. Reference words with no
// speaker ID are outside the annotated denominator; every annotated word is
// otherwise either matched to a correctly mapped speaker or counted as an
// error, including deletions and unknown hypothesis attribution.
func ScoreWordDiarization(reference []TimedWord, hypothesis []sttchain.TimedWord, turns []DiarizationTurn) (WordDiarizationScore, error) {
	var result WordDiarizationScore
	if len(reference) == 0 {
		return result, fmt.Errorf("speaker reference is empty")
	}
	refBySpeaker := map[string][]TimedWord{}
	for _, word := range reference {
		if id := strings.TrimSpace(word.SpeakerID); id != "" {
			result.ReferenceWords++
			refBySpeaker[id] = append(refBySpeaker[id], word)
		}
	}
	if result.ReferenceWords == 0 {
		return result, fmt.Errorf("speaker reference has no attributed words")
	}
	if result.ReferenceWords > 20_000 || len(hypothesis) > 20_000 || len(turns) > 20_000 {
		return result, fmt.Errorf("speaker comparison exceeds 20000 items per side")
	}
	hypBySpeaker := map[string][]sttchain.TimedWord{}
	for _, word := range hypothesis {
		if id := AssignSpeaker(word.Start, word.End, turns); id != "" {
			hypBySpeaker[id] = append(hypBySpeaker[id], word)
		}
	}
	for id := range refBySpeaker {
		sort.SliceStable(refBySpeaker[id], func(i, j int) bool { return refBySpeaker[id][i].Start < refBySpeaker[id][j].Start })
	}
	for id := range hypBySpeaker {
		sort.SliceStable(hypBySpeaker[id], func(i, j int) bool { return hypBySpeaker[id][i].Start < hypBySpeaker[id][j].Start })
	}
	if len(refBySpeaker) > maxDiarizationReferenceSpeakers || len(hypBySpeaker) > maxDiarizationHypothesisSpeakers {
		return result, fmt.Errorf("speaker comparison exceeds %d reference or %d hypothesis speakers", maxDiarizationReferenceSpeakers, maxDiarizationHypothesisSpeakers)
	}
	refIDs, hypIDs := sortedKeys(refBySpeaker), sortedKeys(hypBySpeaker)
	weights := make([][]int, len(refIDs))
	for i := range weights {
		weights[i] = make([]int, len(hypIDs))
	}
	for i, refID := range refIDs {
		refTokens := referenceSpeakerTokens(refBySpeaker[refID])
		for j, hypID := range hypIDs {
			weights[i][j] = len(transcriptmetrics.ExactMatches(refTokens, hypothesisSpeakerTokens(hypBySpeaker[hypID])))
		}
	}
	mapping := optimalSpeakerMapping(weights)
	for i, refID := range refIDs {
		matched := 0
		if i < len(mapping) && mapping[i] >= 0 {
			hypID := hypIDs[mapping[i]]
			matched = len(transcriptmetrics.ExactMatches(referenceSpeakerTokens(refBySpeaker[refID]), hypothesisSpeakerTokens(hypBySpeaker[hypID])))
		}
		result.MatchedWords += matched
		result.Errors += len(refBySpeaker[refID]) - matched
	}
	result.ErrorRate = float64(result.Errors) / float64(result.ReferenceWords)
	result.Coverage = float64(result.MatchedWords) / float64(result.ReferenceWords)
	return result, nil
}

func referenceSpeakerTokens(words []TimedWord) []string {
	options := transcriptmetrics.DefaultNormalizeOptions()
	tokens := make([]string, len(words))
	for i, word := range words {
		tokens[i] = transcriptmetrics.Normalize(word.Word, options)
	}
	return tokens
}

func hypothesisSpeakerTokens(words []sttchain.TimedWord) []string {
	options := transcriptmetrics.DefaultNormalizeOptions()
	tokens := make([]string, len(words))
	for i, word := range words {
		tokens[i] = transcriptmetrics.Normalize(word.Word, options)
	}
	return tokens
}

// AssignSpeaker maps a word to the turn with the greatest temporal overlap.
// A strict majority of the word interval is required; ties and uncovered
// words retain an empty speaker ID and therefore count as WDER errors.
func AssignSpeaker(start, end float64, turns []DiarizationTurn) string {
	if math.IsNaN(start) || math.IsInf(start, 0) || math.IsNaN(end) || math.IsInf(end, 0) || start < 0 || end < start {
		return ""
	}
	bestOverlap, bestID := 0.0, ""
	tied := false
	for _, turn := range turns {
		if turn.SpeakerID == "" || turn.Start < 0 || turn.End < turn.Start || math.IsNaN(turn.Start) || math.IsInf(turn.Start, 0) || math.IsNaN(turn.End) || math.IsInf(turn.End, 0) {
			continue
		}
		if end == start {
			if turn.Start <= start && turn.End >= end {
				if bestID != "" && bestID != turn.SpeakerID {
					tied = true
				}
				if bestID == "" {
					bestID = turn.SpeakerID
				}
			}
			continue
		}
		overlap := math.Min(end, turn.End) - math.Max(start, turn.Start)
		if overlap <= 0 {
			continue
		}
		switch {
		case overlap > bestOverlap+1e-6:
			bestOverlap, bestID, tied = overlap, turn.SpeakerID, false
		case math.Abs(overlap-bestOverlap) <= 1e-6 && turn.SpeakerID != bestID:
			tied = true
		}
	}
	if tied || bestID == "" || (end > start && bestOverlap/(end-start) < 0.5) {
		return ""
	}
	return bestID
}

func sortedKeys[T any](values map[string]T) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// optimalSpeakerMapping returns, for each reference speaker, its assigned
// predicted speaker index or -1. The Hungarian assignment is cubic and capped
// at 64 reference speakers; the recording diarizer emits at most eight.
func optimalSpeakerMapping(weights [][]int) []int {
	rows := len(weights)
	cols := 0
	if rows > 0 {
		cols = len(weights[0])
	}
	n := max(rows, cols)
	if n == 0 {
		return nil
	}
	maxWeight := 0
	for _, row := range weights {
		for _, value := range row {
			maxWeight = max(maxWeight, value)
		}
	}
	// Hungarian algorithm for minimum cost; negate the overlap matrix by
	// subtracting each weight from the largest observed value.
	cost := make([][]int, n+1)
	for i := range cost {
		cost[i] = make([]int, n+1)
		if i == 0 {
			continue
		}
		for j := 1; j <= n; j++ {
			weight := 0
			if i <= rows && j <= cols {
				weight = weights[i-1][j-1]
			}
			cost[i][j] = maxWeight - weight
		}
	}
	u, v, p, way := make([]int, n+1), make([]int, n+1), make([]int, n+1), make([]int, n+1)
	for i := 1; i <= n; i++ {
		p[0] = i
		j0 := 0
		minv, used := make([]int, n+1), make([]bool, n+1)
		for j := 1; j <= n; j++ {
			minv[j] = int(^uint(0) >> 1)
		}
		for {
			used[j0] = true
			i0, delta, j1 := p[j0], int(^uint(0)>>1), 0
			for j := 1; j <= n; j++ {
				if used[j] {
					continue
				}
				cur := cost[i0][j] - u[i0] - v[j]
				if cur < minv[j] {
					minv[j], way[j] = cur, j0
				}
				if minv[j] < delta {
					delta, j1 = minv[j], j
				}
			}
			for j := 0; j <= n; j++ {
				if used[j] {
					u[p[j]] += delta
					v[j] -= delta
				} else if j > 0 {
					minv[j] -= delta
				}
			}
			j0 = j1
			if p[j0] == 0 {
				break
			}
		}
		for {
			j1 := way[j0]
			p[j0], j0 = p[j1], j1
			if j0 == 0 {
				break
			}
		}
	}
	assignment := make([]int, rows)
	for i := range assignment {
		assignment[i] = -1
	}
	for j := 1; j <= n; j++ {
		if p[j] > 0 && p[j] <= rows && j <= cols {
			assignment[p[j]-1] = j - 1
		}
	}
	return assignment
}
