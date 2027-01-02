package builds

import (
	"regexp"
	"slices"

	runs "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/runs"
)

// PhaseFindings is the bounded context offered to a remediation agent. Full
// descriptions, locations and suggested actions stay with Test Genie.
type PhaseFindings struct {
	Errors   int32    `json:"errors"`
	Blockers int32    `json:"blockers"`
	Codes    []string `json:"codes,omitempty"`
}

var findingCode = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*(\.[A-Za-z0-9][A-Za-z0-9_-]*)*$`)

func compactFindings(phases []*runs.PhaseInfo) map[string]PhaseFindings {
	out := map[string]PhaseFindings{}
	for _, phase := range phases {
		if !pauseKey.MatchString(phase.GetName()) {
			continue
		}
		summary := phase.GetFindingsSummary()
		entry := PhaseFindings{
			Errors:   max(0, summary.GetErrors()),
			Blockers: max(0, summary.GetBlockers()),
			Codes:    blockingCodes(phase),
		}
		if entry.Errors > 0 || entry.Blockers > 0 || len(entry.Codes) > 0 {
			out[phase.Name] = entry
		}
	}
	return out
}

func blockingCodes(phase *runs.PhaseInfo) []string {
	var codes []string
	for _, capability := range phase.GetPhasePresentation().GetCapabilities() {
		for _, code := range capability.GetBlockingFindingCodes() {
			if len(code) > 64 || !findingCode.MatchString(code) || slices.Contains(codes, code) {
				continue
			}
			codes = append(codes, code)
			if len(codes) == 12 {
				return codes
			}
		}
	}
	return codes
}
