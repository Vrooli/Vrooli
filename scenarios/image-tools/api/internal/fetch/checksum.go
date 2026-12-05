package fetch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"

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
	f, err := os.Open(p) //nolint:gosec // path is engine-constructed under Root
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, contextReader{ctx: ctx, reader: f})
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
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
	var paths []string
	walkErr := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == ".cache" {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		// The load-smoke verdict is written into the model directory after the
		// install checksum is recorded; counting it would make every smoked
		// repo-shaped model fail revalidation and force a re-download plan.
		if d.Name() == smoke.VerdictFile && filepath.Dir(p) == dir {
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
		paths = append(paths, name)
		manifest.files[name] = sum
		manifest.size += size
		return nil
	})
	if walkErr != nil {
		return treeManifest{}, walkErr
	}
	if len(paths) == 0 {
		return treeManifest{}, fmt.Errorf("repo snapshot is empty")
	}
	sort.Strings(paths)
	h := sha256.New()
	for _, name := range paths {
		_, _ = io.WriteString(h, name)
		_, _ = h.Write([]byte{0})
		_, _ = io.WriteString(h, manifest.files[name])
		_, _ = h.Write([]byte{'\n'})
	}
	manifest.checksum = hex.EncodeToString(h.Sum(nil))
	return manifest, nil
}
