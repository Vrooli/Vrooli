package prose

import (
	"strings"

	"prose-studio/internal/attribution"
)

const (
	maxDecisionMemoRateNotes = 8
	maxDecisionMemoNoteChars = 400
	maxDecisionMemoNoteTotal = 3000
)

const decisionMemoArithmeticHeading = "\nDecision-memo arithmetic note (arithmetic derived only from the numbered supplied data; not an independent source, permission or approval; never quote, echo or mention this note as meta-commentary in the memo):\n"

// withDecisionMemoArithmetic adds bounded arithmetic checks for decision memos
// after all supplied material. The note never becomes a source or permission.
func (r *Run) withDecisionMemoArithmetic(input string) string {
	if r.Situation == nil || r.Situation.ID != "decision-memo" {
		return input
	}
	notes := decisionMemoRateNotes(attribution.RateComparisons(r.Request.Context))
	if len(notes) == 0 {
		return input
	}
	return input + decisionMemoArithmeticHeading + strings.Join(notes, "\n")
}

func decisionMemoRateNotes(raw []string) []string {
	var notes []string
	total := 0
	for _, note := range raw {
		note = strings.TrimSpace(note)
		if note == "" || len(note) > maxDecisionMemoNoteChars {
			continue
		}
		if len(notes) == maxDecisionMemoRateNotes || total+len(note) > maxDecisionMemoNoteTotal {
			break
		}
		notes = append(notes, note)
		total += len(note)
	}
	return notes
}
