package gocache

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	corestorage "github.com/vrooli/api-core/storage"
)

// processDirs applies the Linux os.UserConfigDir/os.UserCacheDir rules to
// another process's environment.
func processDirs(lookup func(string) string) corestorage.GoDirs {
	xdg := func(key, fallback string) func() (string, error) {
		return func() (string, error) {
			if dir := lookup(key); dir != "" {
				if !filepath.IsAbs(dir) {
					return "", os.ErrInvalid
				}
				return dir, nil
			}
			home := lookup("HOME")
			if home == "" {
				return "", os.ErrNotExist
			}
			return filepath.Join(home, fallback), nil
		}
	}
	return corestorage.GoDirs{Config: xdg("XDG_CONFIG_HOME", ".config"), Cache: xdg("XDG_CACHE_HOME", ".cache")}
}

// supportsCacheProg reports whether a toolchain's go command honours
// GOCACHEPROG without an experiment flag (Go 1.24 and later).
func supportsCacheProg(goVersion string) bool {
	version := strings.TrimPrefix(strings.TrimSpace(goVersion), "devel ")
	version, ok := strings.CutPrefix(version, "go1.")
	if !ok {
		return false
	}
	end := 0
	for end < len(version) && version[end] >= '0' && version[end] <= '9' {
		end++
	}
	minor, err := strconv.Atoi(version[:end])
	return err == nil && minor >= 24
}
