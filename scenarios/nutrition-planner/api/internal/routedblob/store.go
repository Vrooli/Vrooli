// Package routedblob adapts the shared filesystem BlobStore to api-core's
// per-request DataDir routing used by Test Genie isolation leases.
package routedblob

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"sync"

	"github.com/vrooli/api-core/blobstore"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/storage"
)

type Store struct {
	roots *filerouting.RoutedRoots
	scope string
	mu    sync.Mutex
}

func New(roots *filerouting.RoutedRoots, scope string) *Store {
	return &Store{roots: roots, scope: scope}
}

func (s *Store) store(ctx context.Context) (blobstore.BlobStore, error) {
	if s == nil || s.roots == nil {
		return nil, errors.New("routed blob store roots are required")
	}
	scope := filepath.Clean(strings.TrimSpace(s.scope))
	if scope == "." || filepath.IsAbs(scope) || scope == ".." || strings.HasPrefix(scope, ".."+string(filepath.Separator)) {
		return nil, errors.New("routed blob store scope must be a safe relative path")
	}
	root, err := s.roots.PickRequired(ctx, storage.ClassData)
	if err != nil {
		return nil, err
	}
	path := filepath.Join(root, scope)
	return blobstore.NewFilesystemBlobStore(path), nil
}

func (s *Store) Put(ctx context.Context, key string, reader io.Reader, mime string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	store, err := s.store(ctx)
	if err != nil {
		return err
	}
	if err := store.Put(ctx, key, reader, mime); err != nil {
		return err
	}
	s.roots.RecordWrite(ctx)
	return nil
}

func (s *Store) Get(ctx context.Context, key string) (io.ReadCloser, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	store, err := s.store(ctx)
	if err != nil {
		return nil, "", err
	}
	return store.Get(ctx, key)
}

func (s *Store) Delete(ctx context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	store, err := s.store(ctx)
	if err != nil {
		return err
	}
	if err := store.Delete(ctx, key); err != nil {
		return err
	}
	s.roots.RecordWrite(ctx)
	return nil
}
