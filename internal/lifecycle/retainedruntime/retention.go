package retainedruntime

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"time"

	platform "github.com/vrooli/platform-go"
)

// Only these stages participate in the lock protocol. A legacy .capture-N may
// still have a live writer, regardless of its age.
const stagePrefix = ".capture-v2-"

var ownedStage = regexp.MustCompile(`^\.capture-v2-([0-9]{1,10}|[a-f0-9]{64})$`)

// Captures can run concurrently, including staged captures outside the
// lifecycle lock. Only an exclusive holder can prove no stage has a writer.
// Keep a stable lock beside the variant so it survives crashes and renames.
func captureLock(scope string, exclusive bool) (func(), error) {
	path := filepath.Join(filepath.Dir(scope), "."+filepath.Base(scope)+".capture.lock")
	f, err := platform.OpenLockFile(path, 0600)
	if err != nil {
		return nil, err
	}
	lock := platform.ReadLockFile
	if exclusive {
		lock = platform.LockFile
	}
	unlock, err := lock(f, exclusive)
	if err != nil {
		f.Close()
		return nil, err
	}
	closeLock := func() { unlock(); f.Close() }
	if err := platform.VerifyLockFile(f, path); err != nil {
		closeLock()
		return nil, err
	}
	return closeLock, nil
}

func recoverStages(scope string) error {
	unlock, err := captureLock(scope, true)
	if errors.Is(err, platform.ErrLockUnavailable) {
		return nil
	}
	if err != nil {
		return err
	}
	defer unlock()
	entries, err := os.ReadDir(scope)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() || !ownedStage.MatchString(entry.Name()) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if info.Mode().Perm() != 0700 {
			continue
		}
		if err := removeStage(filepath.Join(scope, entry.Name())); err != nil {
			return err
		}
	}
	return nil
}

// A killed writer may have restored read-only directory permissions before
// dying. Walk parent first and never follow captured links.
func removeStage(path string) error {
	root, err := os.OpenRoot(path)
	if err != nil {
		return err
	}
	err = fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() || name == "." {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.Mode().Perm()&0700 != 0700 {
			return root.Chmod(filepath.FromSlash(name), 0700)
		}
		return nil
	})
	if err = errors.Join(err, root.Close()); err != nil {
		return err
	}
	return os.RemoveAll(path)
}

type retentionPolicy struct {
	Version      int      `json:"version"`
	KeepLatest   int      `json:"keep_latest"`
	ExternalPins []string `json:"external_pins"`
}

// RetainAfterCapture requires the caller's cross-process scenario lock.
// Published IDs can be referenced by external qualification receipts. Only
// scopes explicitly declaring their external pins opt into expiration.
func (s *Store) RetainAfterCapture(ctx context.Context, captured Release, references func() ([]string, error)) error {
	scope, err := s.scope(captured.Scenario, captured.Variant)
	if err != nil {
		return err
	}
	path := filepath.Join(scope, "retention.json")
	if err := realPath(path); err != nil {
		return err
	}
	policyInfo, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !policyInfo.Mode().IsRegular() || policyInfo.Mode().Perm() != 0600 {
		return fmt.Errorf("invalid retention policy mode")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var policy retentionPolicy
	if err := decode(b, &policy); err != nil {
		return err
	}
	if policy.Version != 1 || policy.KeepLatest < 3 || policy.ExternalPins == nil {
		return fmt.Errorf("retention requires version 1, keep_latest >= 3 and explicit external_pins")
	}
	unlock, err := captureLock(scope, true)
	if errors.Is(err, platform.ErrLockUnavailable) {
		return nil
	}
	if err != nil {
		return err
	}
	defer unlock()
	selection, err := s.ReadSelection(captured.Scenario, captured.Variant)
	if err != nil {
		return err
	}
	keep := map[string]bool{captured.ID: true, selection.ReleaseID: true, selection.PreviousReleaseID: true}
	for _, id := range policy.ExternalPins {
		if !ids.MatchString(id) {
			return fmt.Errorf("invalid external release pin")
		}
		keep[id] = true
	}
	entries, err := os.ReadDir(scope)
	if err != nil {
		return err
	}
	var releases []fs.FileInfo
	for _, entry := range entries {
		if !entry.IsDir() || !ids.MatchString(entry.Name()) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		releases = append(releases, info)
	}
	if len(releases) <= policy.KeepLatest {
		return nil
	}
	sort.SliceStable(releases, func(i, j int) bool { return releases[i].ModTime().After(releases[j].ModTime()) })
	refs, err := references()
	if err != nil {
		return err
	}
	for _, id := range refs {
		keep[id] = true
	}
	cutoff := time.Now().Add(-7 * 24 * time.Hour)
	// Bound verification and unlinks on the foreground capture path.
	remaining := 2
	for i := len(releases) - 1; i >= policy.KeepLatest && remaining > 0; i-- {
		info := releases[i]
		id := info.Name()
		if keep[id] || !info.ModTime().Before(cutoff) {
			continue
		}
		if _, err := s.Verify(ctx, captured.Scenario, captured.Variant, id); err != nil {
			return err
		}
		// Verification can take time. A changed policy invalidates this pass.
		latest, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if !os.SameFile(policyInfo, latest) || latest.Mode().Perm() != 0600 {
			return errors.New("retention policy replaced")
		}
		current, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if !bytes.Equal(b, current) {
			return errors.New("retention policy changed")
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		// Atomic withdrawal. Interrupted cleanup is retried by recoverStages.
		stage := filepath.Join(scope, stagePrefix+id)
		if err := os.Rename(filepath.Join(scope, id), stage); err != nil {
			return err
		}
		if err := syncDir(scope); err != nil {
			return err
		}
		if err := removeStage(stage); err != nil {
			return err
		}
		remaining--
	}
	return nil
}
