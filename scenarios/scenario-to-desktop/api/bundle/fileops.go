package bundle

import (
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// defaultFileOperations is the default implementation of FileOperations.
type defaultFileOperations struct{}

// WithinBase checks if target path is within base directory.
func (f *defaultFileOperations) WithinBase(base, target string) bool {
	rel, err := filepath.Rel(base, target)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// NormalizeBundlePath strips leading parent directory traversals from a path.
func (f *defaultFileOperations) NormalizeBundlePath(rel string) string {
	// Convert to forward slashes for consistent handling
	clean := filepath.ToSlash(rel)
	// Remove leading "../" segments
	for strings.HasPrefix(clean, "../") {
		clean = strings.TrimPrefix(clean, "../")
	}
	// Also handle edge case of just ".."
	if clean == ".." {
		clean = ""
	}
	return clean
}

// CopyFile copies a single file from src to dst.
func (f *defaultFileOperations) CopyFile(src, dst string) error {
	// Resolve absolute paths to detect if src and dst are the same file
	absSrc, err := filepath.Abs(src)
	if err != nil {
		return err
	}
	absDst, err := filepath.Abs(dst)
	if err != nil {
		return err
	}
	if absSrc == absDst {
		// Source and destination are the same file, nothing to copy
		return nil
	}

	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
	if err != nil {
		return err
	}
	// These are intermediate bundle inputs. Flush failures must reach the
	// caller, but a disk journal barrier for every browser asset can stall
	// the whole build. Artifact custody owns durable publication.
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}

// CopyPath copies a file or directory from src to dst.
func (f *defaultFileOperations) CopyPath(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}

	if info.IsDir() {
		return f.copyDir(src, dst, info.Mode())
	}
	return f.CopyFile(src, dst)
}

// copyDir recursively copies a directory from src to dst, preserving symlinks.
func (f *defaultFileOperations) copyDir(src, dst string, mode fs.FileMode) error {
	if err := os.MkdirAll(dst, mode.Perm()); err != nil {
		return err
	}
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}

		// Handle symlinks
		if info.Mode()&os.ModeSymlink != 0 {
			linkTarget, err := os.Readlink(path)
			if err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			// Remove existing file/symlink if it exists
			_ = os.Remove(target)
			return os.Symlink(linkTarget, target)
		}

		if d.IsDir() {
			return os.MkdirAll(target, info.Mode().Perm())
		}
		return f.CopyFile(path, target)
	})
}
