//go:build windows

package folders

import (
	"io/fs"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

func freeOn(dir string) (int64, string, error) {
	name, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return 0, "", err
	}
	var free uint64
	if err := windows.GetDiskFreeSpaceEx(name, &free, nil, nil); err != nil {
		return 0, "", err
	}
	return int64(free), strings.ToUpper(filepath.VolumeName(dir)), nil
}

// usedBy counts full lengths, because Windows reserves them when a file is
// extended.
func usedBy(dir string) int64 {
	var used int64
	_ = filepath.WalkDir(dir, func(_ string, item fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if info, err := item.Info(); err == nil && info.Mode().IsRegular() {
			used += info.Size()
		}
		return nil
	})
	return used
}

// Windows commits a rename with the volume's own journal.
func syncDir(string) {}
