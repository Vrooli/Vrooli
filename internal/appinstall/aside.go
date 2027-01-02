package appinstall

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	repocontract "github.com/vrooli/repo-contract-go"
)

// asideSuffix marks a release that a person changed. While the mark is there,
// nothing but that person's own wish deletes the release.
const asideSuffix = ".mine.json"

type aside struct {
	SchemaVersion    int       `json:"schema_version"`
	SetAsideAt       time.Time `json:"set_aside_at"`
	ChangedFileCount int       `json:"changed_file_count"`
}

// leave marks or unmarks a release that is about to stop being the current one.
func (f folder) leave(id string, changed int) error {
	if changed == 0 {
		return removeFile(f.path(id + asideSuffix))
	}
	return writeJSON(f.path(id+asideSuffix), aside{SchemaVersion: storeVersion, SetAsideAt: time.Now().UTC().Truncate(time.Second), ChangedFileCount: changed})
}

// setAside lists the marked releases, the newest first, without the current one.
func (f folder) setAside(current string) ([]SetAside, error) {
	marks, err := filepath.Glob(filepath.Join(f.dir, "*"+asideSuffix))
	if err != nil {
		return nil, err
	}
	var kept []SetAside
	for _, path := range marks {
		id := strings.TrimSuffix(filepath.Base(path), asideSuffix)
		if id == current || !f.has(id) {
			continue
		}
		var mark aside
		if err := readJSON(path, &mark); err != nil {
			return nil, err
		}
		release, err := f.release(id)
		if err != nil {
			return nil, err
		}
		kept = append(kept, SetAside{Release: release.Release, SetAsideAt: mark.SetAsideAt, ChangedFileCount: mark.ChangedFileCount})
	}
	slices.SortFunc(kept, func(a, b SetAside) int { return b.SetAsideAt.Compare(a.SetAsideAt) })
	return kept, nil
}

// has reports whether the release's own folder is here.
func (f folder) has(id string) bool {
	if !repocontract.IsAppRelease(id) {
		return false
	}
	info, err := os.Lstat(f.path(id))
	return err == nil && info.IsDir()
}

// mine is how many files of a release a person changed. A marked release keeps
// its number, and one that is not here has none.
func (f folder) mine(ctx context.Context, id string) (int, error) {
	if !f.has(id) {
		return 0, nil
	}
	var mark aside
	if err := readJSON(f.path(id+asideSuffix), &mark); !errors.Is(err, fs.ErrNotExist) {
		return max(mark.ChangedFileCount, 1), err
	}
	release, err := f.release(id)
	if err != nil {
		return 0, err
	}
	changed, err := f.changedFiles(ctx, release)
	return len(changed), err
}
