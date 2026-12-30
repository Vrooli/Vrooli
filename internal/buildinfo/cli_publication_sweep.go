//go:build linux

package buildinfo

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// SweepLocalCLIPublicationCopies handles only the private CLI build directories.
// WriteOwnedFileAtomicStreamLocked creates a numeric .vrooli-owned- file and
// unlinks it on return. A process killed mid-copy never runs that defer.
// The same lock as publication and recovery fences cleanup, and any outstanding
// journal takes precedence. Installations and reviewed bundles are out of scope.
func SweepLocalCLIPublicationCopies(dir string, now time.Time, report func(string)) error {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	root := dir
	if numericTail(filepath.Base(dir), ".cli-env-") {
		root = filepath.Dir(dir)
	}
	if filepath.Base(root) != "build" || filepath.Base(filepath.Dir(root)) != ".vrooli" {
		return nil
	}
	if real, err := filepath.EvalSymlinks(dir); err != nil || real != dir {
		return nil
	}
	dest := filepath.Join(dir, "vrooli")
	live, err := os.Lstat(dest)
	if err != nil || !live.Mode().IsRegular() {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	unlock, err := acquireBundlePublicationLock(ctx, dest)
	if errors.Is(err, context.DeadlineExceeded) {
		return nil
	}
	if err != nil {
		return err
	}
	defer unlock()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".journal") {
			return nil
		}
	}
	var failures []error
	for _, e := range entries {
		if !numericTail(e.Name(), ".vrooli-owned-") || !e.Type().IsRegular() {
			continue
		}
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 || !info.ModTime().Before(now.Add(-2*time.Hour)) || os.SameFile(info, live) {
			continue
		}
		stat, ok := info.Sys().(*syscall.Stat_t)
		if !ok || stat.Nlink != 1 || stat.Uid != uint32(os.Getuid()) {
			continue
		}
		path := filepath.Join(dir, e.Name())
		// Only native executable copies, never receipts, fingerprints or notes.
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		var header [4]byte
		_, err = f.ReadAt(header[:], 0)
		f.Close()
		if err != nil || string(header[:]) != "\x7fELF" {
			continue
		}
		current, err := os.Lstat(path)
		if err != nil || !os.SameFile(info, current) || !info.ModTime().Equal(current.ModTime()) || info.Size() != current.Size() {
			continue
		}
		if err := os.Remove(path); err != nil {
			failures = append(failures, err)
		} else if report != nil {
			report(path)
		}
	}
	return errors.Join(failures...)
}

func numericTail(name, prefix string) bool {
	suffix, ok := strings.CutPrefix(name, prefix)
	return ok && suffix != "" && strings.Trim(suffix, "0123456789") == ""
}
