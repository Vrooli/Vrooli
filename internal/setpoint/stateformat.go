package setpoint

import (
	"reflect"

	"github.com/vrooli/vrooli/internal/stateformat"
)

// sustainObservationSchemaDigest pins the stored shape of one first-observation
// file. The digest is derived from the type, so a stored field change moves it.
// A deliberate change must bump the version and re-pin.
const sustainObservationSchemaDigest = "9e2f001b173c4be5818616205bcddcbc48534ccb1ddbd749fe2d23895af34f8f"

// sustainObservationPattern names the per-name observation files. FileState is
// created with Dir = the runtime-home state directory and Prefix
// "emergency-watchdog.", so the member names are produced at runtime.
const sustainObservationPattern = "state/emergency-watchdog.*"

// StateFormat describes the sustain-window observations as a versioned store.
//
// Each file holds one timestamp and nothing else, so there is no vocabulary:
// any reader can consume any value this writer produces.
func StateFormat() (stateformat.Store, error) {
	digest, err := stateformat.DigestTypes(reflect.TypeFor[fileObservation]())
	if err != nil {
		return stateformat.Store{}, err
	}
	return stateformat.Store{
		Name:       "sustain-observations",
		Write:      1,
		Reads:      []stateformat.Version{1},
		Schemas:    map[stateformat.Version]string{1: digest},
		StatePaths: []string{sustainObservationPattern},
	}, nil
}
