package agentsession

import (
	"reflect"

	"github.com/vrooli/vrooli/internal/stateformat"
)

// agentSessionSchemaDigest pins the stored shape of this store's format. The digest is
// derived from the types, so a stored field change moves it. A deliberate change
// must bump the store's write version and re-pin.
const agentSessionSchemaDigest = "8e82ad22def093fc6353c0864144bcfb0507a8d375633678211a8e60dd13c455"

// StateFormat describes the agent-session evidence shapes. It owns no file of its own: the evidence is written into run records owned elsewhere, so this store declares its format and its source allow list only.
func StateFormat() (stateformat.Store, error) {
	digest, err := stateformat.DigestTypes(
		reflect.TypeFor[Evidence](),
	)
	if err != nil {
		return stateformat.Store{}, err
	}
	return stateformat.Store{
		Name:  "agent-sessions",
		Write: 1,
		Reads: []stateformat.Version{1},
		Schemas: map[stateformat.Version]string{
			1: digest,
		},
		Vocabulary: stateformat.CanonicalVocabulary(
			KindAgentManagerRun,
			KindDesktopApp,
			KindScenarioInstance,
			KindTerminal,
			KindUnknown,
			KindWebConsoleSession,
			OriginProgrammatic,
			OriginRemote,
			OriginUI,
			OriginUnspecified,
			RunIDSourceIdentityToken,
			RunIDSourceInheritedIdentityToken,
			SourceInferred,
			DecisionKeep,
			DecisionStop,
			OutcomeKept,
			OutcomeOwnerReturns,
			OutcomeWouldStop,
			OwnerAlive,
			OwnerGone,
			OwnerNotApplicable,
			StateAgentless,
			StateGhost,
			StateIdle,
			StateLive,
			StateOrphaned,
			StateUndetermined,
			StateUnrecorded,
			UsageMeasured,
			UsagePartial,
			UsageSourceCgroupV2,
			UsageSourceProcSum,
			UsageUnavailable,
			UsageUnsupported,
		),
		ContractOnly: true,
	}, nil
}
