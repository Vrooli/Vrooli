package jsonutil

import "encoding/json"

// MarshalMapToString preserves the attachment convention used by map-based
// context projections: empty maps and values that cannot be encoded produce
// no attachment, while valid maps use compact JSON.
func MarshalMapToString[K comparable, V any](values map[K]V) string {
	if len(values) == 0 {
		return ""
	}
	data, err := json.Marshal(values)
	if err != nil {
		return ""
	}
	return string(data)
}
