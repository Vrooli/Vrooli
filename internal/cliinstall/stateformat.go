package cliinstall

import (
	"reflect"

	"github.com/vrooli/vrooli/internal/stateformat"
)

// installationInventoryV2SchemaDigest freezes the inventory shape before the
// legacy uninstall-plan alias was removed. installationInventoryV3SchemaDigest
// freezes the shape after that removal and before retention metadata was
// recorded. installationInventoryV4SchemaDigest pins the current shape; the
// digest is derived from the types, so a stored field change moves it.
const (
	installationInventoryV2SchemaDigest = "d88455499ffe1949b4d1400aff6b3ec1f9877023a54f8c322c02f2db699a74e2"
	installationInventoryV3SchemaDigest = "20586ea3e7812d4dac425a2bfd0430636993cbb2d422cfbb439e965923494f6e"
	installationInventoryV4SchemaDigest = "b1ff16fe8fcaba2fc3fd6f811c86e9194eb6c8a718890cca740a25e20b5b28c3"
)

// installationInventoryWriteVersion is the store's current write format. The
// store bundles records with their own data versions (installRecordVersion,
// planVersion), so this counter versions the store's combined shape instead:
// a bundled type change bumps it and re-pins the digest. Version 4 records
// retained inventory and its sizes on frozen plans while keeping the running
// desktop host path a transient request input. Neither the v2->v3 nor the
// v3->v4 transition is additive: the first removed the legacy alias field and
// the second stops writing running_host_path, which a v3 reader consumed.
const installationInventoryWriteVersion stateformat.Version = 4

// The install record and retained plans live in fixed directories; the
// per-binary sidecars sit beside whatever the manager installed, so they are
// declared as families under the runtime bin directory.
const (
	installationRecordPath   = "state/install-record.json"
	installationPlansPattern = "state/uninstall-plans/*.json"
	installationMetadataGlob = "bin/*.build.meta"
	installationManifestGlob = "bin/*.manifest.json"
)

// StateFormat describes the installation inventory as a versioned store.
//
// The stored vocabulary is the install kind and uninstall entry-kind sets: an
// older reader that does not know one of them cannot interpret a record a
// candidate writes.
func StateFormat() (stateformat.Store, error) {
	digest, err := stateformat.DigestTypes(
		reflect.TypeFor[InstallRecord](),
		reflect.TypeFor[InstallMetadata](),
		reflect.TypeFor[UninstallPlan](),
	)
	if err != nil {
		return stateformat.Store{}, err
	}
	values := []string{string(KindScenario), string(KindResource), managerGoModule, installationGoModule}
	for _, kind := range []InstallEntryKind{
		EntryFile, EntryDirectory, EntryBinary, EntryService, EntryPackage,
		EntryImage, EntryContainer, EntryVolume, EntryNetwork,
	} {
		values = append(values, string(kind))
	}
	return stateformat.Store{
		Name:  "installation-inventory",
		Write: installationInventoryWriteVersion,
		Reads: []stateformat.Version{2, 3, installationInventoryWriteVersion},
		Schemas: map[stateformat.Version]string{
			2:                                 installationInventoryV2SchemaDigest,
			3:                                 installationInventoryV3SchemaDigest,
			installationInventoryWriteVersion: digest,
		},
		Vocabulary: stateformat.CanonicalVocabulary(values...),
		StatePaths: []string{
			installationRecordPath,
			installationPlansPattern,
			installationMetadataGlob,
			installationManifestGlob,
		},
	}, nil
}
