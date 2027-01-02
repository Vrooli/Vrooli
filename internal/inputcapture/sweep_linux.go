//go:build linux

package inputcapture

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/vrooli/api-core/retention"
	platform "github.com/vrooli/platform-go"
)

// SweepScenarioCopies covers owners that might never build again. The usual
// capture-time collector only sees copies beside the next build.
func SweepScenarioCopies(root string, apply bool, report func(string, int64)) error {
	root, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	parent := filepath.Join(root, "scenarios")
	if real, err := filepath.EvalSymlinks(parent); err != nil || real != parent {
		return errors.New("expected real scenarios root")
	}
	owners, err := os.ReadDir(parent)
	if err != nil {
		return err
	}
	var failures []error
	for _, owner := range owners {
		if !owner.IsDir() {
			continue
		}
		dir := filepath.Join(parent, owner.Name())
		entries, err := os.ReadDir(dir)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		for _, entry := range entries {
			if !entry.IsDir() || !retention.IsBuildSnapshotTemporaryName(entry.Name()) {
				continue
			}
			path := filepath.Join(dir, entry.Name())
			size, ok, err := sweepFrozen(path, time.Now().Add(-abandonedAfter), apply)
			if err != nil {
				failures = append(failures, fmt.Errorf("%s: %w", path, err))
			}
			if ok {
				report(path, size)
			}
		}
	}
	return errors.Join(failures...)
}

var heldCopy = errors.New("not an idle frozen compiler copy")

func sweepFrozen(path string, cutoff time.Time, apply bool) (int64, bool, error) {
	root, err := os.Lstat(path)
	if err != nil || !root.IsDir() || root.Mode().Perm() != 0555 || !root.ModTime().Before(cutoff) {
		return 0, false, nil
	}
	marker := filepath.Join(path, retention.BuildSnapshotTemporaryMarker)
	info, err := os.Lstat(marker)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0444 || info.Size() != 0 || !info.ModTime().Before(cutoff) {
		return 0, false, nil
	}
	for _, name := range []string{"go.mod", ".go-toolchain", ".module-cache"} {
		item, err := os.Lstat(filepath.Join(path, name))
		if err != nil || (name == "go.mod" && !item.Mode().IsRegular()) || (name != "go.mod" && !item.IsDir()) {
			return 0, false, nil
		}
	}
	f, err := os.Open(marker)
	if err != nil {
		return 0, false, err
	}
	defer f.Close()
	held, err := f.Stat()
	if err != nil || !os.SameFile(info, held) {
		return 0, false, nil
	}
	unlock, err := platform.LockFile(f, true)
	if err != nil {
		return 0, false, nil
	}
	defer unlock()
	mounts, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return 0, false, err
	}
	for _, line := range strings.Split(string(mounts), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 5 {
			continue
		}
		point := strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, "\\").Replace(fields[4])
		if point == path || strings.HasPrefix(point, path+"/") {
			return 0, false, nil
		}
	}
	var total int64
	err = filepath.WalkDir(path, func(p string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		s, e := d.Info()
		if e != nil {
			return e
		}
		st := s.Sys().(*syscall.Stat_t)
		if st.Uid != uint32(os.Getuid()) || st.Dev != root.Sys().(*syscall.Stat_t).Dev || (!s.IsDir() && (!s.Mode().IsRegular() || st.Nlink != 1)) || !s.ModTime().Before(cutoff) || !time.Unix(int64(st.Ctim.Sec), int64(st.Ctim.Nsec)).Before(cutoff) {
			return heldCopy
		}
		total += st.Blocks * 512
		return nil
	})
	if errors.Is(err, heldCopy) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	if inUse(path) {
		return 0, false, nil
	}
	current, err := os.Lstat(path)
	if err != nil || !os.SameFile(root, current) || !current.ModTime().Equal(root.ModTime()) {
		return 0, false, nil
	}
	current, err = os.Lstat(marker)
	if err != nil || !os.SameFile(held, current) {
		return 0, false, nil
	}
	if apply {
		// Linux permits unlink while open. Retain the producer lock through removal.
		if err := removeSnapshot(path, func() {}); err != nil {
			return 0, false, err
		}
	}
	return total, true, nil
}
