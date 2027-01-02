package validationprovider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"connectrpc.com/connect"

	"test-genie/internal/shared"

	"github.com/vrooli/repo-contract-go/brandlock"
	"github.com/vrooli/vrooli/packages/proto/architecture/findingid"
	architecturev1 "github.com/vrooli/vrooli/packages/proto/gen/go/architecture/v1"
)

// An offline check covers only the applied release. Preserve the unavailable
// result for the rest of the phase, including the missing maturity assessment.
func scenarioUnavailable(provider Provider, scenario, dir string, cause error) *Result {
	if provider.Phase != "branding" {
		return unavailable(provider, scenario, cause)
	}
	// A live provider rejecting the target or failing to inspect it is not
	// offline. A matching lock cannot stand in for the rejected inspection.
	code := connect.CodeOf(cause)
	if code == connect.CodeDeadlineExceeded || errors.Is(cause, context.DeadlineExceeded) {
		return failure(provider, scenario, shared.FailureClassTimeout, cause, "Check the branding phase timeout and rerun validation.")
	}
	if code == connect.CodeCanceled || errors.Is(cause, context.Canceled) {
		return failure(provider, scenario, shared.FailureClassExecution, cause, "Rerun branding validation if it is still needed.")
	}
	switch code {
	case connect.CodeInvalidArgument, connect.CodeNotFound, connect.CodeFailedPrecondition:
		return failure(provider, scenario, shared.FailureClassMisconfiguration, cause, "Check the scenario directory, service manifest and Brand Manager settings.")
	case connect.CodePermissionDenied, connect.CodeUnauthenticated:
		return failure(provider, scenario, shared.FailureClassMisconfiguration, cause, "Check Brand Manager access for this validation request.")
	case connect.CodeInternal, connect.CodeDataLoss:
		return failure(provider, scenario, shared.FailureClassSystem, cause, "Inspect Brand Manager logs and rerun validation.")
	}
	out := unavailable(provider, scenario, cause)
	if dir == "" {
		return out
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return offlineWarning(out, err)
	}
	defer root.Close()
	data, readErr := root.ReadFile(brandlock.Path)
	err = brandlock.Verify(dir)
	if err == nil {
		if readErr == nil {
			out.Observations = append(out.Observations, shared.NewSuccessObservation("Offline brand check verified all pinned files."))
		}
		return out
	}
	var release brandlock.Release
	if readErr != nil || json.Unmarshal(data, &release) != nil {
		return offlineWarning(out, err)
	}
	// Only the receipt can supply an offline verdict. Retain the actual
	// finding for consumers without inventing a full maturity assessment.
	const remedy = "Review the changed files and reapply the approved version in Brand Manager."
	severity := architecturev1.FindingSeverity_FINDING_SEVERITY_WARNING
	if release.Blocking {
		severity = architecturev1.FindingSeverity_FINDING_SEVERITY_ERROR
		out = failure(provider, scenario, shared.FailureClassTestFailure, err, remedy)
		out.Observations = append(out.Observations, shared.NewInfoObservation(fmt.Sprintf("Checked the pinned release offline because Brand Manager was unavailable: %v", cause)))
		out.Summary.Status = "failed"
		out.Summary.Errors = 1
		out.FindingsSummary = buildFindingsSummary(out.Summary)
	} else {
		offlineWarning(out, err)
	}
	out.Findings = []*architecturev1.ArchitectureFinding{findingid.Stamp(&architecturev1.ArchitectureFinding{
		Scenario: scenario, Source: architecturev1.FindingSource_FINDING_SOURCE_BRANDING, Code: "ver",
		Severity: severity, Locations: []string{brandlock.Path}, Message: err.Error(), Suggestion: remedy,
		FindingClass: architecturev1.FindingClass_FINDING_CLASS_DETERMINISTIC,
	})}
	return out
}

func offlineWarning(out *Result, err error) *Result {
	out.Summary.Warnings++
	out.FindingsSummary = buildFindingsSummary(out.Summary)
	out.Observations = append(out.Observations, shared.NewWarningObservation("Offline brand check: "+err.Error()))
	return out
}
