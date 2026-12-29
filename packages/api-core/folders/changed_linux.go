package folders

import (
	"io/fs"
	"syscall"
	"time"
)

// changedAt is when the system last saw a file's contents or properties
// change.
func changedAt(info fs.FileInfo) (time.Time, bool) {
	about, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return time.Time{}, false
	}
	return time.Unix(about.Ctim.Unix()), true
}
