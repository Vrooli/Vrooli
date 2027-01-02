package models

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"image-tools/internal/access"

	corestorage "github.com/vrooli/api-core/storage"
)

// Remove deletes a model's downloaded weights and clears its install record. A
// custom local model is unlinked (its referenced path is never deleted).
func (in *Installer) Remove(ctx context.Context, id string) error {
	release, err := in.useGate().AcquireExclusive(id)
	if err != nil {
		return err
	}
	defer release()
	m, err := in.Resolve(ctx, id)
	if err != nil {
		return err
	}
	if m.Source.LocalPath == "" {
		modelDir := in.modelDir(id)
		// Rename the complete tree out of the serving path before recursive
		// deletion. Rename is atomic within this parent directory, so a crash
		// leaves either the intact installed tree or no tree at the path checked
		// by Installed; a partially cleaned quarantine can never be served.
		quarantineDir := in.removalDir(id)
		if err := corestorage.EnsureDirectory(filepath.Dir(quarantineDir), 0o755); err != nil {
			return fmt.Errorf("models: create removal quarantine for %q: %w", id, err)
		}
		if err := in.removeExistingPath(quarantineDir); err != nil {
			return fmt.Errorf("models: clean interrupted removal %q: %w", id, err)
		}
		if err := corestorage.RenameFile(modelDir, quarantineDir); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("models: stage weights removal %q: %w", id, err)
		}
		if err := in.removeExistingPath(quarantineDir); err != nil {
			return fmt.Errorf("models: remove weights %q: %w", id, err)
		}
	}
	if in.State != nil {
		return in.State.Delete(ctx, id)
	}
	return nil
}

func (in *Installer) removeExistingPath(path string) error {
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	return in.removePath(path)
}

// AddCustom registers a custom/local model entry. The id must not collide with a
// seed model, and a declared local path must exist. What the operator leaves out
// (licence, commercial label, hardware, asset from a download URL) is completed by
// CompleteCustom and recorded, never refused: licensing only gates hosted,
// monetized and redistributed use.
func (in *Installer) AddCustom(ctx context.Context, m Model) error {
	if in.Custom == nil {
		return errors.New("models: custom store unavailable")
	}
	if in.Reg == nil {
		return errors.New("models: registry unavailable")
	}
	if m.ID == "" {
		return errors.New("models: custom model id is required")
	}
	if _, ok := in.Reg.ByID(m.ID); ok {
		return fmt.Errorf("%w: %q", ErrCustomShadowsSeed, m.ID)
	}
	if m.Source.LocalPath != "" && access.Shared(ctx) {
		return access.ErrPermissionDenied
	}
	if m.Source.LocalPath != "" && !pathExists(m.Source.LocalPath) {
		return fmt.Errorf("%w: %q", ErrLocalPathMissing, m.Source.LocalPath)
	}
	m = CompleteCustom(m)
	if _, err := in.Reg.WithCustom([]Model{m}); err != nil {
		return fmt.Errorf("models: invalid custom model: %w", err)
	}
	return in.Custom.Add(ctx, m)
}

func dirExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

func pathExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
