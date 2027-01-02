package applist

import (
	"reflect"

	"github.com/vrooli/vrooli/internal/stateformat"
)

// keptListSchemaDigest pins the stored shape. A stored field change moves it; a
// deliberate change must bump the write version and re-pin.
const keptListSchemaDigest = "07a3eb5f4eb57b0ecd2b9fe33ebc88e7eebef6907f5c9f66d1e5f0193f7d51eb"

// StateFormat describes the kept app list. Losing the file costs one download.
func StateFormat() (stateformat.Store, error) {
	digest, err := stateformat.DigestTypes(reflect.TypeFor[kept]())
	if err != nil {
		return stateformat.Store{}, err
	}
	return stateformat.Store{
		Name:       "app-list",
		Write:      keptVersion,
		Reads:      []stateformat.Version{keptVersion},
		Schemas:    map[stateformat.Version]string{keptVersion: digest},
		StatePaths: []string{"state/" + keptFile},
	}, nil
}
