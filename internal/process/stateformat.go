package process

import (
	"reflect"

	"github.com/vrooli/vrooli/internal/stateformat"
)

// processRecordV1SchemaDigest freezes the pre-runtime-generation record shape.
// processRecordV2SchemaDigest pins the additive runtime-generation field.
// Digests are derived from the stored type so every shape change is an explicit
// format decision backed by the v1 downlevel-reader fixture below.
const (
	processRecordV1SchemaDigest = "cf4537cb9c1b5e6642f4202dd2e1286e8b333e34efac84ad300eddcaad61d1b1"
	processRecordV2SchemaDigest = "6184c5d3ba9a1be20a1fb073129d841a42e0e559c0be8c21d76bed46d7649c25"
)

const additiveFromProcessRecords = 1

// processRecordStatePaths name the record families. The member names are one
// directory per scenario and one file per step, neither of which is known when
// the binary is compiled, so they are declared as glob families. The lock files
// that serialise writers are transient and deliberately not snapshotted.
const (
	processRecordPathPattern = "processes/scenarios/*/*.json"
	processPIDSidecarPattern = "processes/scenarios/*/*.pid"
)

// StateFormat describes the per-step process records as a versioned store.
//
// The stored values are the record statuses and launch-reference prefixes, so
// the vocabulary is built from those constants rather than the whole package:
// a new status is a value an older reader must already understand.
func StateFormat() (stateformat.Store, error) {
	digest, err := stateformat.DigestTypes(reflect.TypeFor[Record]())
	if err != nil {
		return stateformat.Store{}, err
	}
	return stateformat.Store{
		Name:         "process-records",
		Write:        2,
		Reads:        []stateformat.Version{1, 2},
		AdditiveFrom: additiveFromProcessRecords,
		Schemas: map[stateformat.Version]string{
			1: processRecordV1SchemaDigest,
			2: digest,
		},
		Vocabulary: stateformat.CanonicalVocabulary(RecordStatusRunning, RecordStatusExitedVerified, launchRefPrefix),
		StatePaths: []string{processRecordPathPattern, processPIDSidecarPattern},
	}, nil
}
