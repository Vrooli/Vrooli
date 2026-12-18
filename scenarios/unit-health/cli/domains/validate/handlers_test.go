package validate

import (
	"testing"

	"github.com/stretchr/testify/require"
	validationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/unit-health/v1/validation"
)

func TestSplitCSV(t *testing.T) {
	require.Equal(t, []string{"api", "ui"}, splitCSV([]string{"api,ui", "ui"}))
}

func TestFirstFlag(t *testing.T) {
	require.Equal(t, "scenarios/foo", firstFlag([]string{"", "  scenarios/foo  "}))
	require.Equal(t, "", firstFlag(nil))
}

func TestValidationSummaryDoesNotZeroFillMissingCounts(t *testing.T) {
	line := validationSummaryLine(&validationv1.ValidateScenarioResponse{Scenario: "demo", Status: "passed"})
	require.Contains(t, line, "counts unknown (not supplied)")
	require.Contains(t, line, "maturity unknown")
	require.NotContains(t, line, "0 error(s)")
	line = validationSummaryLine(&validationv1.ValidateScenarioResponse{Counts: &validationv1.ValidationCounts{}})
	require.Contains(t, line, "0 error(s)")
}

func TestSuppressedFindingLinesKeepTotalsAndExceptionDetails(t *testing.T) {
	lines := suppressedFindingLinesWithRecommendations([]*validationv1.ValidationFinding{{Code: "RULE", Severity: "error", SuppressionReasons: []*validationv1.SuppressionReason{{Reason: "migration", Owner: "team", Evidence: "record-1", ExpiresAt: "2027-01-01", Revisit: "release"}}}}, nil)
	require.Contains(t, lines[0], "Suppressed findings: 1")
	require.Contains(t, lines[0], "not resolved")
	require.Contains(t, lines[len(lines)-1], `reason="migration" owner="team" evidence="record-1" expires_at="2027-01-01" revisit="release"`)
	require.Contains(t, suppressedFindingLinesWithRecommendations([]*validationv1.ValidationFinding{{Code: "old"}}, nil), "  exception details: unknown (not supplied by historical response)")
}

func TestFindingLinesIncludesPolicyEvidence(t *testing.T) {
	lines := findingLinesWithRecommendations([]*validationv1.ValidationFinding{{
		Severity:      "error",
		Code:          "UNIT_POLICY_PROJECTION_DRIFT",
		FilePath:      "ui/vite.config.ts",
		Message:       "Native test configuration drifts from the unit policy profile.",
		Evidence:      "coverage.thresholds.lines=70",
		Expected:      "coverage thresholds >= 85",
		Observed:      "coverage thresholds below policy",
		WhyItMatters:  "Template policy cannot be trusted when native config is weaker.",
		Remediation:   "Restore V8 coverage thresholds to the policy baseline.",
		SourceCommand: "unit-health validate scenario demo --json",
	}}, nil)

	require.Equal(t, []string{
		"[error] UNIT_POLICY_PROJECTION_DRIFT ui/vite.config.ts: Native test configuration drifts from the unit policy profile.",
		"  evidence: coverage.thresholds.lines=70",
		"  expected: coverage thresholds >= 85",
		"  observed: coverage thresholds below policy",
		"  why: Template policy cannot be trusted when native config is weaker.",
		"  remediation: Restore V8 coverage thresholds to the policy baseline.",
		"  source: unit-health validate scenario demo --json",
	}, lines)
}

func TestFindingDetailLinesOmitsEmptyFields(t *testing.T) {
	lines := findingDetailLines(&validationv1.ValidationFinding{
		Evidence: "role=cli",
		Expected: "Code Facts observes the cli role.",
	})

	require.Equal(t, []string{
		"evidence: role=cli",
		"expected: Code Facts observes the cli role.",
	}, lines)
}

func TestProjectionLinesShowsPolicyNativeAndRemediation(t *testing.T) {
	lines := projectionLines([]*validationv1.ProjectionCheck{{
		Status:      "drift",
		WorkspaceId: "ui",
		Key:         "coverage.threshold.lines",
		Owner:       "vite.config.ts test.coverage.thresholds",
		FilePath:    "ui/vite.config.ts",
		PolicyValue: "85",
		NativeValue: "70",
		Remediation: "Restore the lines threshold.",
	}})

	require.Equal(t, []string{
		"Unit infrastructure projections (1):",
		"  • [drift] ui coverage.threshold.lines (vite.config.ts test.coverage.thresholds)",
		"    file: ui/vite.config.ts",
		"    policy: 85",
		"    native: 70",
		"    remediation: Restore the lines threshold.",
	}, lines)
}

func TestCoverageLinesRollsUpWorkspaceCoverageWithoutChangingTheObservedDenominator(t *testing.T) {
	// A live Unit Health CLI execution reported the Network Manager workspace at
	// 61/408 statements across 21 files (14.95%, 75% threshold). Preserve the
	// roll-up contract: individual targets combine before percentage rounding.
	lines := coverageLines([]*validationv1.CoverageTarget{
		{SurfaceId: "cli", CoveredLines: 39, TotalLines: 260, Threshold: 75},
		{SurfaceId: "cli", CoveredLines: 22, TotalLines: 148, Threshold: 75},
	})

	require.Equal(t, []string{
		"Coverage (2 file target(s)):",
		"  • cli: 15.0% (61/408 units), threshold 75%",
	}, lines)
}
