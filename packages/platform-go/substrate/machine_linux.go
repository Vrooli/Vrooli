//go:build linux

package substrate

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// gpuAdapter identifies the host graphics adapter from the DRM subsystem. The
// PCI vendor file is authoritative when present; a bare /dev/dri node reports
// presence without a vendor rather than guessing one.
func gpuAdapter() GPU {
	matches, _ := filepath.Glob("/sys/class/drm/card[0-9]*/device/vendor")
	for _, path := range matches {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(string(data))) {
		case "0x10de":
			return GPU{Present: true, Vendor: "nvidia"}
		case "0x1002", "0x1022":
			return GPU{Present: true, Vendor: "amd"}
		case "0x8086":
			return GPU{Present: true, Vendor: "intel"}
		}
	}
	if _, err := os.Stat("/dev/dri"); err == nil {
		return GPU{Present: true}
	}
	return GPU{}
}

// totalMemoryBytes reads MemTotal from /proc/meminfo. A container or a
// restricted /proc returns 0 rather than a guess.
func totalMemoryBytes() uint64 {
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(data), "\n") {
		value, ok := strings.CutPrefix(line, "MemTotal:")
		if !ok {
			continue
		}
		fields := strings.Fields(value)
		if len(fields) == 0 {
			return 0
		}
		kb, err := strconv.ParseUint(fields[0], 10, 64)
		if err != nil {
			return 0
		}
		return kb * 1024
	}
	return 0
}
