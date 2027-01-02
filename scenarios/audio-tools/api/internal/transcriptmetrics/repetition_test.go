package transcriptmetrics

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestCompareRepetition(t *testing.T) {
	const twice = "Open the gate. OPEN the gate!"
	const thrice = twice + " Open the gate."
	for _, tc := range []struct {
		name, reference, hypothesis string
		want                        *Repetition
	}{
		{"ordinary", "go go", "go go go", nil},
		{"preserved", twice, "open the gate open the gate", &Repetition{ReferencePeak: 2, HypothesisPeak: 2}},
		{"empty", twice, "", &Repetition{ReferencePeak: 2, MissingCopies: 1, MaxMissingCopies: 1}},
		{"invented", "", "go go go go go", &Repetition{HypothesisPeak: 3, ExtraCopies: 2, MaxExtraCopies: 2}},
		{"different phrases", twice, "Close the door. Close the door.", &Repetition{ReferencePeak: 2, HypothesisPeak: 2, MissingCopies: 1, MaxMissingCopies: 1, ExtraCopies: 1, MaxExtraCopies: 1}},
		{"equal peaks mask substitution", thrice, "go go go go go", &Repetition{ReferencePeak: 3, HypothesisPeak: 3, MissingCopies: 4, ExtraCopies: 2, MaxMissingCopies: 2, MaxExtraCopies: 2}},
		{"overlapping windows", thrice, twice, &Repetition{ReferencePeak: 3, HypothesisPeak: 2, MissingCopies: 3, MaxMissingCopies: 1}},
	} {
		t.Run(tc.name, func(t *testing.T) { require.Equal(t, tc.want, CompareRepetition(tc.reference, tc.hypothesis)) })
	}
}
