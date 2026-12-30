package inputcapture

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/vrooli/api-core/retention"
	platform "github.com/vrooli/platform-go"
)

// abandonedAfter is far longer than any build. It also protects copies made
// before the producer locked its marker.
const abandonedAfter = 24 * time.Hour

// collectAbandoned removes the copies that stopped builds left in parent. A
// build that is killed cannot remove its own copy, so the next capture beside
// it does. A copy is kept while its producer holds the marker's lock, while a
// process works inside it, or until it is a day old. Failures leave the copy
// for a later capture: collecting never stops a build.
func collectAbandoned(parent string, now time.Time) {
	entries, err := os.ReadDir(parent)
	if err != nil {
		return
	}
	for _, entry := range entries {
		dir := filepath.Join(parent, entry.Name())
		if !entry.IsDir() || !retention.IsBuildSnapshotTemporaryName(dir) {
			continue
		}
		marker := filepath.Join(dir, retention.BuildSnapshotTemporaryMarker)
		info, err := os.Lstat(marker)
		if err != nil || !info.Mode().IsRegular() || info.Size() != 0 || now.Sub(info.ModTime()) < abandonedAfter {
			continue
		}
		hold, err := os.Open(marker)
		if err != nil {
			continue
		}
		unlock, err := platform.LockFile(hold, true)
		if err != nil {
			_ = hold.Close()
			continue
		}
		release := func() {
			unlock()
			_ = hold.Close()
		}
		if inUse(dir) {
			release()
			continue
		}
		_ = removeSnapshot(dir, release)
	}
}

// removeSnapshot removes a frozen copy. The marker goes last, so a removal
// that is interrupted is still recognised and finished later. release gives up
// the hold on the marker, which some systems require before it can be removed.
func removeSnapshot(dir string, release func()) error {
	release = sync.OnceFunc(release)
	defer release()
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, walkErr error) error {
		switch {
		case walkErr != nil:
			return walkErr
		case entry.IsDir():
			return os.Chmod(path, 0o700)
		case entry.Type().IsRegular():
			return os.Chmod(path, 0o600)
		}
		return nil
	})
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.Name() == retention.BuildSnapshotTemporaryMarker {
			continue
		}
		if err := os.RemoveAll(filepath.Join(dir, entry.Name())); err != nil {
			return err
		}
	}
	release()
	return os.RemoveAll(dir)
}
