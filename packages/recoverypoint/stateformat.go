package recoverypoint

import (
	"reflect"

	"github.com/vrooli/vrooli/internal/stateformat"
)

// recoveryPointSchemaDigest pins the stored shape of this store's format. The digest is
// derived from the types, so a stored field change moves it. A deliberate change
// must bump the store's write version and re-pin.
const recoveryPointSchemaDigest = "00d75c0fb8b4b4cee5aee574dd529d5e4cd0ebc9aa8bd0317e76cd6828a8ec6d"

// StateFormat describes the recovery-point manifest, inventory and artifacts. A recovery point lives in a caller-chosen directory, so this store declares the contract only.
func StateFormat() (stateformat.Store, error) {
	digest, err := stateformat.DigestTypes(
		reflect.TypeFor[Inventory](),
		reflect.TypeFor[Artifact](),
		reflect.TypeFor[FileEntry](),
		reflect.TypeFor[ConsistencyRecord](),
	)
	if err != nil {
		return stateformat.Store{}, err
	}
	return stateformat.Store{
		Name:  "recovery-points",
		Write: 1,
		Reads: []stateformat.Version{1},
		Schemas: map[stateformat.Version]string{
			1: digest,
		},
		Vocabulary: stateformat.CanonicalVocabulary(
			CodeCaptureFailed,
			CodeInvalidArgument,
			CodeProviderUnavailable,
			CodeRecoveryKeyMissing,
			CodeRecoveryPointCorrupt,
			CodeRecoveryPointExists,
			CodeRestoreFailed,
			CodeRestoreTargetNotClean,
			CodeVerifyFailed,
			KindApplication,
			KindFiles,
			KindSQL,
			ModeApplicationHooks,
			ModeDatabaseNative,
			ModeObjectInventory,
			OutcomeFailed,
			OutcomeSucceeded,
			PostureGreenfield,
			PostureGreenfieldWithData,
			PostureProductionEvolution,
			ProviderApplicationHooks,
			ProviderObjectStore,
			ProviderPostgres,
			QuiescenceNotDeclared,
			QuiescenceQuiesced,
			QuiescenceSnapshotSafe,
		),
		ContractOnly: true,
	}, nil
}
