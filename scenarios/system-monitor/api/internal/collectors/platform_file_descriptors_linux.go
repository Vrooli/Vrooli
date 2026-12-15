//go:build linux

package collectors

import (
	"os"
	"time"
)

func platformFileDescriptorUsage() map[string]interface{} {
	return linuxFileDescriptorUsage(os.ReadFile, time.Now())
}

func linuxFileDescriptorPaths() (string, string) {
	return "/proc/sys/fs/file-nr", "/proc/sys/fs/file-max"
}
