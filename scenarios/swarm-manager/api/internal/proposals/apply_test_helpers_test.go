package proposals

import "slices"

// stringSlicesEqual preserves assertions in the pre-existing dirty apply_test.go
// without keeping a production equality implementation for them.
func stringSlicesEqual(a, b []string) bool {
	return slices.Equal(a, b)
}
