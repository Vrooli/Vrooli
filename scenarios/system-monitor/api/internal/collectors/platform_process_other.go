//go:build !linux

package collectors

// GetProcessFileDescriptors reports no count where the native backend does not
// expose a compatible process descriptor enumeration.
func GetProcessFileDescriptors(int) int { return 0 }

// totalMemoryKB is unavailable where the Linux /proc/meminfo backend is absent.
func totalMemoryKB() int64 { return 0 }
