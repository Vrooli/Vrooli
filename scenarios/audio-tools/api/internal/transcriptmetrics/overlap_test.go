package transcriptmetrics

import "testing"

func TestWordOverlap(t *testing.T) {
	const ref = "a b c d e f g h i j k l m"
	var got WordOverlap
	got.Add(ReferencePath(ref, "d h i j"), ReferencePath(ref, "A, b c d e f h i k l m extra"))
	want := WordOverlap{
		Both: 3, BaselineOnly: 1, RouteOnly: 8, Neither: 1,
		Edge:     Omission{Runs: 2, Words: 6, Matched: 6},
		Interior: Omission{Runs: 1, Words: 3, Matched: 2},
	}
	if got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestOmissionBoundary(t *testing.T) {
	var got WordOverlap
	for _, ref := range []string{"one two", "one two three"} {
		got.Add(ReferencePath(ref, ""), ReferencePath(ref, ref))
	}
	want := WordOverlap{RouteOnly: 5, Edge: Omission{Runs: 1, Words: 3, Matched: 3}}
	if got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestReferencePathMatchesWER(t *testing.T) {
	texts := []string{"", "A", "B", "a b", "a a b", "b b a", "a b a b", "a! a b b"}
	for _, ref := range texts {
		for _, hyp := range texts {
			opts := DefaultNormalizeOptions()
			words := Tokenize(ref, opts)
			edits, ops := AlignOperations(words, Tokenize(hyp, opts))
			path := ReferencePath(ref, hyp)
			if len(path) != len(words) {
				t.Fatal("wrong path length")
			}
			for _, op := range ops {
				if op.ReferenceIndex < 0 {
					continue
				}
				if [...]string{"match", "substitution", "deletion"}[path[op.ReferenceIndex]] != op.Kind {
					t.Fatalf("inconsistent alignment for %q vs %q", ref, hyp)
				}
			}
			var pair WordOverlap
			pair.Add(path, path)
			if pair.Neither != edits.Deletions+edits.Substitutions || pair.Both+pair.Neither != len(words) {
				t.Fatalf("inconsistent self comparison: %+v", pair)
			}
		}
	}
}
