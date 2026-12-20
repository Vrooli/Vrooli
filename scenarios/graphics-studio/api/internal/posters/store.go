// Package posters reads the Graphics Studio poster library from the scenario's
// declared data storage. Poster mutations (compose, remix, import, showcase)
// are performed by the poster_library CLI so the filesystem layout remains the
// single source of truth; the API exposes the library and its bytes for the UI
// and consuming agents.
package posters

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

var (
	safeIDPattern     = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*$`)
	objectHashPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

var ErrNotFound = errors.New("poster library record not found")

type Store struct {
	roots *filerouting.RoutedRoots
}

func NewStore(roots *filerouting.RoutedRoots) *Store { return &Store{roots: roots} }

func (s *Store) dir(ctx context.Context) (string, error) {
	if s.roots == nil {
		return "", fmt.Errorf("poster library storage is unavailable")
	}
	root, err := s.roots.PickRequired(ctx, storage.ClassData)
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "posters"), nil
}

func (s *Store) Catalog(ctx context.Context) ([]byte, error) {
	dir, err := s.dir(ctx)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(dir, "catalog.json"))
	if errors.Is(err, os.ErrNotExist) {
		return []byte(`{"schema":"vrooli.poster-library.catalog/v1","works":[],"versions":[],"showcases":[]}`), nil
	}
	return data, err
}

func (s *Store) readRecord(ctx context.Context, kind, id string) ([]byte, error) {
	if !safeIDPattern.MatchString(id) {
		return nil, ErrNotFound
	}
	dir, err := s.dir(ctx)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(dir, kind, id+".json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotFound
	}
	return data, err
}

func (s *Store) Version(ctx context.Context, id string) ([]byte, error) {
	return s.readRecord(ctx, "versions", id)
}

func (s *Store) Work(ctx context.Context, id string) ([]byte, error) {
	return s.readRecord(ctx, "works", id)
}

func (s *Store) Showcase(ctx context.Context, id string) ([]byte, error) {
	return s.readRecord(ctx, "showcases", id)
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
		return nil, fmt.Errorf("poster object %s failed its content hash check", digest)
	}
	return data, nil
}

// VersionFile resolves one named file from a version manifest.
func (s *Store) VersionFile(ctx context.Context, id, fileKey string) ([]byte, string, error) {
	raw, err := s.Version(ctx, id)
	if err != nil {
		return nil, "", err
	}
	var manifest struct {
		Files map[string]struct {
			Object   string `json:"object"`
			MIMEType string `json:"mime_type"`
		} `json:"files"`
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return nil, "", err
	}
	meta, ok := manifest.Files[fileKey]
	if !ok || meta.Object == "" {
		return nil, "", ErrNotFound
	}
	data, err := s.Object(ctx, meta.Object)
	if err != nil {
		return nil, "", err
	}
	return data, meta.MIMEType, nil
}

// ShowcaseFile resolves the sheet or html file from a showcase manifest.
func (s *Store) ShowcaseFile(ctx context.Context, id, fileKey string) ([]byte, string, error) {
	raw, err := s.Showcase(ctx, id)
	if err != nil {
		return nil, "", err
	}
	var manifest struct {
		Files map[string]struct {
			Object   string `json:"object"`
			MIMEType string `json:"mime_type"`
		} `json:"files"`
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return nil, "", err
	}
	meta, ok := manifest.Files[fileKey]
	if !ok || meta.Object == "" {
		return nil, "", ErrNotFound
	}
	data, err := s.Object(ctx, meta.Object)
	if err != nil {
		return nil, "", err
	}
	return data, meta.MIMEType, nil
}
