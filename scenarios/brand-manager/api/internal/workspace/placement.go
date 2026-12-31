package workspace

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Serialize snapshots with folder commits, including the interval between
// writing an immutable approval and updating its Connect index.
var writes sync.RWMutex

func WithSnapshot(fn func() error) error {
	writes.Lock()
	defer writes.Unlock()
	return fn()
}

const placementFile = "library-control/active.json"

func placedRoot(anchor string) (string, error) {
	placement, err := read(filepath.Join(anchor, placementFile))
	if errors.Is(err, fs.ErrNotExist) {
		return anchor, nil
	}
	if err != nil {
		return "", err
	}
	path := str(placement, "path")
	if !filepath.IsAbs(path) {
		return "", fs.ErrInvalid
	}
	// An unavailable external volume must not create an empty library.
	if _, err = os.Stat(filepath.Join(path, "index.db")); err != nil {
		return "", err
	}
	return path, nil
}

// ActivatePlacement runs before the pool opens. Root remains stable until
// the next process startup.
func ActivatePlacement(anchor, path string) error {
	if !filepath.IsAbs(path) {
		return fs.ErrInvalid
	}
	return save(filepath.Join(anchor, placementFile), doc{"path": path}, false)
}

// SnapshotIndex includes legacy asset metadata and candidate provenance.
// A filesystem copy of a live index could omit committed WAL transactions.
func SnapshotIndex(root, dest string) error {
	return bootstrap(filepath.Join(root, "index.db"), dest)
}

func ValidateSnapshot(root string) error {
	settings, err := read(filepath.Join(root, "settings.json"))
	if err == nil {
		if err = validateSettings(settings); err != nil {
			return err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	if _, err := read(filepath.Join(root, "studies.json")); err != nil {
		return err
	}
	dirs, err := os.ReadDir(filepath.Join(root, "brands"))
	if err != nil {
		return err
	}
	for _, dir := range dirs {
		if !dir.IsDir() || !validID.MatchString(dir.Name()) {
			return fs.ErrInvalid
		}
		if err := validateBrandFolder(filepath.Join(root, "brands", dir.Name())); err != nil {
			return err
		}
	}
	return nil
}

// ExpireArchivedDrafts is called only after a verified nightly archive. A
// missing timestamp or a versions folder always protects a record.
func ExpireArchivedDrafts(root string, before time.Time) error {
	return WithSnapshot(func() error {
		entries, err := os.ReadDir(filepath.Join(root, "brands"))
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if !entry.IsDir() || !validID.MatchString(entry.Name()) {
				continue
			}
			dir := filepath.Join(root, "brands", entry.Name())
			if err := expireDraft(dir, before); err != nil {
				return err
			}

		}
		return nil
	})
}

func validateBrandFolder(folder string) error {
	b, err := read(filepath.Join(folder, "brand.json"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	pending, _, err := pendingChange(folder)
	if err != nil {
		return err
	}
	if b == nil {
		if pending != nil {
			return nil
		}
		return fs.ErrInvalid
	}
	if err = validateBrand(filepath.Base(folder), b); err != nil {
		return err
	}
	for n := 1; n <= number(b["ver"]); n++ {
		version, err := read(versionFile(folder, n))
		if err != nil || number(version["ver"]) != n {
			return fs.ErrInvalid
		}
	}
	return nil
}

func expireDraft(dir string, before time.Time) error {
	b, err := read(filepath.Join(dir, "brand.json"))
	if err != nil {
		return err
	}
	if b["archived"] != true || number(b["ver"]) != 0 {
		return nil
	}
	at, err := time.Parse(time.RFC3339, str(b, "archivedAt"))
	if err != nil || !at.Before(before) {
		return nil
	}
	if _, err = os.Lstat(filepath.Join(dir, "versions")); !errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if _, err = os.Lstat(filepath.Join(dir, "pending.json")); !errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err = os.RemoveAll(dir); err != nil {
		return err
	}
	return nil
}
