package report

import (
	"fmt"
	"slices"
	"strings"

	"github.com/vrooli/api-core/textutil"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	execTypes "test-genie/cli/internal/execute"
)

// PhaseEvidence keeps the gate verdict separate from what was actually checked.
// Summary fits a list row. Focus and Remediation are for a detailed scorecard.
type PhaseEvidence struct {
	Summary, Focus, Remediation string
}

// Failed and skipped phases retain their own status cues.
func (e PhaseEvidence) needsReview(status string) bool {
	return e.Summary != "" && (strings.EqualFold(status, "passed") || strings.EqualFold(status, "success"))
}

// ScorecardEvidence uses the persisted presentation even when the run omitted
// observations. Phase totals and capability rollups describe the same evidence.
func ScorecardEvidence(phase execTypes.Phase) PhaseEvidence {
	st := phase.PhasePresentation
	var findings, unknown int32
	var labels []string
	var focus *commonv1.PhaseCapabilityPresentation
	for _, c := range st.GetCapabilities() {
		if c.GetUnknownCount() > 0 {
			unknown += c.GetUnknownCount()
			labels = append(labels, evidenceText(textutil.FirstNonEmpty(c.GetLabel(), c.GetId()), 32))
		}
		for _, f := range c.GetFindings() {
			if f != nil {
				findings += max(1, f.GetCount())
			}
		}
		if c.GetId() == st.GetFocusCapabilityId() && c.GetId() != "" {
			focus = c
		} else if focus == nil && st.GetFocusCapabilityId() == "" && (len(c.GetFindings()) > 0 || c.GetUnknownCount() > 0) {
			focus = c
		}
	}
	if st.GetUnknownCount() > 0 {
		unknown = st.GetUnknownCount()
	}
	parts := findingCounts(phase.FindingsSummary, findings)
	if unknown > 0 {
		line := fmt.Sprintf("%d unknown", unknown)
		if names := topGaps(labels, 2); names != "" {
			line += " [" + names + "]"
		}
		parts = append(parts, line)
	}
	e := PhaseEvidence{Summary: strings.Join(parts, " · ")}
	if f := focusFinding(focus); f != nil {
		e.Focus = evidenceText(textutil.FirstNonEmpty(f.GetMessage(), f.GetTitle(), f.GetCode()), 120)
		// Rollups with multiple locations do not identify which supplied the message.
		if locations := f.GetLocations(); len(locations) == 1 {
			e.Focus += " [" + evidenceText(locations[0], 80) + "]"
		}
		e.Remediation = evidenceText(f.GetRemediation(), 160)
	}
	if e.Focus == "" && focus.GetUnknownCount() > 0 {
		e.Focus = evidenceText(focus.GetCurrentSummary(), 120)
	}
	return e
}

// Provider findings are ordered by code. Prefer an actual blocker for the
// provider-selected capability over alphabetically earlier advice.
func focusFinding(c *commonv1.PhaseCapabilityPresentation) *commonv1.PhasePresentationFinding {
	var first *commonv1.PhasePresentationFinding
	for _, f := range c.GetFindings() {
		if first == nil {
			first = f
		}
		if slices.Contains(c.GetBlockingFindingCodes(), f.GetCode()) {
			return f
		}
	}
	return first
}

func findingCounts(s *execTypes.FindingsSummary, fallback int32) []string {
	var parts []string
	add := func(n int32, noun string) {
		if n <= 0 {
			return
		}
		if n != 1 {
			noun += "s"
		}
		parts = append(parts, fmt.Sprintf("%d %s", n, noun))
	}
	if s != nil {
		add(s.Blockers, "blocker")
		add(s.Errors, "error")
		add(s.Warnings, "warning")
		add(s.Infos, "info finding")
		if s.Total > 0 {
			fallback = s.Total
		}
	}
	// A grouped finding only carries the highest severity in its group.
	// Avoid attributing that severity to every occurrence.
	if len(parts) == 0 {
		add(fallback, "finding")
	}
	return parts
}

func evidenceText(s string, limit int) string {
	runes := []rune(strings.Join(strings.Fields(s), " "))
	if len(runes) > limit {
		return string(runes[:limit-1]) + "…"
	}
	return string(runes)
}
