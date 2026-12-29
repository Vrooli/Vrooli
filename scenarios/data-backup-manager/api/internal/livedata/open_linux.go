package livedata

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// OpenFiles lists the files that programs of this user have open. Programs of
// other users do not show theirs.
func OpenFiles() ([]string, error) {
	links, err := filepath.Glob("/proc/[0-9]*/fd/*")
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []string
	for _, link := range links {
		path, err := os.Readlink(link)
		if err != nil || !strings.HasPrefix(path, "/") || seen[path] {
			continue // A program that ended or is not ours, or no file.
		}
		seen[path] = true
		out = append(out, path)
	}
	slices.Sort(out)
	return out, nil
}
