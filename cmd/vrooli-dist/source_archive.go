package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
)

// Keep the same member names on every release host. Read the selection before
// creating the archive so it can't be selected by a concurrent git ls-files.
func writeReleaseSource(root, output string, selection io.Reader) (err error) {
	names, err := io.ReadAll(selection)
	if err != nil {
		return err
	}
	if len(names) == 0 || names[len(names)-1] != 0 {
		return errors.New("expected a NUL-terminated release source selection")
	}
	tree, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer tree.Close()
	file, err := os.OpenFile(output, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	gz := gzip.NewWriter(file)
	tw := tar.NewWriter(gz)
	defer func() {
		err = errors.Join(err, tw.Close(), gz.Close(), file.Close())
		if err != nil {
			_ = os.Remove(output)
		}
	}()
	for raw := range bytes.SplitSeq(names[:len(names)-1], []byte{0}) {
		name := string(raw)
		if !fs.ValidPath(name) || name == "." {
			return fmt.Errorf("invalid release source name %q", name)
		}
		info, err := tree.Lstat(name)
		if errors.Is(err, fs.ErrNotExist) {
			continue // A tracked file deleted from the working tree.
		}
		if err != nil {
			return err
		}
		if err := addSourceMember(tw, tree, name, info); err != nil {
			return fmt.Errorf("archive %q: %w", name, err)
		}
	}
	return nil
}

func addSourceMember(tw *tar.Writer, tree *os.Root, name string, info fs.FileInfo) error {
	var link string
	var err error
	if info.Mode()&os.ModeSymlink != 0 {
		link, err = tree.Readlink(name)
		if err != nil {
			return err
		}
	} else if !info.Mode().IsRegular() {
		return errors.New("expected a file or symlink")
	}
	header, err := tar.FileInfoHeader(info, link)
	if err != nil {
		return err
	}
	header.Name = "Vrooli/" + name
	if err := tw.WriteHeader(header); err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return nil
	}
	file, err := tree.Open(name)
	if err != nil {
		return err
	}
	defer file.Close()
	_, err = io.Copy(tw, file)
	return err
}
