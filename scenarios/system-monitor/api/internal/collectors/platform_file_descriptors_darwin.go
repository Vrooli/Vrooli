//go:build darwin

package collectors

import (
	"time"

	"golang.org/x/sys/unix"
)

// macOS exposes the system-wide open file count and kernel file-table limit
// through sysctl rather than procfs. Both are host handles, matching the
// cross-platform file_descriptors contract.
func platformFileDescriptorUsage() map[string]interface{} {
	const source = "macOS sysctl kern.num_files + kern.maxfiles"
	failed := func(reason string) map[string]interface{} {
		return map[string]interface{}{"status": "failed", "reason": reason, "provenance": source}
	}
	used, err := unix.SysctlUint32("kern.num_files")
	if err != nil {
		return failed("read kern.num_files: " + err.Error())
	}
	maximum, err := unix.SysctlUint32("kern.maxfiles")
	if err != nil {
		return failed("read kern.maxfiles: " + err.Error())
	}
	if maximum == 0 || used > maximum {
		return failed("macOS file handle counts are inconsistent")
	}
	return map[string]interface{}{
		"used": int(used), "max": int(maximum), "percent": float64(used) / float64(maximum) * 100,
		"status": "measured", "reason": "", "provenance": source, "observed_at": time.Now(),
	}
}

// Keep the pure Linux counter parser's input contract available on darwin for
// platform-independent tests; no Linux path is read by the darwin backend.
func linuxFileDescriptorPaths() (string, string) {
	return "/proc/sys/fs/file-nr", "/proc/sys/fs/file-max"
}
