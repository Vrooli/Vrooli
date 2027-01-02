// Package releasefiles confines artifact reads and staging writes to their owners.
package releasefiles

import (
	"crypto/rand"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Open resolves path beneath a directory handle, including any symlink targets.
func Open(dir, path string) (*os.File, error) {
	name, err := filepath.Rel(dir, path)
	if err != nil || !filepath.IsLocal(name) {
		return nil, fmt.Errorf("file is outside its owner directory")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return Regular(root, name)
}

func Regular(root *os.Root, name string) (*os.File, error) {
	info, err := root.Stat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("expected a regular file: %s", name)
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	current, err := file.Stat()
	if err != nil || !os.SameFile(info, current) {
		file.Close()
		return nil, fmt.Errorf("file changed while opening %s", name)
	}
	return file, nil
}

func Read(dir, path string) ([]byte, error) {
	f, err := Open(dir, path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}

// Install replaces a directory entry atomically, leaving other links to the
// previous inode untouched. Only the owner can access a staged artifact.
func Install(dst *os.Root, name string, src io.Reader, executable bool) error {
	if !filepath.IsLocal(name) {
		return fmt.Errorf("invalid destination")
	}
	if err := dst.MkdirAll(filepath.Dir(name), 0700); err != nil {
		return err
	}
	tmp := filepath.Join(filepath.Dir(name), ".install-"+rand.Text())
	f, err := dst.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer dst.Remove(tmp)
	_, err = io.Copy(f, src)
	if err == nil && executable {
		err = f.Chmod(0700)
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return dst.Rename(tmp, name)
}

func Copy(src, dst string, executable bool) error {
	f, err := Open(filepath.Dir(src), src)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenRoot(filepath.Dir(dst))
	if err != nil {
		return err
	}
	defer out.Close()
	return Install(out, filepath.Base(dst), f, executable || info.Mode()&0100 != 0)
}
