package deployments

import (
	"testing"
	"time"

	internalEvidence "deployment-manager/internal/evidence"

	"github.com/stretchr/testify/require"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
)

// Evaluate hypothetical ledger rows without recording an approval.
func TestDesktopApprovalIsStaleAfterRevalidationOrScopeChange(t *testing.T) {
	target := RequiredTarget{Ramp: internalEvidence.DesktopRamp, Platform: "desktop", DeliveryTargetID: "win-x64", InstallationScope: "current-user"}
	latest := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	after := latest.Add(time.Minute)
	before := latest.Add(-time.Minute)
	coverage := desktopCoverage{
		latest: latest, validationID: validationSetID([]string{"current-run", "all-users-run"}),
		observations: map[RequiredTarget]internalEvidence.Observation{target: {Verdict: &commonv1.TargetVerdict{RunId: "current-run", Disposition: commonv1.Disposition_DISPOSITION_PASSED}}},
	}
	require.Equal(t, coverage.validationID, validationSetID([]string{"all-users-run", "current-run"}))
	for _, row := range []struct {
		name, id string
		date     *time.Time
		want     string
	}{
		{"current", coverage.validationID, &after, ApprovalStatusApproved},
		{"too early", coverage.validationID, &before, ApprovalStatusStale},
		{"undated", coverage.validationID, nil, ApprovalStatusStale},
		{"platform only", "", &after, ApprovalStatusStale},
		{"omitted scope", "current-run", &after, ApprovalStatusStale},
		{"different validation", validationSetID([]string{"replacement-run", "all-users-run"}), &after, ApprovalStatusStale},
	} {
		t.Run(row.name, func(t *testing.T) {
			actual := coverage.assess(target, &DeploymentApproval{ValidationID: row.id, ApprovedAt: row.date, Status: ApprovalStatusApproved})
			require.Equal(t, row.want, actual.ApprovalStatus)
			require.Equal(t, coverage.validationID, actual.ExpectedValidationID)
		})
	}
}
