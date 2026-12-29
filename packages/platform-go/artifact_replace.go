package platform

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// AtomicReplace replaces target with staged using platform-specific artifact
// semantics. Callers do not import OS-specific rename behavior.
func AtomicReplace(staged, target string) error {
	return atomicReplace(staged, target)
}

func atomicRenameReplace(staged, target string) error {
	info, err := os.Lstat(staged)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return os.Rename(staged, target)
	}
	return replaceDirectory(staged, target)
}

func replaceDirectory(staged, target string) error {
	// Reserve a private sibling. A pre-existing file at a predictable
	// name may be independent data or the sole copy after interruption.
	holding, err := os.MkdirTemp(filepath.Dir(target), ".vrooli-displaced-*")
	if err != nil {
		return err
	}
	defer os.Remove(holding) // succeeds only when empty
	displaced := filepath.Join(holding, "previous")
	targetMoved := false
	if err := os.Rename(target, displaced); err != nil {
		if !os.IsNotExist(err) {
			return fmt.Errorf("move current artifact aside: %w", err)
		}
	} else {
		targetMoved = true
	}
	if err := os.Rename(staged, target); err != nil {
		if targetMoved {
			if restoreErr := os.Rename(displaced, target); restoreErr != nil {
				return fmt.Errorf("install staged artifact: %w. Restore previous artifact at %s: %w", err, displaced, restoreErr)
			}
		}
		return fmt.Errorf("install staged artifact: %w", err)
	}
	if targetMoved {
		_ = os.RemoveAll(displaced)
	}
	return nil
}

// WriteFileAtomic writes contents to destination by staging in the same
// directory with mode and replacing the target through AtomicReplace. Parent
// directories are created. It never follows a symlink for the final rename and
// preserves the previous target when staging fails.
func WriteFileAtomic(destination string, contents []byte, mode os.FileMode) error {
	directory := filepath.Dir(destination)
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return err
	}
	staged, err := os.CreateTemp(directory, "."+filepath.Base(destination)+".tmp-*")
	if err != nil {
		return err
	}
	stagedPath := staged.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(stagedPath)
		}
	}()
	if _, err := staged.Write(contents); err != nil {
		_ = staged.Close()
		return err
	}
	if err := staged.Chmod(mode); err != nil {
		_ = staged.Close()
		return err
	}
	if err := staged.Close(); err != nil {
		return err
	}
	if err := AtomicReplace(stagedPath, destination); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// InstallFileAtomic stages a copy of source beside destination with mode and
// publishes it through AtomicReplace, preserving the previous destination if
// staging fails.
func InstallFileAtomic(source, destination string, mode os.FileMode) error {
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()
	directory := filepath.Dir(destination)
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return err
	}
	staged, err := os.CreateTemp(directory, "."+filepath.Base(destination)+".tmp-*")
	if err != nil {
		return err
	}
	stagedPath := staged.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(stagedPath)
		}
	}()
	if _, err := io.Copy(staged, input); err != nil {
		_ = staged.Close()
		return err
	}
	if err := staged.Chmod(mode); err != nil {
		_ = staged.Close()
		return err
	}
	if err := staged.Close(); err != nil {
		return err
	}
	if err := AtomicReplace(stagedPath, destination); err != nil {
		return err
	}
	cleanup = false
	return nil
}
