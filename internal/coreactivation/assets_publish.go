package coreactivation

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/vrooli/vrooli/internal/config"
)

// PublishDefinition changes only the frozen native definition. The adapter
// validates native syntax and serializes daemon reload/start/stop separately.
// It must first exclude the candidate's pending/native tree when restoring.
func (a Assets) PublishDefinition(ctx context.Context, r Record, restoring bool) error {
	if ctx == nil {
		return ErrConflict
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := a.publicationGuard(r, restoring, Activating); err != nil {
		return err
	}
	l, err := a.Layout(r)
	if err != nil {
		return err
	}
	if err := checkInstalledInputs(ctx, r, l, restoring); err != nil {
		return err
	}
	data, err := a.Definition(r, !restoring)
	if err != nil {
		return err
	}
	return config.WriteOwnedFileDurable(l.UnitPath, data, 0o644)
}

// CheckPublicationInputs refuses foreign installed bytes before a native stop
// or reload, as well as before the later atomic publication itself.
func (a Assets) CheckPublicationInputs(ctx context.Context, r Record, restoring bool) error {
	l, err := a.Layout(r)
	if err != nil {
		return err
	}
	return checkInstalledInputs(ctx, r, l, restoring)
}

func checkInstalledInputs(ctx context.Context, r Record, l Layout, restoring bool) error {
	image, err := imageDigest(ctx, l.Executable)
	if err != nil && !(restoring && errors.Is(err, os.ErrNotExist)) {
		return err
	}
	if err == nil && image != r.CandidateSHA && image != r.PriorSHA {
		return ErrConflict
	}
	data, err := readFrozen(l.UnitPath, definitionLimit)
	if err != nil && !(restoring && errors.Is(err, os.ErrNotExist)) {
		return err
	}
	if err == nil && bytesDigest(data) != r.CandidateUnitSHA && bytesDigest(data) != r.PriorUnitSHA {
		return ErrConflict
	}
	return ctx.Err()
}

func boundedEntries(dir string) ([]os.DirEntry, error) {
	info, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, ErrConflict
	}
	f, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return nil, ErrConflict
	}
	entries, err := f.ReadDir(65)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if len(entries) > 64 {
		return nil, fmt.Errorf("core activation private input inventory exceeds its bound")
	}
	return entries, nil
}

// removeInputDirectory touches only this domain's reserved regular files and
// bounded atomic-write temporaries. It refuses unexpected and nonregular files
// before deleting anything; unknown content requires owner inspection.
func removeInputDirectory(dir string, confirm func(string) error) error {
	entries, err := boundedEntries(dir)
	if errors.Is(err, os.ErrNotExist) {
		return confirm(filepath.Dir(dir))
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		switch entry.Name() {
		case "layout.json", "candidate", "prior", "worker", "candidate.unit", "prior.unit":
		default:
			if !strings.HasPrefix(entry.Name(), ".vrooli-owned-") {
				return ErrConflict
			}
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() {
			return ErrConflict
		}
	}
	for _, entry := range entries {
		if err := os.Remove(filepath.Join(dir, entry.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if err := os.Remove(dir); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return confirm(filepath.Dir(dir))
}

func confirmRemovedInputs(parent string) error {
	for {
		f, err := os.Open(parent)
		if errors.Is(err, os.ErrNotExist) {
			next := filepath.Dir(parent)
			if next == parent {
				return err
			}
			parent = next
			continue
		}
		if err != nil {
			return err
		}
		syncErr := f.Sync()
		closeErr := f.Close()
		if syncErr != nil {
			return syncErr
		}
		return closeErr
	}
}

func (s *Store) pruneUnadmittedInputs(requestID, currentID string) error {
	root := filepath.Join(s.Directory(), "inputs")
	entries, err := boundedEntries(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !idPattern.MatchString(entry.Name()) || !entry.IsDir() {
			return ErrConflict
		}
	}
	for _, entry := range entries {
		if entry.Name() == requestID || entry.Name() == currentID {
			continue
		}
		if err := removeInputDirectory(filepath.Join(root, entry.Name()), confirmRemovedInputs); err != nil {
			return err
		}
	}
	return nil
}

// Retire requires the native adapter to have excluded/released the exact
// worker first. Terminal state alone does not prove a native tree is empty.
func (a Assets) Retire(r Record) error {
	if a.Store == nil || !r.Terminal() {
		return ErrConflict
	}
	current, exists, err := a.Store.Current()
	if err != nil {
		return err
	}
	if !exists || current.ID != r.ID || !current.Terminal() || current.Fence != Revoked {
		return ErrConflict
	}
	dir, err := a.Store.inputDirectory(r.ID)
	if err != nil {
		return err
	}
	confirm := a.confirmRemoval
	if confirm == nil {
		confirm = confirmRemovedInputs
	}
	return removeInputDirectory(dir, confirm)
}
