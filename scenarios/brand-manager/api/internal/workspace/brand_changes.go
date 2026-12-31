package workspace

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"time"
)

var errVersionConflict = errors.New("Keep a copy of your edits and reload the latest approval before saving this version.")

func (s *store) putBrand(id string, b doc, guard revisionGuard) error {
	if err := validateBrand(id, b); err != nil {
		return err
	}
	writes.RLock()
	defer writes.RUnlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	dir := filepath.Join(s.root, "brands", id)
	old, err := s.previousBrand(dir, guard)
	if err != nil {
		return err
	}
	approve, err := s.prepareVersion(dir, id, b, old)
	if err != nil {
		return err
	}
	return s.commit(dir, b, approve, revision(old))
}

func (s *store) previousBrand(dir string, guard revisionGuard) (doc, error) {
	if err := s.resume(dir); err != nil {
		return nil, fmt.Errorf("%w: %w", errSaveUnconfirmed, err)
	}
	old, err := read(filepath.Join(dir, "brand.json"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if err := guard.check(old); err != nil {
		return nil, err
	}
	return old, nil
}

func (s *store) prepareVersion(dir, id string, b, old doc) (bool, error) {
	ver := number(b["ver"])
	last := 0
	if old != nil {
		last = number(old["ver"])
	}
	if ver < last || ver > last+1 {
		return false, errVersionConflict
	}
	delete(b, "archived")
	delete(b, "archivedAt")
	b["legacyId"] = id
	if old["legacyId"] != nil {
		b["legacyId"] = old["legacyId"]
	}
	if ver > last {
		return true, s.requireReview(b)
	}
	if ver == 0 {
		return false, nil
	}
	return false, preserveApproval(dir, ver, b)
}

func preserveApproval(dir string, ver int, b doc) error {
	// A stale editor may save a draft but cannot change an approval.
	snap, err := read(versionFile(dir, ver))
	if err != nil {
		return err
	}
	for _, key := range []string{"pub", "approvedIcon", "approvedDark", "secondReview"} {
		if value, ok := snap[key]; ok {
			b[key] = value
		} else {
			delete(b, key)
		}
	}
	return nil
}

func (s *store) archiveBrand(id string, guard revisionGuard, now time.Time) (doc, error) {
	writes.RLock()
	defer writes.RUnlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	dir := filepath.Join(s.root, "brands", id)
	b, err := s.previousBrand(dir, guard)
	if err != nil {
		return nil, err
	}
	if b == nil {
		return nil, errRecordNotFound
	}
	base := revision(b)
	b["archived"] = true
	b["archivedAt"] = now.UTC()
	if err = s.commit(dir, b, false, base); err != nil {
		return nil, err
	}
	return b, nil
}
