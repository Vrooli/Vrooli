package appdata

import (
	"errors"
	"path/filepath"
	"strings"
	"syscall"
)

// SyncDir does nothing here. Windows keeps folder entries in its own journal
// and cannot flush a folder.
func SyncDir(string) error { return nil }

// sameDisk compares the drives. A folder that is a disk of its own beneath
// another drive is only found when it cannot be renamed.
func sameDisk(a, b string) bool {
	return strings.EqualFold(filepath.VolumeName(a), filepath.VolumeName(b))
}

// mayRead and mayChange know nothing here: Windows only tells by trying.
func mayRead(string) error   { return nil }
func mayChange(string) error { return nil }

// otherDisk reports whether a rename failed because it led to another disk.
func otherDisk(err error) bool {
	const notSameDevice = syscall.Errno(17)
	return errors.Is(err, notSameDevice)
}
