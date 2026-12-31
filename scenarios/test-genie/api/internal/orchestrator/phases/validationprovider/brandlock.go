package validationprovider

import (
	"encoding/json"
	"os"

	"github.com/vrooli/repo-contract-go/brandlock"
	"test-genie/internal/shared"
)

// An offline check covers only the applied release. Preserve the unavailable
// result for the rest of the phase, including the missing maturity assessment.
func scenarioUnavailable(provider Provider, scenario, dir string, cause error) *Result {
	out := unavailable(provider, scenario, cause)
	if provider.Phase != "branding" || dir == "" {
		return out
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return out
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
	if json.Unmarshal(data, &release) == nil && release.Blocking {
		failed := failure(provider, scenario, shared.FailureClassTestFailure, err, "Reapply the approved version in Brand Manager.")
		failed.Observations = append(failed.Observations, out.Observations...)
		failed.Summary.Errors = 1
		return failed
	}
	out.Summary.Warnings++
	out.Observations = append(out.Observations, shared.NewWarningObservation("Offline brand check: "+err.Error()))
	return out
}
