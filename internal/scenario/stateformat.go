package scenario

import (
	"reflect"

	"github.com/vrooli/vrooli/internal/stateformat"
)

// scenarioContractSchemaDigest pins the stored shape of this store's format. The digest is
// derived from the types, so a stored field change moves it. A deliberate change
// must bump the store's write version and re-pin.
const scenarioContractSchemaDigest = "072c3f75a5cf2a3dbb205d1507a36340d16436b533ce4853e1df749eaca03a97"

// StateFormat describes the scenario CLI contract a resource manifest carries. The declarations are stored inside resource state, so this store declares the format and vocabulary of a shape it does not own the bytes of.
func StateFormat() (stateformat.Store, error) {
	digest, err := stateformat.DigestTypes(
		reflect.TypeFor[CLIConfig](),
	)
	if err != nil {
		return stateformat.Store{}, err
	}
	return stateformat.Store{
		Name:  "scenario-contract",
		Write: 1,
		Reads: []stateformat.Version{1},
		Schemas: map[stateformat.Version]string{
			1: digest,
		},
		Vocabulary: stateformat.CanonicalVocabulary(
			CLIArtifactLocationSibling,
			CLIDistributionPrebuiltArtifact,
			CLIInvokeInstalledCommand,
			CLIKindGoModule,
			DependencyFreshnessPolicyRebuildOnly,
			DependencyFreshnessPolicyRestartWhenStale,
			DependencyFreshnessPolicyReuseRunning,
			DependencyStartupPolicyIgnore,
			DependencyStartupPolicyMustStart,
			DependencyStartupPolicyTryStart,
			DependencySupervisionPrecedenceRequired,
			DependencySupervisionPrecedenceStartupPolicy,
			authenticationProfileCloudflareAccess,
			authenticationProfileHybrid,
			authenticationProfileLocalReadOnly,
			authenticationProfileNone,
			authenticationProfileScenarioAuthenticator,
			scenarioStatusRunning,
			scenarioStatusUnhealthy,
			string(ModeOff),
			string(ModeWarn),
		),
		ContractOnly: true,
	}, nil
}
