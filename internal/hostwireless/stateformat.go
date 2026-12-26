package hostwireless

import (
	"fmt"
	"reflect"

	"github.com/vrooli/vrooli/internal/sourcecontract"
	"github.com/vrooli/vrooli/internal/stateformat"
	mt7927source "github.com/vrooli/vrooli/internal/tools/mt7927-source"
)

// StateFormat describes the wireless owner.
//
// It is External: the authoritative bytes are the native journal under
// /var/lib/vrooli/host-wireless (root-owned) and the published artifact
// bundles, none of which the root transition may read or restore. Claiming
// ContractOnly would say the owner keeps no state; claiming runtime-home paths
// would promise a recovery the transition cannot perform. External keeps the
// full compatibility gate and reports the boundary truthfully.
//
// The digest composes three independent things: the record shapes, the embedded
// recipe identities that select what an artifact means, and the frozen source of
// the code that recomputes those identities. The source is necessary because an
// older image does not merely decode the journal — it recomputes identity from
// it, so an algorithm change is a compatibility break even when every field is
// unchanged.
func StateFormat() (stateformat.Store, error) {
	contract, ok := sourcecontract.Frozen("host-wireless")
	if !ok {
		return stateformat.Store{}, fmt.Errorf("host-wireless has no frozen source contract")
	}
	if !contract.Valid() {
		return stateformat.Store{}, sourcecontract.Incomplete(contract)
	}
	shapes, err := stateformat.DigestTypes(storedWirelessTypes()...)
	if err != nil {
		return stateformat.Store{}, err
	}
	facts, err := stateformat.DigestSchema(wirelessStateFacts())
	if err != nil {
		return stateformat.Store{}, err
	}
	return stateformat.Store{
		Name:  "host-wireless",
		Write: 1,
		Reads: []stateformat.Version{1},
		Schemas: map[stateformat.Version]string{
			1: stateformat.ComposeDigest(shapes, facts, contract.Digest),
		},
		// No vocabulary: the frozen source digest binds every literal the
		// journal interprets, which is strictly stronger than an enumerated
		// value list. A partial list here would invite a reader to trust it.
		External: true,
	}, nil
}

// storedWirelessTypes is every record shape the journal and receipts carry.
func storedWirelessTypes() []reflect.Type {
	types := []reflect.Type{
		reflect.TypeFor[Receipt](),
		reflect.TypeFor[SignedBundleReceipt](),
		reflect.TypeFor[BluetoothFirmwareQualification](),
		reflect.TypeFor[RecoveryProof](),
	}
	return append(types, wirelessJournalPersistentTypes()...)
}

// wirelessStateFacts selects how the stored bytes are interpreted. Embedded
// recipe identities are facts rather than fields, so a change to one would
// otherwise leave the shape digest unchanged while a prior image recomputed a
// different artifact identity.
func wirelessStateFacts() map[string]any {
	sourceDescriptors := map[string]string{}
	for _, name := range []string{mt7927source.Name, mt7927source.NobleName, mt7927source.ASUSBluetoothName} {
		profile, _ := mt7927source.Lookup(name) // Fixed owner-declared identities.
		sourceDescriptors[name+"@"+profile.Version()] = profile.DescriptorSHA256()
	}
	return map[string]any{
		"artifact_schema_version": 1, "signed_schema_version": 1, "recovery_schema_version": 1, "journal_schema_version": 1, "radio_schema_version": 1,
		"prepared_state": preparedArtifactState, "local_firmware_state": localFirmwareArtifactState, "signed_supplied_method": signedBundleSuppliedMethod, "signed_mok_method": signedBundleMOKMethod,
		"wifi_profile": NobleProfile, "bluetooth_profile": NobleBluetoothProfile, "reviewed_abi": nobleABI,
		"wifi_patch_sha256": digest(nobleDelta), "wifi_recipe_sha256": digest(nobleBuild), "bluetooth_patch_sha256": digest(bluetoothDelta), "bluetooth_recipe_sha256": digest(bluetoothBuild),
		"governed_source_descriptors_sha256": sourceDescriptors,
	}
}
