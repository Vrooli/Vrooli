package appinstall

import (
	"reflect"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/appdata"
	"github.com/vrooli/vrooli/internal/stateformat"
	component "github.com/vrooli/vrooli/packages/desktop-component"
)

// addedAppsSchemaDigest pins the stored shape. A stored field change moves it; a
// deliberate change must bump the write version and re-pin.
const addedAppsV1 = "b07ff0b86505f846f544a1cde9aafba10d0ecf7fe777648c534b631d6e56a1cf"

// Version 2 writes desktop ownership and signed launch and footprint
// fields. Versions written by the previous package installer still read.
// Older readers cannot authenticate the new signed shape.
const addedAppsV2 = "8f4351807bc7d7fb34004d7c4c87d1d2aa3890c79741acf6aad99535f0b865af"

// Version 3 also authenticates the empty folders in a release. The field
// is omitted for previous packages, which still verify with their old key.
const addedAppsV3 = "eb4be83e5e5c45e0b44e1f091bcbd9c7747b63aae14103f4b8ce6468fb96707e"

// Version 4 checkpoints the removal inventory so that an interrupted
// deletion cannot silently expand to newly saved content.
const addedAppsV4 = "3990f6af652811871a03de4ee2f9a5c20cd3fd994d0d8b4a33d2c21a6d0b27f8"

// Version 5 records where a third-party release came from, without exposing
// a private path or link. Official releases have no record.
const addedAppsSchemaDigest = "ed3efb17c940a328bc4acbc47a2ffa5819ed8dec4bda87393086d1d7ad227ae2"
const addedAppsVersion = 5

// StateFormat describes the small files beside the releases in the apps folder.
// The releases themselves are signed packages, and a copy of an app's data is
// in that app's own format.
func StateFormat() (stateformat.Store, error) {
	digest, err := stateformat.DigestTypes(
		reflect.TypeFor[repocontract.AppPointer](),
		reflect.TypeFor[appdata.DesktopOwner](),
		reflect.TypeFor[component.SignedEntry](),
		reflect.TypeFor[appdata.Try](),
		reflect.TypeFor[appdata.Copy](),
		reflect.TypeFor[appdata.Swap](),
		reflect.TypeFor[appdata.Carried](),
		reflect.TypeFor[aside](),
		reflect.TypeFor[checked](),
		reflect.TypeFor[releaseFiles](),
		reflect.TypeFor[sourceRecord](),
	)
	if err != nil {
		return stateformat.Store{}, err
	}
	return stateformat.Store{
		Name:    "added-apps",
		Write:   addedAppsVersion,
		Reads:   []stateformat.Version{1, 2, 3, 4, addedAppsVersion},
		Schemas: map[stateformat.Version]string{1: addedAppsV1, 2: addedAppsV2, 3: addedAppsV3, 4: addedAppsV4, addedAppsVersion: digest},
		StatePaths: []string{
			"apps/*/" + repocontract.AppPointerFile,
			"apps/*/" + appdata.DesktopOwnerFile,
			"apps/*/" + appdata.TryFile,
			"apps/*/" + appdata.SwapFile,
			"apps/*/*" + appdata.CopySuffix,
			"apps/*/*" + asideSuffix,
			"apps/" + appdata.CarriedDir + "/*.json",
			"apps/*/*" + entrySuffix,
			"apps/*/*" + checkedSuffix,
			"apps/*/*" + filesSuffix,
			"apps/*/*" + sourceSuffix,
		},
	}, nil
}
