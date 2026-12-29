package pipeline

import (
	"fmt"

	"scenario-to-desktop-api/generation"
	apperrors "scenario-to-desktop-api/shared/errors"

	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
)

// LicenseProvenanceChecker is implemented by the real scenario analyzer. Test
// doubles that do not analyze scenario files are not forced to invent terms.
type LicenseProvenanceChecker interface {
	LicenseProvenanceForScenario(scenarioName string) (*generation.LicenseProvenance, error)
}

// licenseTermsRequired is true only for public production, signing,
// publication, delivery or approval flows. Private unsigned previews remain
// allowed and are reported separately.
func licenseTermsRequired(config *PipelineConfig) bool {
	if config == nil {
		return false
	}
	if config.Publish || config.DeployConfig != nil || config.ArtifactTrustMode == resourcedeployment.ArtifactTrustProduction {
		return true
	}
	return config.Sign != nil && *config.Sign
}

func licenseProvenanceFailure(provenance *generation.LicenseProvenance) string {
	if provenance == nil {
		return "publisher license provenance is unavailable"
	}
	reason := provenance.Reason
	if reason == "" {
		reason = "explicit publisher license declarations and scenario LICENSE are not matched"
	}
	return fmt.Sprintf("publisher license provenance is %s: %s", provenance.Status, reason)
}

func requireMatchedLicenseTerms(config *PipelineConfig, provenance *generation.LicenseProvenance) *apperrors.DomainError {
	if provenance.Matched() || !licenseTermsRequired(config) {
		return nil
	}
	return apperrors.New(apperrors.CodeValidation, licenseProvenanceFailure(provenance)).
		WithRecovery(apperrors.RecoveryFixInput, "Record one explicit publisher license declaration and the complete scenario LICENSE before signing, publishing, or release qualification.")
}
