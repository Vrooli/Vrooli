package appdata

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/vrooli/vrooli/internal/config"
)

// disk is every way in which this package changes what is on a disk. Tests let
// each single step fail, or end the program there.
type disk interface {
	// Mkdir makes a folder and those above it, where they are not there yet.
	Mkdir(dir string, mode fs.FileMode) error
	Rename(from, to string) error
	// Remove deletes one file or one empty folder. It may be gone already.
	Remove(path string) error
	RemoveAll(path string) error
	CopyFile(from, to string, info fs.FileInfo) error
	Symlink(leadsTo, path string) error
	// Write puts a whole small file in place for good, or leaves the old one.
	Write(path string, data []byte) error
	// SyncDir puts the names in a folder on the disk itself.
	SyncDir(dir string) error
	// SyncTree does that for everything in a folder, so that a record can never
	// survive a power cut that the files it names did not.
	SyncTree(tree string) error
}

// A desktop restore may promote a copied directory to a live app data root.
// Bind the account owner when making the copy, even under a Windows token
// whose default object owner is a group. Ordinary stores retain their modes.
type realDisk struct{ privateHome string }

func (d realDisk) private(path string) bool {
	if d.privateHome == "" {
		return false
	}
	rel, err := filepath.Rel(d.privateHome, path)
	return err == nil && rel != "." && filepath.IsLocal(rel)
}

func (d realDisk) Mkdir(dir string, mode fs.FileMode) error {
	if d.private(dir) {
		if _, err := os.Lstat(dir); errors.Is(err, fs.ErrNotExist) {
			return config.EnsurePrivateDirectory(dir, config.PrivatePathPolicy{})
		}
	}
	_, err := config.EnsureOwnedDirMode(dir, mode)
	return err
}

func (realDisk) Rename(from, to string) error { return os.Rename(from, to) }

func (realDisk) Remove(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func (realDisk) RemoveAll(path string) error { return os.RemoveAll(path) }

// CopyFile lets the system share blocks where the disk can do that safely.
func (d realDisk) CopyFile(from, to string, info fs.FileInfo) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := createCopyFile(to, info.Mode().Perm(), d.private(to))
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Chtimes(to, info.ModTime(), info.ModTime())
}

func (realDisk) Symlink(leadsTo, path string) error { return os.Symlink(leadsTo, path) }

func (realDisk) Write(path string, data []byte) error {
	return config.WriteOwnedFileDurable(path, data, 0o600)
}

func (realDisk) SyncDir(dir string) error { return SyncDir(dir) }

func (realDisk) SyncTree(tree string) error { return SyncTree(tree) }

// SyncTree is disk.SyncTree for the other files of an app.
func SyncTree(tree string) error {
	return filepath.WalkDir(tree, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return SyncDir(path)
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		file, err := os.OpenFile(path, os.O_RDWR, 0)
		if errors.Is(err, fs.ErrPermission) {
			file, err = os.Open(path)
		}
		if err != nil {
			return err
		}
		defer file.Close()
		return file.Sync()
	})
}

// RemoveFile deletes one file for good, also after a power cut.
func RemoveFile(path string) error { return removeFile(realDisk{}, path) }

func removeFile(d disk, path string) error {
	if there, err := isThere(path); err != nil || !there {
		return err
	}
	return errors.Join(d.Remove(path), d.SyncDir(filepath.Dir(path)))
}

// Discard deletes a folder that has a record. It loses its name first, so that
// half of it is never taken for the whole.
func Discard(path string) error { return discard(realDisk{}, path) }

func discard(d disk, path string) error {
	gone := filepath.Join(filepath.Dir(path), IncomingPrefix+"gone-"+strings.TrimPrefix(filepath.Base(path), "."))
	if err := d.RemoveAll(gone); err != nil {
		return err
	}
	there, err := isThere(path)
	if err != nil || !there {
		return err
	}
	if err := d.Rename(path, gone); err != nil {
		return err
	}
	return d.RemoveAll(gone)
}

// copyTree copies files, folders and links as they are. Sockets and pipes
// belong to a running program and are left out.
func copyTree(ctx context.Context, d disk, from, to string) error {
	return filepath.WalkDir(from, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		relative, err := filepath.Rel(from, path)
		if err != nil {
			return err
		}
		target := filepath.Join(to, relative)
		info, err := entry.Info()
		if err != nil {
			return err
		}
		switch {
		case entry.IsDir():
			return d.Mkdir(target, info.Mode().Perm()|0o700)
		case entry.Type()&fs.ModeSymlink != 0:
			link, err := os.Readlink(path)
			if err != nil {
				return err
			}
			return d.Symlink(link, target)
		case entry.Type().IsRegular():
			return d.CopyFile(path, target, info)
		}
		return nil
	})
}

// isThere is for everything that is decided by whether something is there: a
// disk that gives no answer is not a no.
func isThere(path string) (bool, error) {
	_, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}
