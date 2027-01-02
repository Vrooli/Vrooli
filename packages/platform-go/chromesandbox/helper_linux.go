// Package chromesandbox locates a system-installed Linux Chrome sandbox
// helper for unprivileged browser launchers. It never changes host policy.
package chromesandbox

import (
	"os"
	"path/filepath"
	"syscall"
)

// Helper returns an approved CHROME_DEVEL_SANDBOX path or an empty string.
// Callers must discard any inherited value. An absent helper leaves Chrome's
// native namespace sandbox available on hosts that support it.
func Helper() string {
	for _, path := range []string{"/opt/google/chrome/chrome-sandbox", "/usr/lib/chromium/chrome-sandbox"} {
		if trusted(path) {
			return path
		}
	}
	return ""
}

func trusted(path string) bool {
	for current := path; ; current = filepath.Dir(current) {
		info, err := os.Lstat(current)
		if err != nil || !safe(info.Mode(), info.Sys().(*syscall.Stat_t).Uid, current == path) {
			return false
		}
		if current == "/" {
			return true
		}
	}
}

func safe(mode os.FileMode, uid uint32, executable bool) bool {
	if uid != 0 || mode.Perm()&0o022 != 0 {
		return false
	}
	if executable {
		return mode.IsRegular() && mode&os.ModeSetuid != 0 && mode&os.ModeSetgid == 0 && mode.Perm()&0o001 != 0
	}
	return mode.IsDir()
}
