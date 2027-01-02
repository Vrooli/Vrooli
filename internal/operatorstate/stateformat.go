package operatorstate

import (
	"reflect"

	"github.com/vrooli/vrooli/internal/stateformat"
)

// operatorStateSchemaDigest pins the stored shape of this store's format. The digest is
// derived from the types, so a stored field change moves it. A deliberate change
// must bump the store's write version and re-pin.
const operatorStateSchemaDigestV1 = "b286678103fd8235423c3ccb556e37e958c1a25b59ec708eea36922d3d19ac36"
const operatorStateSchemaDigestV2 = "c88aec15a907d9a8d3f3ec34de1a45d555bc584c970b4770fa6fcddfad69df66"

// v3 is what the last vrooli that writes v3 declares for itself (`vrooli version
// --state-format`), so that both programs mean the same by it.
const operatorStateSchemaDigestV3 = "4b743d77385d94a9e0da0364e69a60fcc292e5bea7080fa5368dcad9121e21fd"

// v4 replaces core, scenarios.enabled and scenarios.auto_restart with one mode
// for each app in a section of its own, adds the shared clock's jobs, and
// records the one move between the two. A v3 writer keeps these three, because it
// keeps sections it does not know. The draft, session, profile and
// acknowledgement of the old setup are gone, because nothing writes them. v3
// documents stay readable, and the move keeps a copy of one beside it.
const operatorStateSchemaDigest = "a394357c73cefdd2d17c2e661bc534bd7807d268440c2d253f9d3687db56290b"

// StateFormat describes the operator-state document. Its root is chosen from the platform storage roots (~/.local/state by default), outside the runtime home, so this store declares the contract only.
func StateFormat() (stateformat.Store, error) {
	digest, err := stateformat.DigestTypes(
		reflect.TypeFor[Document](),
	)
	if err != nil {
		return stateformat.Store{}, err
	}
	return stateformat.Store{
		Name:  "operator-state",
		Write: 4,
		Reads: []stateformat.Version{1, 2, 3, 4},
		Schemas: map[stateformat.Version]string{
			1: operatorStateSchemaDigestV1,
			2: operatorStateSchemaDigestV2,
			3: operatorStateSchemaDigestV3,
			4: digest,
		},
		Vocabulary: stateformat.CanonicalVocabulary(
			ResourceSourceManaged,
			ResourceSourceHost,
			AccelPreferenceAuto,
			AccelPreferenceForceCPU,
			AccelPreferencePreferGPU,
			SchemaPath,
			string(ModeAlwaysOn),
			string(ModePutAway),
			string(ModeWhenNeeded),
			afterModesFile,
			appsField,
			asideTimeLayout,
			beforeModesFile,
			modesMoveField,
			olderCoreField,
			clockTimeLayout,
			completionField,
			StateFile,
			capacityPostureBalanced,
			capacityPostureMinimal,
			capacityPostureResponsive,
			capacityPostureThroughput,
			documentVersion,
			hostWorkloadPostureVrooliOnly,
			HostWorkloadPostureWholeHost,
			permissionReceiptField,
			permissionReceiptOutcomeUpdated,
			trustPostureHosted,
			trustPosturePersonal,
			trustPostureShared,
			updateControlGuard,
			updateControlObserve,
			updateControlOwn,
		),
		ContractOnly: true,
	}, nil
}
