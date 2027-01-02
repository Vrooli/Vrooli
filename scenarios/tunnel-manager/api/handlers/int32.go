// Package handlers holds conversions shared by the Connect response adapters.
package handlers

import "math"

// Int32 preserves representable values and saturates at the protobuf limits.
// A large host counter must never wrap into a smaller or negative reading.
func Int32(value int) int32 {
	if value > math.MaxInt32 {
		return math.MaxInt32
	}
	if value < math.MinInt32 {
		return math.MinInt32
	}
	return int32(value)
}
