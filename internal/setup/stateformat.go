package setup

import (
	"reflect"

	"github.com/vrooli/vrooli/internal/stateformat"
)

// setupStateV1SchemaDigest freezes the pre-needs_sudo_requirements setup shape.
// setupStateV2SchemaDigest pins the additive needs_sudo_requirements field.
// Digests are derived from the stored type, so every shape change is an explicit
// format decision backed by the v1 downlevel-reader fixture below.
const (
	setupStateV1SchemaDigest = "081d86eccaf9fb50edb305abd180377fd8f6553ef0abacb173e241a8cc280538"
	setupStateV2SchemaDigest = "2219d60bdc46621f6e178063c3ad2878ab30fb18ef257bdc0446d8d6ee1f7c35"
)

// additiveFromSetupState is the oldest format whose reader can consume
// everything this binary writes. SetupResult gained only the optional
// needs_sudo_requirements field, so a v1 reader still decodes v2 records.
const additiveFromSetupState = 1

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
		Name:         "setup-state",
		Write:        2,
		Reads:        []stateformat.Version{1, 2},
		AdditiveFrom: additiveFromSetupState,
		Schemas: map[stateformat.Version]string{
			1: setupStateV1SchemaDigest,
			2: digest,
		},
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
