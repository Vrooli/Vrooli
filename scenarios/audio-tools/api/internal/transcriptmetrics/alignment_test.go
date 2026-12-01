package transcriptmetrics

import (
	"slices"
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
	for _, ref := range sequences {
		for _, hyp := range sequences {
			want := alignPath(ref, hyp, false).counts
			if got := Align(ref, hyp); got != want {
				t.Fatalf("Align(%v, %v) = %+v, matrix = %+v", ref, hyp, got, want)
			}
		}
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
