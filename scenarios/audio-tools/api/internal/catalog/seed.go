package catalog

import (
	_ "embed"
	"encoding/json"
)

// catalogSeed holds every route declaration audio-tools serves: providers,
// models, engines and operations. It is the one catalog seed.
//
//go:embed catalog.seed.json
var catalogSeedJSON []byte

// extractSection narrows the merged catalog seed to one owner's top-level keys
// when the input carries the combined catalog marker. Standalone fixture
// documents pass through unchanged so strict validation tests keep working.
func extractSection(raw []byte, keep ...string) ([]byte, error) {
	var all map[string]json.RawMessage
	if err := json.Unmarshal(raw, &all); err != nil {
		return nil, err
	}
	if _, ok := all["catalog_schema_version"]; !ok {
		return raw, nil
	}
	out := make(map[string]json.RawMessage, len(keep))
	for _, key := range keep {
		if value, ok := all[key]; ok {
			out[key] = value
		}
	}
	return json.Marshal(out)
}

// SeedJSON returns a copy of the embedded catalog seed for generator owners.
func SeedJSON() []byte { return append([]byte(nil), catalogSeedJSON...) }
