package attribution

import (
	"fmt"
	"strings"
	"testing"
)

func TestSubjectIntegrationFlagsSwappedRateOwnership(t *testing.T) {
	const source = "[1] East Team goes from 10% to 8%, while West Team goes from 14% to 12%."
	const swapped = "West Team goes from 10% to 8%, while East Team goes from 14% to 12% [1]."
	for name, got := range map[string]Finding{
		"current": Current(swapped, source)[0].Finding,
		"draft":   GroundDraft(swapped, []string{source})[0],
	} {
		if got.Supported || !strings.HasPrefix(got.Reason, "Check ") ||
			!strings.Contains(got.Reason, "subject") || !strings.Contains(got.Reason, "source [1]") {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestSubjectIntegrationAllowsReorderedClauses(t *testing.T) {
	const source = "[1] East Team goes from 10% to 8%, while West Team goes from 14% to 12%."
	const reordered = "West Team goes from 14% to 12%, while East Team goes from 10% to 8% [1]."
	if got := Current(reordered, source); len(got) != 0 {
		t.Errorf("current: %+v", got)
	}
	got := GroundDraft(reordered, []string{source})
	if len(got) != 1 || !got[0].Supported {
		t.Errorf("draft: %+v", got)
	}
}

func TestDenseComparisonRequiresReview(t *testing.T) {
	var figures strings.Builder
	figures.WriteString("The report covered figures")
	for i := 1; i <= 600; i++ {
		fmt.Fprintf(&figures, " %d%%", i)
	}
	var densePairs strings.Builder
	densePairs.WriteString("The report covered figures")
	for i := 1; i <= 300; i++ {
		fmt.Fprintf(&densePairs, ", from %d%% to %d%%", i, i+1)
	}
	for name, body := range map[string]string{
		"quantities": figures.String(),
		"pairs":      densePairs.String(),
	} {
		t.Run(name, func(t *testing.T) {
			source := "[1] " + body
			claim := body + " [1]."
			for check, got := range map[string]Finding{
				"current": Current(claim, source)[0].Finding,
				"draft":   GroundDraft(claim, []string{source})[0],
			} {
				if got.Supported || !strings.HasPrefix(got.Reason, "Check ") ||
					!strings.Contains(got.Reason, "too many figures") || !strings.Contains(got.Reason, "source [1]") {
					t.Errorf("%s: %+v", check, got)
				}
			}
		})
	}
}
