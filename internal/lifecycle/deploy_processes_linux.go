package lifecycle

import (
	"os"
	"path/filepath"
	"strconv"
)

func procRunningExecutables() ([]string, bool) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, false
	}
	var out []string
	for _, entry := range entries {
		if _, err := strconv.Atoi(entry.Name()); err != nil {
			continue
		}
		if exe, err := os.Readlink(filepath.Join("/proc", entry.Name(), "exe")); err == nil {
			out = append(out, exe)
		}
	}
	return out, true
}
