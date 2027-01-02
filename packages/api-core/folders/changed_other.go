//go:build !linux

package folders

import (
	"io/fs"
	"time"
)

// changedAt is not known here, so a folder always counts as changed.
func changedAt(fs.FileInfo) (time.Time, bool) { return time.Time{}, false }
