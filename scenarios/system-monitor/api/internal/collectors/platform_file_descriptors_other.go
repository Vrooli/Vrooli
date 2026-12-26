//go:build !linux && !darwin

package collectors

func platformFileDescriptorUsage() map[string]interface{} {
	return map[string]interface{}{
		"status": "unsupported", "reason": "system-wide file descriptor counters are Linux-specific",
		"provenance": "platform backend",
	}
}

// Keep the pure Linux counter parser's input contract available to
// platform-independent callers and tests. No filesystem read is performed on
// this platform.
func linuxFileDescriptorPaths() (string, string) {
	return "/proc/sys/fs/file-nr", "/proc/sys/fs/file-max"
}
