package storage

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// TreeDigest identifies a file or a folder for local move and removal
// decisions. Every entry contributes its exact relative name and kind, even
// an empty folder. Links contribute their text, never their target's data.
// The root's location and file timestamps are not content.
func TreeDigest(ctx context.Context, path string) ([32]byte, error) {
	var digest [32]byte
	info, err := os.Lstat(path)
	if err != nil {
		return digest, err
	}
	dir, first := path, "."
	if !info.IsDir() {
		dir, first = filepath.Dir(path), filepath.Base(path)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return digest, err
	}
	defer root.Close()
	h := sha256.New()
	buf := make([]byte, 64<<10)
	err = fs.WalkDir(root.FS(), first, func(name string, item fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		// Obtain identity from the opened root. Directory enumeration
		// alone need not return a usable file ID on Windows.
		entry, err := root.Lstat(name)
		if err != nil {
			return err
		}
		if entry.Mode().Type() != item.Type() {
			return errInventoryChanged
		}
		relative := name
		if name == first {
			if !os.SameFile(info, entry) {
				return fmt.Errorf("root: %w", errInventoryChanged)
			}
			relative = "."
		}
		// Quote names to preserve arbitrary bytes and frame each entry.
		fmt.Fprintf(h, "%q %d ", relative, entry.Mode().Type())
		switch {
		case entry.Mode()&fs.ModeSymlink != 0:
			target, err := root.Readlink(name)
			if err != nil {
				return err
			}
			fmt.Fprintf(h, "%q", target)
		case entry.Mode().IsRegular():
			sum, err := fileDigest(ctx, root, name, entry, buf)
			if err != nil {
				return err
			}
			fmt.Fprintf(h, "%d %x", entry.Size(), sum)
		}
		h.Write([]byte{'\n'})
		return nil
	})
	if err != nil {
		return digest, err
	}
	copy(digest[:], h.Sum(nil))
	return digest, nil
}

var errInventoryChanged = errors.New("the files changed while they were being checked")

func fileDigest(ctx context.Context, root *os.Root, name string, entry fs.FileInfo, buf []byte) ([]byte, error) {
	file, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	current, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !current.Mode().IsRegular() || !os.SameFile(entry, current) {
		return nil, fmt.Errorf("opened file: %w", errInventoryChanged)
	}
	h := sha256.New()
	var length int64
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		n, err := file.Read(buf)
		h.Write(buf[:n])
		length += int64(n)
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
	}
	after, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if length != entry.Size() || after.Size() != length || !after.ModTime().Equal(entry.ModTime()) {
		return nil, fmt.Errorf("file content: %w", errInventoryChanged)
	}
	return h.Sum(nil), nil
}
