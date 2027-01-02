package certification

import "strings"

// Tier names the lifecycle scope an evidence requirement answers. The matrix
// stays one authority; tiers partition its cells so fast release updates do
// not invalidate periodic platform qualification evidence or live destination
// observations.
type Tier string

const (
	// TierPlatformQualification covers engine, transport, fixture and
	// platform-wide contracts. It is re-run when the platform, engine or
	// certification matrix changes, not on every application release.
	TierPlatformQualification Tier = "platform_qualification"
	// TierReleaseValidation is the small per-candidate gate: release identity,
	// activation, rollback, edge/readiness and recovery proof bound to the
	// exact release, configuration and closure digests.
	TierReleaseValidation Tier = "release_validation"
	// TierDestinationValidation is evaluated from live per-target observation
	// (active pointer, health, DNS binding, certificate, recovery point). It is
	// not a matrix cell and is never satisfied by package receipts alone.
	TierDestinationValidation Tier = "destination_validation"
)

// ReleaseValidationCases is the canonical set of matrix cases required for
// each candidate release. It is shared by tiered readiness and the governed
// publication capability profile so the two cannot drift.
var ReleaseValidationCases = []string{
	"RELEASE-07", "RELEASE-08",
	"EDGE-07", "EDGE-08",
	"GOV-01", "GOV-02", "GOV-03", "GOV-04", "GOV-05", "GOV-06", "GOV-07", "GOV-08",
	"RUN-03", "RUN-04", "RUN-05",
	"DATA-04", "DATA-05",
}

// TierForCase classifies one matrix case. Destination validation is live
// observation and owns no static matrix case.
func TierForCase(caseID string) Tier {
	for _, id := range ReleaseValidationCases {
		if strings.EqualFold(strings.TrimSpace(caseID), id) {
			return TierReleaseValidation
		}
	}
	return TierPlatformQualification
}

// ValidTier reports whether a query value names a matrix-backed tier.
func ValidTier(value string) (Tier, bool) {
	switch Tier(strings.TrimSpace(value)) {
	case TierPlatformQualification:
		return TierPlatformQualification, true
	case TierReleaseValidation:
		return TierReleaseValidation, true
	case TierDestinationValidation:
		return TierDestinationValidation, true
	default:
		return "", false
	}
}

// RequiredCellsForTier returns the required matrix cells in tier order.
// Destination validation is live observation, so it returns no matrix cells.
func RequiredCellsForTier(m *Matrix, tier Tier) []CellID {
	all := m.RequiredCells()
	if tier == TierDestinationValidation {
		return nil
	}
	filtered := make([]CellID, 0, len(all))
	for _, cell := range all {
		if TierForCase(cell.CaseID) == tier {
			filtered = append(filtered, cell)
		}
	}
	return filtered
}
