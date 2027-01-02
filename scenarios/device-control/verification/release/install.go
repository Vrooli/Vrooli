package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"

	deployment "github.com/vrooli/vrooli/packages/resource-deployment"
)

// Manage one plugin directory. The signed release manifest and its detached
// signature are the receipt. No registry, shell execution or PATH mutation.
func (a authority) manage(dir, sha, dest, previous string, remove bool) error {
	if a.String() != nativeTarget() {
		return errors.New("only this host's client can be installed or removed")
	}
	if !filepath.IsAbs(dest) || filepath.Clean(dest) != dest || dest == filepath.Dir(dest) || remove && previous != "" {
		return errors.New("use a dedicated absolute plugin directory")
	}
	v, err := a.admit(dir, sha)
	if err != nil {
		return err
	}
	parent := filepath.Dir(dest)
	// Serialize changes without ever taking over an interrupted operation.
	lock := filepath.Join(parent, "."+filepath.Base(dest)+".install-lock")
	if err := exclusive(lock, []byte(sha)); err != nil {
		return fmt.Errorf("cannot lock installation: %w", err)
	}
	defer os.Remove(lock)
	_, err = os.Lstat(dest)
	if err == nil {
		if matches := a.matches(dest, v); matches == nil {
			if !remove {
				return nil
			}
			return a.remove(dest, v)
		} else if previous == "" {
			return matches
		}
		// An upgrade requires the complete old signed archive alongside the
		// new build. Verify both under the same target, role and trusted key.
		oldManifest, err := regular(filepath.Join(previous, manifestName), maxEnvelope)
		var old deployment.ReleaseManifest
		if err != nil || json.Unmarshal(oldManifest, &old) != nil || len(old.Artifacts) != 1 {
			return errors.New("provide the previous signed release directory")
		}
		prior, err := a.admit(previous, old.Artifacts[0].SHA256)
		if err != nil {
			return fmt.Errorf("previous release: %w", err)
		}
		if err := a.matches(dest, prior); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) || remove || previous != "" {
		return errors.New("matching installed plugin directory required")
	}
	stage, err := os.MkdirTemp(parent, ".verification-stage-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	for name, b := range v.files {
		file := filepath.Join(stage, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), execMode); err != nil {
			return err
		}
		if err := exclusive(file, b); err != nil {
			return err
		}
		if a.mode(name) == execMode {
			if err := os.Chmod(file, execMode); err != nil {
				return err
			}
		}
	}
	if err := a.matches(stage, v); err != nil {
		return err
	}
	if previous == "" {
		return os.Rename(stage, dest)
	}
	return deployment.ReplaceArtifact(stage, dest)
}

func (t target) mode(name string) fs.FileMode {
	if name == t.executable() || name == "verification/install.sh" {
		return execMode
	}
	return dataMode
}

func (v *verified) directories() map[string]bool {
	dirs := map[string]bool{".": true}
	for name := range v.files {
		for dir := path.Dir(name); dir != "."; dir = path.Dir(dir) {
			dirs[dir] = true
		}
	}
	return dirs
}

// Check every file, including the skill and client configuration. Refuse
// to overwrite or erase an unrelated directory, extra file, link or edit.
func (t target) matches(dest string, v *verified) error {
	dirs := v.directories()
	seen := 0
	mismatch := errors.New("installed files or receipt differ from the authorized release")
	err := filepath.WalkDir(dest, func(file string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dest, file)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(rel)
		i, err := d.Info()
		if err != nil || i.IsDir() != dirs[name] {
			return mismatch
		}
		mode := fs.FileMode(execMode)
		if !i.IsDir() {
			want, ok := v.files[name]
			if !ok || !i.Mode().IsRegular() {
				return mismatch
			}
			have, err := regular(file, int64(len(want)))
			if err != nil || !bytes.Equal(have, want) {
				return mismatch
			}
			mode = t.mode(name)
			seen++
		}
		// NTFS does not expose the POSIX permissions in a tar header.
		if runtime.GOOS != "windows" && i.Mode().Perm() != mode {
			return mismatch
		}
		return nil
	})
	if err != nil {
		return err
	}
	if seen != len(v.files) {
		return mismatch
	}
	return nil
}

// Never recursively erase an install location. Remove only verified names,
// stopping if new content appears or a file is still in use.
func (t target) remove(dest string, v *verified) error {
	root, err := os.OpenRoot(dest)
	if err != nil {
		return err
	}
	// On Windows an active client can hold a deny-delete handle. Attempt
	// it first so a sharing violation leaves the rest intact. Close the
	// directory handle itself before attempting to remove its name.
	err = root.Remove(filepath.FromSlash(t.executable()))
	for name := range v.files {
		if err == nil && name != t.executable() {
			err = root.Remove(filepath.FromSlash(name))
		}
	}
	for _, dir := range slices.Backward(slices.Sorted(maps.Keys(v.directories()))) {
		if err == nil && dir != "." {
			err = root.Remove(filepath.FromSlash(dir))
		}
	}
	if err = errors.Join(err, root.Close()); err != nil {
		return err
	}
	return os.Remove(dest)
}
