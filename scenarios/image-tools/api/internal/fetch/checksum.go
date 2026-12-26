package fetch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"image-tools/internal/smoke"
)

// ValidSHA256 reports whether value is a complete hexadecimal SHA-256 digest.
func ValidSHA256(value string) bool {
	if len(value) != sha256.Size*2 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

// HashFile returns the sha256 (hex) and byte size of the file at p.
func HashFile(p string) (sum string, size int64, err error) {
	return hashFileContext(context.Background(), p)
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(p)
}

func hashFileContext(ctx context.Context, p string) (sum string, size int64, err error) {
	h := sha256.New()
	n, err := hashInto(ctx, p, h)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

func hashInto(ctx context.Context, path string, digest io.Writer) (int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(digest, contextReader{ctx, f})
	return n, errors.Join(err, f.Close())
}

// TreeManifestHash computes a deterministic integrity hash over every regular
// file under dir: sha256 of the sorted "relpath\x00filesha256\n" lines. It is the
// multi-file analogue of a single artifact's sha256 — stable across re-fetches of
// the same immutable revision, sensitive to any changed/added/removed file. The
// HuggingFace cache bookkeeping dir (.cache) and the root load-smoke verdict file are excluded. Returns the hash and
// the total bytes of the hashed files.
func TreeManifestHash(dir string) (string, int64, error) {
	manifest, err := readTreeManifest(dir)
	return manifest.checksum, manifest.size, err
}

type treeManifest struct {
	checksum string
	size     int64
	files    map[string]string
}

func readTreeManifest(dir string) (treeManifest, error) {
	return readTreeManifestContext(context.Background(), dir)
}

func readTreeManifestContext(ctx context.Context, dir string) (treeManifest, error) {
	manifest := treeManifest{files: make(map[string]string)}

	verdict := filepath.Join(dir, smoke.VerdictFile)
	walkErr := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err := errors.Join(ctx.Err(), err); err != nil {
			return err
		}
		if d.IsDir() && d.Name() == ".cache" {
			return filepath.SkipDir
		}
		if !d.Type().IsRegular() || p == verdict {
			return nil
		}
		sum, size, hErr := hashFileContext(ctx, p)
		if hErr != nil {
			return hErr
		}
		rel, relErr := filepath.Rel(dir, p)
		if relErr != nil {
			return relErr
		}
		name := filepath.ToSlash(rel)

		manifest.files[name] = sum
		manifest.size += size
		return nil
	})
	if walkErr != nil {
		return treeManifest{}, walkErr
	}
	if len(manifest.files) == 0 {
		return treeManifest{}, fmt.Errorf("repo snapshot is empty")
	}

	manifest.checksum = manifest.digest()
	return manifest, nil
}

func (manifest treeManifest) digest() string {
	h := sha256.New()
	for _, name := range slices.Sorted(maps.Keys(manifest.files)) {
		fmt.Fprintf(h, "%s\x00%s\n", name, manifest.files[name])
	}
	return hex.EncodeToString(h.Sum(nil))
}
