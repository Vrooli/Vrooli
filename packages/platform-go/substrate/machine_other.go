//go:build !linux

package substrate

// gpuAdapter and totalMemoryBytes are unprobed on this host: an unknown value
// is the zero value, so a launch decision falls back to its portable default
// rather than guessing at a GPU or a memory size it did not measure.
func gpuAdapter() GPU          { return GPU{} }
func totalMemoryBytes() uint64 { return 0 }
