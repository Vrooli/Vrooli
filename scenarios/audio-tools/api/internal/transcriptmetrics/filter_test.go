package transcriptmetrics

import (
	"strings"
	"testing"
)

func TestFilterFloorAllShortSubsequences(t *testing.T) {
	// Check the bound against actually deleting every subset, then scoring WER.
	sequences := [][]string{nil}
	for i := 0; i < 31; i++ {
		for _, word := range []string{"go", "back"} {
			sequences = append(sequences, append(append([]string{}, sequences[i]...), word))
		}
	}
	for _, ref := range sequences {
		for _, hyp := range sequences {
			best := len(ref)
			for bits := 0; bits < 1<<len(hyp); bits++ {
				kept := []string{}
				for i, w := range hyp {
					if bits&(1<<i) != 0 {
						kept = append(kept, w)
					}
				}
				best = min(best, Align(ref, kept).Total())
			}
			if got := FilterFloor(strings.Join(ref, " "), strings.Join(hyp, " ")); got != best {
				t.Fatalf("ref=%v hyp=%v got %d want %d", ref, hyp, got, best)
			}
		}
	}
	if got := FilterFloor("Go BACK!", "go right back"); got != 0 {
		t.Fatalf("normalization mismatch: %d", got)
	}
}
