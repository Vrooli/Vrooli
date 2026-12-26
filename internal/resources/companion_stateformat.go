package resources

import (
	"reflect"

	"github.com/vrooli/vrooli/internal/stateformat"
)

// companionStateSchemaDigest pins the stored shape of a companion PID record.
// A deliberate change must bump the store's write version and re-pin.
const companionStateSchemaDigest = "5291865d1e19d0a3500cd82e0556a0d175de85079f9b6406f2190709f132243b"

// companionPIDPattern is the companion PID family. One directory per resource
// and one file per companion, neither known when the binary is compiled.
const companionPIDPattern = "processes/resources/*/*.pid"

// companionPIDRecord documents the on-disk form: a decimal PID and a newline.
type companionPIDRecord struct {
	PID int `json:"pid"`
}

// CompanionStateFormat describes companion PID records as a versioned store.
//
// The record is one integer, so it carries no vocabulary: any reader can
// consume any PID this writer produces.
func CompanionStateFormat() (stateformat.Store, error) {
	digest, err := stateformat.DigestTypes(reflect.TypeFor[companionPIDRecord]())
	if err != nil {
		return stateformat.Store{}, err
	}
	return stateformat.Store{
		Name:       "companion-state",
		Write:      1,
		Reads:      []stateformat.Version{1},
		Schemas:    map[stateformat.Version]string{1: digest},
		StatePaths: []string{companionPIDPattern},
	}, nil
}
