package transcriptmetrics

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strconv"
	"testing"
)

func TestAlignCountsForEmptyAndMixedEdits(t *testing.T) {
	tests := []struct {
		name     string
		ref, hyp []string
		want     EditCounts
	}{
		{name: "both empty"},
		{name: "reference empty", hyp: []string{"a", "b"}, want: EditCounts{Insertions: 2}},
		{name: "hypothesis empty", ref: []string{"a", "b"}, want: EditCounts{Deletions: 2}},
		{name: "mixed edits", ref: []string{"a", "b", "c"}, hyp: []string{"a", "x", "c", "d"}, want: EditCounts{Substitutions: 1, Insertions: 1}},
		{name: "duplicate tokens", ref: []string{"a", "a"}, hyp: []string{"a"}, want: EditCounts{Deletions: 1}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Align(tt.ref, tt.hyp); got != tt.want {
				t.Fatalf("Align() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestAlignOperationsDeterministicTieBreakAndIndices(t *testing.T) {
	counts, ops := AlignOperations([]string{"alpha", "bravo", "charlie", "delta"}, []string{"alpha", "brown", "charlie", "echo", "delta"})
	if counts != (EditCounts{Substitutions: 1, Insertions: 1}) {
		t.Fatalf("counts = %+v", counts)
	}
	want := []EditOperation{
		{Kind: "match", ReferenceToken: "alpha", HypothesisToken: "alpha", ReferenceIndex: 0, HypothesisIndex: 0},
		{Kind: "substitution", ReferenceToken: "bravo", HypothesisToken: "brown", ReferenceIndex: 1, HypothesisIndex: 1},
		{Kind: "match", ReferenceToken: "charlie", HypothesisToken: "charlie", ReferenceIndex: 2, HypothesisIndex: 2},
		{Kind: "insertion", HypothesisToken: "echo", ReferenceIndex: -1, HypothesisIndex: 3},
		{Kind: "match", ReferenceToken: "delta", HypothesisToken: "delta", ReferenceIndex: 3, HypothesisIndex: 4},
	}
	if !slices.Equal(ops, want) {
		t.Fatalf("ops = %+v, want %+v", ops, want)
	}
	counts, ops = AlignOperations([]string{"alpha", "bravo"}, []string{"alpha"})
	deletion := EditOperation{Kind: "deletion", ReferenceToken: "bravo", ReferenceIndex: 1, HypothesisIndex: -1}
	if counts != (EditCounts{Deletions: 1}) || len(ops) != 2 || ops[1] != deletion {
		t.Fatalf("deletion = %+v, ops = %+v", counts, ops)
	}
	tiedCounts, tied := AlignOperations([]string{"a", "b"}, []string{"b", "a"})
	if tiedCounts != (EditCounts{Substitutions: 2}) || len(tied) != 2 || tied[0].Kind != "substitution" || tied[1].Kind != "substitution" {
		t.Fatalf("equal-cost tie must prefer substitution: %+v, %+v", tiedCounts, tied)
	}
}

func TestWERRateDefinesEmptyReference(t *testing.T) {
	if got := WER(nil, nil).Rate(); got != 0 {
		t.Fatalf("empty/empty rate = %v", got)
	}
	if got := WER(nil, []string{"word"}).Rate(); got != 1 {
		t.Fatalf("empty reference rate = %v", got)
	}
	result := WER([]string{"the", "quick", "fox"}, []string{"the", "quick", "brown", "fox"})
	if result.RefWords != 3 || result.HypWords != 4 || result.EditCounts != (EditCounts{Insertions: 1}) || result.Rate() != 1.0/3 {
		t.Fatalf("unexpected WER result: %+v, rate=%v", result, result.Rate())
	}
}

func TestAlignCountsMatchesTracebackAcrossTokenSequences(t *testing.T) {
	alphabet := []string{"a", "b"}
	sequences := [][]string{{}}
	for length := 1; length <= 5; length++ {
		for mask := 0; mask < 1<<length; mask++ {
			seq := make([]string, length)
			for i := range seq {
				if mask&(1<<i) != 0 {
					seq[i] = alphabet[1]
				} else {
					seq[i] = alphabet[0]
				}
			}
			sequences = append(sequences, seq)
		}
	}
	digest := sha256.New()
	record := json.NewEncoder(digest)
	for _, ref := range sequences {
		for _, hyp := range sequences {
			counts, operations := AlignOperations(ref, hyp)
			if got := Align(ref, hyp); got != counts {
				t.Fatalf("Align(%v, %v) = %+v, path = %+v", ref, hyp, got, counts)
			}
			var matches [][2]int
			for _, op := range operations {
				if op.Kind == "match" {
					matches = append(matches, [2]int{op.ReferenceIndex, op.HypothesisIndex})
				}
			}
			if got := ExactMatches(ref, hyp); !slices.Equal(got, matches) {
				t.Fatalf("ExactMatches(%v, %v) = %v, path = %v", ref, hyp, got, matches)
			}
			if err := record.Encode(counts); err != nil {
				t.Fatal(err)
			}
			if err := record.Encode(operations); err != nil {
				t.Fatal(err)
			}
		}
	}
	// Frozen from an independent full-matrix traceback, including empty paths,
	// repeated tokens and every equal-cost tie on this small alphabet.
	const want = "22fa478e521c4bae4566e67a16e50ba59e2d8a5a2af29605dcc794388e105894"
	if got := hex.EncodeToString(digest.Sum(nil)); got != want {
		t.Fatalf("traceback changed across %d pairs, digest %s", len(sequences)*len(sequences), got)
	}
}

func TestExactMatchesKeepsRepeatedPrefixInTraceback(t *testing.T) {
	ref, hyp := []string{"d", "a", "d", "d", "b", "d"}, []string{"d", "d"}
	want := [][2]int{{3, 0}, {5, 1}}
	if got := ExactMatches(ref, hyp); !slices.Equal(got, want) {
		t.Fatalf("matches = %v, want %v", got, want)
	}
}

func TestExactMatchesHandlesLongIdentityAndLocalizedEdits(t *testing.T) {
	const wordCount = 20_000
	ref := make([]string, wordCount)
	for i := range ref {
		ref[i] = "word" + strconv.Itoa(i)
	}
	for _, changed := range []int{-1, 0, wordCount / 2} {
		hyp := slices.Clone(ref)
		if changed >= 0 {
			hyp[changed] = "corrected"
		}
		matches := ExactMatches(ref, hyp)
		wantCount := wordCount
		if changed >= 0 {
			wantCount--
		}
		if len(matches) != wantCount {
			t.Fatalf("edit at %d: %d matches, want %d", changed, len(matches), wantCount)
		}
		for i, match := range matches {
			original := i
			if changed >= 0 && i >= changed {
				original++
			}
			if want := [2]int{original, original}; match != want {
				t.Fatalf("edit at %d: match %d = %v, want %v", changed, i, match, want)
			}
		}
	}
}

func BenchmarkAlignOperationsLongSequence(b *testing.B) {
	ref, hyp := make([]string, 3_000), make([]string, 3_000)
	for i := range ref {
		ref[i] = strconv.Itoa(i % 137)
		hyp[i] = strconv.Itoa((i + i/400) % 137)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		AlignOperations(ref, hyp)
	}
}

func BenchmarkAlignLongSequence(b *testing.B) {
	ref, hyp := make([]string, 800), make([]string, 800)
	for i := range ref {
		ref[i] = "word"
		hyp[i] = "word"
	}
	hyp[400] = "changed"
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		Align(ref, hyp)
	}
}
