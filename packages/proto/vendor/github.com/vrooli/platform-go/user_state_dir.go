package platform

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// ResolveUserStateDir returns the canonical per-user state root for one
// application namespace. Unix targets honor XDG_STATE_HOME and fall back to
// $HOME/.local/state; Windows honors LOCALAPPDATA and falls back to
// $HOME/AppData/Local. It is a pure function over its inputs and never creates
// directories, so callers can resolve defaults before deciding whether to
// provision them.
func ResolveUserStateDir(goos, home string, lookup func(string) string, segments ...string) string {
	if lookup == nil {
		lookup = os.Getenv
	}
	base := ""
	if strings.EqualFold(strings.TrimSpace(goos), "windows") {
		base = strings.TrimSpace(lookup("LOCALAPPDATA"))
		if base == "" {
			base = filepath.Join(home, "AppData", "Local")
		}
	} else {
		base = strings.TrimSpace(lookup("XDG_STATE_HOME"))
		if base == "" {
			base = filepath.Join(home, ".local", "state")
		}
	}
	parts := make([]string, 0, len(segments)+1)
	parts = append(parts, base)
	parts = append(parts, segments...)
	return filepath.Join(parts...)
}

// UserStateDir resolves the canonical per-user state directory for the current
// host and application segments.
func UserStateDir(segments ...string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return ResolveUserStateDir(runtime.GOOS, home, os.Getenv, segments...), nil
}
