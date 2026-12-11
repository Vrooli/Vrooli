//go:build unix

package sqlitemaintenance

import (
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

// sameFilesystem compares the filesystem devices when both are available.
func sameFilesystem(a, b string) (same, known bool) {
	infoA, errA := os.Stat(a)
	infoB, errB := os.Stat(b)
	if errA != nil || errB != nil {
		return false, false
	}
	statA, okA := infoA.Sys().(*syscall.Stat_t)
	statB, okB := infoB.Sys().(*syscall.Stat_t)
	if !okA || !okB {
		return false, false
	}
	return statA.Dev == statB.Dev, true
}

// sqliteTempDir follows the Unix SQLite VFS search, including its requirement
// that a candidate have write and search permission.
func sqliteTempDir(preferred string) (string, error) {
	for _, dir := range []string{preferred, os.Getenv("SQLITE_TMPDIR"), os.Getenv("TMPDIR"), "/var/tmp", "/usr/tmp", "/tmp", "."} {
		if info, err := os.Stat(dir); err == nil && info.IsDir() && unix.Access(dir, unix.W_OK|unix.X_OK) == nil {
			return dir, nil
		}
	}
	return "", os.ErrPermission
}
