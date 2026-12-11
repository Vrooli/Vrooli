package openemr

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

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
