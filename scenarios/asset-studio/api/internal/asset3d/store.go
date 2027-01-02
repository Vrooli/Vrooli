// Package asset3d reads the durable 3D asset library stored under Asset
// Studio's declared data storage. Ingestion/export is owned by
// tools/asset-3d/library.py; this package provides the read/streaming surface.
package asset3d

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"

	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/storage"
)

const librarySubpath = "asset-3d-library"

var (
	safeIDPattern     = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*$`)
	objectHashPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

var ErrNotFound = errors.New("3D asset library record not found")

type Store struct{ roots *filerouting.RoutedRoots }

func NewStore(roots *filerouting.RoutedRoots) *Store { return &Store{roots: roots} }

func (s *Store) dir(ctx context.Context) (string, error) {
	if s.roots == nil {
		return "", fmt.Errorf("3D asset library storage is unavailable")
	}
	root, err := s.roots.PickRequired(ctx, storage.ClassData)
	if err != nil {
		return "", err
	}
	return filepath.Join(root, librarySubpath), nil
}

func (s *Store) Catalog(ctx context.Context) ([]byte, error) {
	dir, err := s.dir(ctx)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(dir, "catalog.json"))
	if errors.Is(err, os.ErrNotExist) {
		return []byte(`{"schema":"vrooli.asset-3d-library.catalog/v1","assets":[]}`), nil
	}
	return data, err
}

func (s *Store) Asset(ctx context.Context, id string) ([]byte, error) {
	if !safeIDPattern.MatchString(id) {
		return nil, ErrNotFound
	}
	dir, err := s.dir(ctx)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(dir, "assets", id+".json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotFound
	}
	return data, err
}

func (s *Store) Object(ctx context.Context, digest string) ([]byte, error) {
	if !objectHashPattern.MatchString(digest) {
		return nil, ErrNotFound
	}
	dir, err := s.dir(ctx)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(dir, "objects", digest[:2], digest))
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != digest {
		return nil, fmt.Errorf("3D object %s failed its content hash check", digest)
	}
	return data, nil
}

func (s *Store) AssetFile(ctx context.Context, id, relPath string) ([]byte, error) {
	raw, err := s.Asset(ctx, id)
	if err != nil {
		return nil, err
	}
	var manifest struct {
		Files map[string]struct {
			Object string `json:"object"`
		} `json:"files"`
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return nil, err
	}
	meta, ok := manifest.Files[relPath]
	if !ok || meta.Object == "" {
		return nil, ErrNotFound
	}
	return s.Object(ctx, meta.Object)
}
