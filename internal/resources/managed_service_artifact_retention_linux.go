//go:build linux

package resources

import (
	"os"
	"path/filepath"
	"strings"
)

// scanArtifactVersionsInUse reads /proc for processes whose executable or
// working directory lies beneath root/<version>/.
func scanArtifactVersionsInUse(root string) map[string]bool {
	inUse := map[string]bool{}
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return inUse
	}
	prefix := filepath.Clean(root) + string(filepath.Separator)
	for _, entry := range entries {
		if !entry.IsDir() || strings.TrimLeft(entry.Name(), "0123456789") != "" {
			continue
		}
		for _, link := range []string{"exe", "cwd"} {
			target, err := os.Readlink(filepath.Join("/proc", entry.Name(), link))
			if err != nil {
				continue
			}
			target = strings.TrimSuffix(target, " (deleted)")
			if !strings.HasPrefix(target, prefix) {
				continue
			}
			version, _, _ := strings.Cut(strings.TrimPrefix(target, prefix), string(filepath.Separator))
			if version != "" {
				inUse[version] = true
			}
		}
	}
	return inUse
}
