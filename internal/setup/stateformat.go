package setup

import (
	"reflect"

	"github.com/vrooli/vrooli/internal/stateformat"
)

// setupStateSchemaDigest pins the stored shape of format 1: the terminal setup
// result and the in-progress setup record. The digest is derived from the
// types, so a stored field change moves it. Additive result fields re-pin the
// digest without changing version 1; breaking contract changes must bump
// SetupResultVersion (and the progress record's Version).
const setupStateSchemaDigest = "2219d60bdc46621f6e178063c3ad2878ab30fb18ef257bdc0446d8d6ee1f7c35"

// setupProgressPathPattern names the in-progress record. Project state is
// scoped by project key, so the directory names are not known at compile time.
// The terminal result is written wherever the caller's ResultPath points, so it
// has no fixed path to declare: its format is versioned here, its location is
// the caller's.
const setupProgressPathPattern = "state/projects/*/setup/active-setup.json"

// StateFormat describes setup state as a versioned store.
//
// The stored vocabulary is the setup status and category set plus the phase
// identities: a prior reader that does not know a category or phase cannot
// interpret a record a candidate writes.
func StateFormat() (stateformat.Store, error) {
	digest, err := stateformat.DigestTypes(
		reflect.TypeFor[SetupResult](),
		reflect.TypeFor[activeSetupState](),
	)
	if err != nil {
		return stateformat.Store{}, err
	}
	return stateformat.Store{
		Name:       "setup-state",
		Write:      1,
		Reads:      []stateformat.Version{1},
		Schemas:    map[stateformat.Version]string{1: digest},
		Vocabulary: setupVocabulary(),
		StatePaths: []string{setupProgressPathPattern},
	}, nil
}

// setupVocabulary is every stored setup value: result statuses, categories,
// readiness statuses and phase identities.
func setupVocabulary() []string {
	return stateformat.CanonicalVocabulary(
		SetupStatusSuccess, SetupStatusDegraded, SetupStatusFailed,
		SetupCategorySuccess, SetupCategoryDegraded, SetupCategoryUnsupportedPlatform,
		SetupCategoryTransientFailure, SetupCategoryInvalidConfiguration,
		SetupCategoryPartialState, SetupCategoryConfigurationPending,
		SetupCategoryRequiredRequirementBlocked,
		ReadinessStatusReady, ReadinessStatusDegraded, ReadinessStatusMissing, ReadinessStatusUnsupported,
		ReadinessSourceInProcess, ReadinessSourceUnavailable,
		string(PhaseValidation), string(PhaseProject), string(PhaseFilesystem),
		string(PhaseResolution), string(PhaseBootstrap), string(PhaseRequirements), string(PhaseGeneratedPackages),
	)
}
