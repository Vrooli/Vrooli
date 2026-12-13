package openemr

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/vrooli/vrooli/internal/securestore"
)

// copyPrivateFileIfPresent performs a copy-forward from the resource's former
// data-root layout into its declared credential root. It never removes or
// rewrites the source. Only a private regular file is eligible, and the
// copied bytes are read back before success is reported.
func copyPrivateFileIfPresent(source, destination string) (bool, error) {
	if err := rejectSymlinkPath(source); err != nil {
		return false, err
	}
	info, err := os.Lstat(source)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 {
		return false, fmt.Errorf("legacy credential source must be a private regular file: %s", source)
	}
	if err = rejectSymlinkPath(destination); err != nil {
		return false, err
	}
	if err = os.MkdirAll(filepath.Dir(destination), 0o700); err != nil {
		return false, err
	}
	if err = os.Chmod(filepath.Dir(destination), 0o700); err != nil {
		return false, err
	}
	contents, err := os.ReadFile(source)
	if err != nil {
		return false, err
	}
	out, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return false, err
	}
	_, writeErr := out.Write(contents)
	syncErr := out.Sync()
	closeErr := out.Close()
	if err = errors.Join(writeErr, syncErr, closeErr); err != nil {
		_ = os.Remove(destination)
		return false, err
	}
	created, err := os.Lstat(destination)
	if err != nil {
		return false, err
	}
	if !created.Mode().IsRegular() || created.Mode().Perm() != 0o600 {
		return false, fmt.Errorf("copied credential file is not mode 0600: %s", destination)
	}
	copied, err := os.ReadFile(destination)
	if err != nil {
		return false, err
	}
	if sha256.Sum256(contents) != sha256.Sum256(copied) {
		return false, fmt.Errorf("copied credential file did not verify: %s", destination)
	}
	return true, nil
}

// ensurePrivateDirectoryTree creates and secures every resource-owned
// directory between root and target. It refuses symlink or traversal changes
// before applying private modes.
func ensurePrivateDirectoryTree(root, target string) error {
	root, err := filepath.Abs(filepath.Clean(root))
	if err != nil {
		return err
	}
	target, err = filepath.Abs(filepath.Clean(target))
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(root, target)
	if err != nil || rel == ".." || filepath.IsAbs(rel) || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("private OpenEMR directory escaped its credential root")
	}
	if err := rejectSymlinkPath(root); err != nil {
		return err
	}
	if err := rejectSymlinkPath(target); err != nil {
		return err
	}
	if err := os.MkdirAll(target, 0o700); err != nil {
		return err
	}
	for candidate := target; ; candidate = filepath.Dir(candidate) {
		if err := os.Chmod(candidate, 0o700); err != nil {
			return err
		}
		if err := securestore.RestrictCredentialDirectory(candidate); err != nil {
			return err
		}
		if candidate == root {
			return nil
		}
	}
}

func rejectSymlinkPath(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	volume := filepath.VolumeName(abs)
	rest := strings.TrimPrefix(abs, volume)
	current := volume + string(filepath.Separator)
	for _, part := range strings.Split(strings.TrimLeft(rest, string(filepath.Separator)), string(filepath.Separator)) {
		if part == "" {
			continue
		}
		current = filepath.Join(current, part)
		info, e := os.Lstat(current)
		if errors.Is(e, os.ErrNotExist) {
			break
		}
		if e != nil {
			return e
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("OpenEMR resource refuses symlink path component %s", current)
		}
		if current != abs && !info.IsDir() {
			return fmt.Errorf("OpenEMR resource path ancestor %s is not a directory", current)
		}
	}
	return nil
}

func existingAdmissionPath(path string) (string, error) {
	current, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	for {
		info, e := os.Stat(current)
		if e == nil {
			if !info.IsDir() {
				return "", fmt.Errorf("admission path is not a directory: %s", current)
			}
			return current, nil
		}
		if !errors.Is(e, os.ErrNotExist) {
			return "", e
		}
		parent := filepath.Dir(current)
		if parent == current {
			return "", fmt.Errorf("no existing admission path for %s", path)
		}
		current = parent
	}
}

func validateTree(src string) error {
	if err := rejectSymlinkPath(src); err != nil {
		return err
	}
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("OpenEMR resource snapshot refuses symlink %s", path)
		}
		if !d.IsDir() && !info.Mode().IsRegular() {
			return fmt.Errorf("OpenEMR resource snapshot refuses special file %s", path)
		}
		return nil
	})
}

func validateArchive(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		h, e := tr.Next()
		if errors.Is(e, io.EOF) {
			// archive/tar can stop at its end marker without consuming the
			// rest of the gzip stream. Drain it so gzip verifies its checksum
			// and uncompressed-size trailer before this archive is trusted.
			if _, e = io.Copy(io.Discard, gz); e != nil {
				return fmt.Errorf("OpenEMR resource snapshot has an invalid gzip trailer: %w", e)
			}
			if e = gz.Close(); e != nil {
				return fmt.Errorf("OpenEMR resource snapshot has an invalid gzip stream: %w", e)
			}
			return nil
		}
		if e != nil {
			return e
		}
		name := filepath.ToSlash(filepath.Clean(h.Name))
		if (name == "." && h.Typeflag != tar.TypeDir) || name == ".." || strings.HasPrefix(name, "../") || strings.HasPrefix(name, "/") || filepath.IsAbs(h.Name) {
			return fmt.Errorf("OpenEMR resource snapshot contains unsafe path %q", h.Name)
		}
		if h.Typeflag != tar.TypeDir && h.Typeflag != tar.TypeReg && h.Typeflag != tar.TypeRegA {
			return fmt.Errorf("OpenEMR resource snapshot contains unsupported entry %q", h.Name)
		}
	}
}
