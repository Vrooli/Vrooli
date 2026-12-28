package transcriptmetrics

import "testing"

func TestCompareBackground(t *testing.T) {
	for _, c := range []struct {
		target, background, output string
		want                       BackgroundOverlap
	}{
		{"", "too short", "too short", BackgroundOverlap{}},
		{"Open the gate!", "open the gate now", "open the gate", BackgroundOverlap{Eligible: 1}},
		{"", "Open the gate now.", "open the gate now please OPEN THE GATE", BackgroundOverlap{Eligible: 2, Matched: 2, Covered: 7}},
		{"", "go go go go", "go go go go", BackgroundOverlap{Eligible: 1, Matched: 1, Covered: 4}},
		{"", "go home now", "go home later now", BackgroundOverlap{Eligible: 1}},
	} {
		if got := CompareBackground(c.target, c.background, c.output); got != c.want {
			t.Errorf("%+v got %+v", c, got)
		}
	}
}
