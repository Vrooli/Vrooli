// Package stringmaps provides focused operations on string-to-string maps
// shared across Test Genie API owners.
package stringmaps

// CloneNonEmpty returns an independent copy of input, or nil when input is
// empty. The nil normalization keeps optional projections compact and matches
// the API's established copy behavior.
func CloneNonEmpty(input map[string]string) map[string]string {
	if len(input) == 0 {
		return nil
	}
	out := make(map[string]string, len(input))
	for key, value := range input {
		out[key] = value
	}
	return out
}
