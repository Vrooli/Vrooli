package sandbox

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"workspace-sandbox/internal/types"
)

// disposeEphemeralPaths removes only the sandbox's explicitly declared
// disposable scratch paths from its writable layer before terminal snapshot.
// It never follows symlinks, never removes anything absent from the writable
// layer, and refuses a path that already exists in the lower/source layer so
// owner data cannot be touched. Paths are validated again defensively because
// behavior is persisted.
func (s *Service) disposeEphemeralPaths(ctx context.Context, sandbox *types.Sandbox) error {
	if sandbox == nil || len(sandbox.Behavior.EphemeralPaths) == 0 {
		return nil
	}
	if strings.TrimSpace(sandbox.UpperDir) == "" {
		return nil
	}
	upper, err := os.OpenRoot(sandbox.UpperDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("open sandbox writable layer: %w", err)
	}
	defer upper.Close()

	var lower *os.Root
	if strings.TrimSpace(sandbox.LowerDir) != "" {
		lower, err = os.OpenRoot(sandbox.LowerDir)
		if errors.Is(err, os.ErrNotExist) {
			lower = nil
		} else if err != nil {
			return fmt.Errorf("open sandbox lower layer: %w", err)
		} else {
			defer lower.Close()
		}
	}

	for _, rel := range sandbox.Behavior.EphemeralPaths {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !validEphemeralPath(rel) {
			return fmt.Errorf("invalid persisted ephemeral path %q", rel)
		}
		if lower != nil {
			exists, err := pathExistsNoFollow(lower, splitEphemeralPath(rel))
			if err != nil {
				return fmt.Errorf("inspect ephemeral path %q in lower layer: %w", rel, err)
			}
			if exists {
				return fmt.Errorf("ephemeral path %q already exists in lower layer", rel)
			}
		}
		if err := removeEphemeralPath(upper, splitEphemeralPath(rel)); err != nil {
			return fmt.Errorf("dispose ephemeral path %q: %w", rel, err)
		}
	}
	return nil
}

func validEphemeralPath(path string) bool {
	return path != "" && path != "." && filepath.IsLocal(path) &&
		filepath.Clean(path) == path && !strings.ContainsAny(path, "\\*?[]")
}

func splitEphemeralPath(path string) []string {
	return strings.Split(filepath.Clean(path), string(filepath.Separator))
}

func pathExistsNoFollow(root *os.Root, parts []string) (bool, error) {
	if len(parts) == 0 {
		return false, nil
	}
	info, err := root.Lstat(parts[0])
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if len(parts) == 1 {
		return true, nil
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return false, nil
	}
	sub, err := root.OpenRoot(parts[0])
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer sub.Close()
	return pathExistsNoFollow(sub, parts[1:])
}

func removeEphemeralPath(root *os.Root, parts []string) error {
	if len(parts) == 0 {
		return nil
	}
	info, err := root.Lstat(parts[0])
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		if len(parts) > 1 {
			return nil
		}
		if err := root.Remove(parts[0]); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	if len(parts) > 1 {
		if !info.IsDir() {
			return nil
		}
		sub, err := root.OpenRoot(parts[0])
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		defer sub.Close()
		return removeEphemeralPath(sub, parts[1:])
	}
	if !info.IsDir() {
		if err := root.Remove(parts[0]); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	return removeTreeNoFollow(root, parts[0])
}

func removeTreeNoFollow(parent *os.Root, name string) error {
	info, err := parent.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		if err := parent.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	sub, err := parent.OpenRoot(name)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	dir, err := sub.Open(".")
	if err != nil {
		_ = sub.Close()
		return err
	}
	names, err := dir.Readdirnames(-1)
	if closeErr := dir.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = sub.Close()
		return err
	}
	for _, child := range names {
		if err := removeTreeNoFollow(sub, child); err != nil {
			_ = sub.Close()
			return err
		}
	}
	if err := sub.Close(); err != nil {
		return err
	}
	if err := parent.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
