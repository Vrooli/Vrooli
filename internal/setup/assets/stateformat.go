package assets

import (
	"reflect"

	"github.com/vrooli/vrooli/internal/stateformat"
)

// setupAssetsSchemaDigest pins the stored shape of this store's format. The digest is
// derived from the types, so a stored field change moves it. A deliberate change
// must bump the store's write version and re-pin.
const setupAssetsSchemaDigest = "326712145415c7f8b07b6ea9563f27ac461ec5324cb7f4917c0293396bf4d2fe"

// StateFormat describes the setup asset plan, image manifest and receipt shapes. The files live under caller-provided paths and host roots outside the runtime home, so this store declares the contract only.
func StateFormat() (stateformat.Store, error) {
	digest, err := stateformat.DigestTypes(
		reflect.TypeFor[ImageManifest](),
		reflect.TypeFor[Receipt](),
	)
	if err != nil {
		return stateformat.Store{}, err
	}
	return stateformat.Store{
		Name:  "setup-assets",
		Write: 1,
		Reads: []stateformat.Version{1},
		Schemas: map[stateformat.Version]string{
			1: digest,
		},
		Vocabulary: stateformat.CanonicalVocabulary(
			aptPackageManager,
		),
		ContractOnly: true,
	}, nil
}
