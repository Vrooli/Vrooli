package components

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"react-component-library/internal/librarywalk"
)

// A version's own tests live outside its version folder, in
// `library/tests/<kind>/<asset>/<version>/`, and import its source by path. A
// draft's tests are therefore written under the draft's name and import
// `versions/<draft>/`; the UI test config runs a folder named like a draft and
// skips an exact-version folder until that release is materialized. Publishing
// replaces the draft folder with the release folder, so without this step the
// tests would be left importing a directory that no longer exists, in a folder
// that no release owns (retention and the cold-release exclusion both key on an
// exact release version).

// DraftTestsDir is the folder, relative to the library root, that holds the
// own tests of one version of an asset.
func DraftTestsDir(c Component, version string) string {
	return filepath.ToSlash(filepath.Join("tests", componentAssetRoot(c), c.Slug, version))
}

// DraftTestFiles lists the files of a draft's own-test folder, relative to
// that folder. An absent folder has none.
func (s *FSContentStore) DraftTestFiles(c Component, draft string) ([]string, error) {
	if err := validateVersionToken(draft); err != nil {
		return nil, err
	}
	return listFilesUnder(filepath.Join(s.root, filepath.FromSlash(DraftTestsDir(c, draft))))
}

func listFilesUnder(dir string) ([]string, error) {
	var files []string
	err := librarywalk.Walk(dir, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			if os.IsNotExist(walkErr) && path == dir {
				return filepath.SkipAll
			}
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		relative, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		files = append(files, filepath.ToSlash(relative))
		return nil
	})
	sort.Strings(files)
	return files, err
}

// AdoptDraftTests moves a draft's own tests to the release folder and points
// their imports at the release's version folder. It is idempotent: a draft with
// no test folder is a no-op, and a release folder that already holds a file of
// the same name refuses the move before anything is written.
func (s *FSContentStore) AdoptDraftTests(_ context.Context, c Component, draft, release string) error {
	if err := validateVersionToken(draft); err != nil {
		return err
	}
	if err := validateVersionToken(release); err != nil {
		return err
	}
	files, err := s.DraftTestFiles(c, draft)
	if err != nil {
		return fmt.Errorf("list draft tests: %w", err)
	}
	if len(files) == 0 {
		return nil
	}
	from := filepath.Join(s.root, filepath.FromSlash(DraftTestsDir(c, draft)))
	to := filepath.Join(s.root, filepath.FromSlash(DraftTestsDir(c, release)))
	for _, name := range files {
		if _, statErr := os.Lstat(filepath.Join(to, filepath.FromSlash(name))); statErr == nil {
			return ErrInvalidHeader{SourcePath: DraftTestsDir(c, release) + "/" + name, Field: "tests", Reason: fmt.Sprintf("the release already has a test file %s; merge the draft's tests by hand before publishing", name)}
		}
	}
	oldImport := "versions/" + draft + "/"
	newImport := "versions/" + release + "/"
	var written []string
	undo := func() {
		for _, path := range written {
			_ = removeInRoot(s.root, path)
		}
	}
	for _, name := range files {
		source := filepath.Join(from, filepath.FromSlash(name))
		raw, readErr := os.ReadFile(source)
		if readErr != nil {
			undo()
			return fmt.Errorf("read draft test %s: %w", name, readErr)
		}
		if isTestSourceFile(name) {
			raw = []byte(strings.ReplaceAll(string(raw), oldImport, newImport))
		}
		info, statErr := os.Stat(source)
		if statErr != nil {
			undo()
			return statErr
		}
		target := filepath.Join(to, filepath.FromSlash(name))
		if err := ensureDirectoryInRoot(s.root, filepath.Dir(target)); err != nil {
			undo()
			return err
		}
		if err := s.writeAtomic(target, raw, info.Mode().Perm()); err != nil {
			undo()
			return fmt.Errorf("write release test %s: %w", name, err)
		}
		written = append(written, target)
	}
	if err := removeAllInRoot(s.root, from); err != nil {
		undo()
		return fmt.Errorf("remove draft tests: %w", err)
	}
	return nil
}

// RemoveDraftTests deletes a draft's own-test folder; the draft is gone and so
// is the source those tests import.
func (s *FSContentStore) RemoveDraftTests(_ context.Context, c Component, draft string) error {
	if err := validateVersionToken(draft); err != nil {
		return err
	}
	return removeAllInRoot(s.root, filepath.Join(s.root, filepath.FromSlash(DraftTestsDir(c, draft))))
}

func isTestSourceFile(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".ts", ".tsx", ".js", ".jsx", ".mjs", ".snap":
		return true
	}
	return false
}
