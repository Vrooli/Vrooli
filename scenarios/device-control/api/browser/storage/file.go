package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
)

// FileStorage is the local-only capability used for reviewed frames.
type FileStorage struct{ objects }

type files struct {
	root       string
	recordings RootProvider
}

func NewFileStorage(root string, log *logrus.Logger) (*FileStorage, error) {
	if strings.TrimSpace(root) == "" {
		return nil, errors.New("recordings directory is required")
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if err := ensureRoot(abs); err != nil {
		return nil, err
	}
	if log != nil {
		log.Debug("Browser evidence stored in the local recordings directory")
	}
	return local(abs, nil), nil
}

func local(root string, provider RootProvider) *FileStorage {
	return &FileStorage{objects{store: &files{root: root, recordings: provider}}}
}

func ensureRoot(root string) error {
	if err := os.MkdirAll(root, 0700); err != nil {
		return fmt.Errorf("create recordings directory: %w", err)
	}
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() {
		return ErrInvalidAsset
	}
	return nil
}

func (f *files) open(ctx context.Context, name string) (io.ReadCloser, *ObjectInfo, error) {
	parts := strings.Split(name, "/")
	dir, err := OpenAssetDirectory(f.root, parts[:len(parts)-1]...)
	if err != nil {
		return nil, nil, err
	}
	defer dir.Close()
	file, err := OpenAssetFile(dir, parts[len(parts)-1])
	if err != nil {
		return nil, nil, err
	}
	info, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, nil, err
	}
	media := SniffContentType(io.NewSectionReader(file, 0, info.Size()))
	var reader io.ReadCloser = file
	if f.recordings != nil {
		reader = &leaseReader{ReadCloser: file, ctx: ctx, store: f}
	}
	return reader, &ObjectInfo{Size: info.Size(), ContentType: media}, nil
}

// A reader issued under a validation lease cannot outlive that lease.
type leaseReader struct {
	io.ReadCloser
	ctx   context.Context
	store *files
}

func (r *leaseReader) Read(p []byte) (int, error) {
	if err := r.store.authorize(r.ctx); err != nil {
		return 0, err
	}
	return r.ReadCloser.Read(p)
}

func (f *files) put(ctx context.Context, name string, data io.Reader, size int64, _ string) (string, error) {
	if err := ensureRoot(f.root); err != nil {
		return "", err
	}
	parts := strings.Split(name, "/")
	dir, err := assetDirectory(f.root, true, parts[:len(parts)-1]...)
	if err != nil {
		return "", err
	}
	defer dir.Close()
	err = replaceAsset(dir, parts[len(parts)-1], data, func(n int64) error {
		if n != size {
			return io.ErrUnexpectedEOF
		}
		return f.authorize(ctx)
	})
	if err != nil {
		return "", err
	}
	if f.recordings != nil {
		f.recordings.RecordWrite(ctx)
	}
	return filepath.Join(f.root, filepath.FromSlash(name)), nil
}

func (f *files) health(context.Context) error {
	dir, err := OpenAssetDirectory(f.root)
	if err != nil {
		return err
	}
	defer dir.Close()
	name := ".health-" + uuid.NewString()
	file, err := dir.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	return errors.Join(file.Close(), dir.Remove(name))
}
