//go:build unix

package folders

import (
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
)

func freeOn(dir string) (int64, string, error) {
	var fsys syscall.Statfs_t
	if err := syscall.Statfs(dir, &fsys); err != nil {
		return 0, "", err
	}
	var about syscall.Stat_t
	if err := syscall.Stat(dir, &about); err != nil {
		return 0, "", err
	}
	return int64(fsys.Bavail) * int64(fsys.Bsize), strconv.FormatUint(uint64(about.Dev), 10), nil
}

// usedBy is what a stage already occupies. Its files have their full length
// from the start but take space only as they fill.
func usedBy(dir string) int64 {
	var used int64
	_ = filepath.WalkDir(dir, func(_ string, item fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if info, err := item.Info(); err == nil {
			if about, ok := info.Sys().(*syscall.Stat_t); ok {
				used += int64(about.Blocks) * 512
			}
		}
		return nil
	})
	return used
}

// syncDir makes a rename survive a power cut.
func syncDir(dir string) {
	if file, err := os.Open(dir); err == nil {
		_ = file.Sync()
		_ = file.Close()
	}
}
