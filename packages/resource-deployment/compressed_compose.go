package resourcedeployment

import (
	"archive/zip"
	"compress/flate"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/vrooli/binaryfetch"
)

const (
	composeArchive      = "payload.zip"
	packedManifestName  = "artifact-cache-v2.json"
	packedSchemaVersion = "v2"
)

// Expanded keys retain their v1 representation. A v2 key is exactly one
// compressed compose tree, with independent archive and logical tree pins.
func readCacheManifest(dir string) (artifactCacheManifest, bool) {
	var m artifactCacheManifest
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
		return m, false
	}
	path := filepath.Join(dir, artifactCacheManifestName)
	info, err := os.Lstat(path)
	packed := os.IsNotExist(err)
	if packed {
		path = filepath.Join(dir, packedManifestName)
		info, err = os.Lstat(path)
	}
	if err != nil || !info.Mode().IsRegular() || (packed && info.Size() > 65536) {
		return m, false
	}
	data, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(data, &m) != nil || len(m.Artifacts) == 0 {
		return m, false
	}
	if packed {
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) != 2 || entries[1].Name() != composeArchive || !entries[1].Type().IsRegular() {
			return m, false
		}
		return m, m.SchemaVersion == packedSchemaVersion && m.Key.Version == "compose-part" &&
			len(m.Artifacts) == 1 && m.Artifacts[0].Name == "payload" && m.Artifacts[0].ArchiveSHA256 != ""
	}
	for _, a := range m.Artifacts {
		if a.ArchiveSHA256 != "" {
			return m, false
		}
	}
	return m, m.SchemaVersion == artifactCacheSchemaVersion
}

// Compressed parts are restricted to regular wheel trees. Never follow links,
// unpack over existing files, or let a cache record declare its own limits.
func composeArchiveLimits(ctx context.Context) binaryfetch.ExtractOptions {
	return binaryfetch.ExtractOptions{
		Context: ctx, MaxEntries: 250_000, MaxExpandedBytes: 20 << 30, MaxEntryBytes: 2 << 30,
		RejectLinks: true, ExclusiveFiles: true,
		CheckPath: func(name string, dir bool) error {
			if dir {
				name = strings.TrimSuffix(name, "/")
			}
			if !safeCacheArtifactName(name) || strings.Contains(name, "\\") {
				return fmt.Errorf("unsafe compressed compose entry %q", name)
			}
			return nil
		},
	}
}

func verifiedComposeArchive(ctx context.Context, dir string, artifact CachedArtifact) bool {
	path := filepath.Join(dir, composeArchive)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	sum, err := binaryfetch.FileDigestContext(ctx, path)
	if err != nil || sum != artifact.ArchiveSHA256 {
		return false
	}
	if _, err = binaryfetch.InspectArchiveBounded(path, "zip", composeArchiveLimits(ctx)); err != nil {
		return false
	}
	// Inspection and duplicate retention must prove the logical tree pin
	// without expanding a second on-disk tree or trusting the manifest alone.
	z, err := zip.OpenReader(path)
	if err != nil {
		return false
	}
	defer z.Close()
	files := make([]binaryfetch.TreeFile, 0, len(z.File))
	for _, entry := range z.File {
		if entry.FileInfo().IsDir() {
			continue
		}
		reader, err := entry.Open()
		if err != nil {
			return false
		}
		hash := sha256.New()
		n, err := io.Copy(hash, cacheContextReader{ctx: ctx, source: reader})
		reader.Close()
		if err != nil || uint64(n) != entry.UncompressedSize64 {
			return false
		}
		files = append(files, binaryfetch.TreeFile{Path: entry.Name, SHA256: hex.EncodeToString(hash.Sum(nil))})
	}
	tree, err := binaryfetch.DigestTreeFiles(ctx, files)
	return err == nil && tree == artifact.SHA256
}

// Verify the expanded tree independently of the archive checksum before any
// destination becomes visible.
func unpackComposeArchive(ctx context.Context, dir, destination string, artifact CachedArtifact) error {
	if err := os.MkdirAll(filepath.Dir(destination), 0755); err != nil {
		return err
	}
	temp, err := os.MkdirTemp(filepath.Dir(destination), ".compose-unpack-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(temp)
	tree := filepath.Join(temp, "tree")
	if _, err = binaryfetch.ExtractArchiveBounded(filepath.Join(dir, composeArchive), "zip", tree, composeArchiveLimits(ctx)); err != nil {
		return err
	}
	if err = binaryfetch.VerifyArtifactContext(ctx, tree, "dir", artifact.SHA256); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	return ReplaceArtifact(tree, destination)
}

type composeArchiveWriter struct {
	ctx context.Context
	io.Writer
}

func (w composeArchiveWriter) Write(p []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	return w.Writer.Write(p)
}

func writeComposeArchive(ctx context.Context, source, path string) error {
	root, err := os.OpenRoot(source)
	if err != nil {
		return err
	}
	defer root.Close()
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	z := zip.NewWriter(composeArchiveWriter{ctx, f})
	z.RegisterCompressor(zip.Deflate, func(w io.Writer) (io.WriteCloser, error) { return flate.NewWriter(w, flate.BestSpeed) })
	if err = z.AddFS(root.FS()); err == nil {
		err = z.Close()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	return err
}

func verifiedComposePayload(ctx context.Context, dir string, key ArtifactCacheKey) (CachedArtifact, error) {
	real, err := filepath.EvalSymlinks(dir)
	if err != nil || real != dir {
		return CachedArtifact{}, fmt.Errorf("expected a real compose cache directory")
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 2 || !entries[0].Type().IsRegular() {
		return CachedArtifact{}, fmt.Errorf("unexpected compose cache contents")
	}
	artifacts, ok := verifyArtifactCache(ctx, dir, key)
	if err := ctx.Err(); err != nil {
		return CachedArtifact{}, err
	}
	if !ok || len(artifacts) != 1 || artifacts[0].Name != "payload" {
		return CachedArtifact{}, fmt.Errorf("expected a verified compose payload")
	}
	if artifacts[0].ArchiveSHA256 == "" && (entries[1].Name() != "payload" || !entries[1].IsDir()) {
		return CachedArtifact{}, fmt.Errorf("expected an expanded compose tree")
	}
	return artifacts[0], nil
}

// CompressCachedComposePart replaces only a verified, single-payload cache key.
// Callers hold the compose owner and key locks, and must opt in only when all
// consumers understand compressed parts. Installed trees are never inputs.
// The owner supplies physical accounting so a shared or sparse tree cannot
// be replaced by an archive consuming more blocks than the key would free.
func CompressCachedComposePart(ctx context.Context, root string, key ArtifactCacheKey, reclaimable func(string) int64) error {
	dir, err := artifactCacheDirectory(root, key)
	if err != nil {
		return err
	}
	if key.Version != "compose-part" {
		return fmt.Errorf("expected a compose-part key")
	}
	original, err := verifiedComposePayload(ctx, dir, key)
	if err != nil {
		return err
	}
	if original.ArchiveSHA256 != "" {
		return nil
	}
	source := filepath.Join(dir, "payload")
	if reclaimable == nil {
		return fmt.Errorf("compose cache allocation accounting required")
	}
	if reclaimable(source) <= 0 {
		return nil
	}
	tmp, err := os.MkdirTemp(root, ".compose-compress-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	archive := filepath.Join(tmp, composeArchive)
	if err = writeComposeArchive(ctx, source, archive); err != nil {
		return err
	}
	summary, err := binaryfetch.InspectArchiveBounded(archive, "zip", composeArchiveLimits(ctx))
	if err != nil {
		return err
	}
	info, err := os.Stat(archive)
	if err != nil {
		return err
	}
	if info.Size() >= summary.ExpandedBytes || info.Size() >= reclaimable(source) {
		return nil
	}
	packed := original
	packed.ArchiveSHA256, err = binaryfetch.FileDigestContext(ctx, archive)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(artifactCacheManifest{SchemaVersion: packedSchemaVersion, Key: key, Artifacts: []CachedArtifact{packed}}, "", "  ")
	if err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(tmp, packedManifestName), append(data, '\n'), 0644); err != nil {
		return err
	}
	// Read the new manifest and stream every archive member back through
	// the normal verifier. Avoid allocating a second expanded copy on disk.
	if _, ok := verifyArtifactCache(ctx, tmp, key); !ok {
		if err := ctx.Err(); err != nil {
			return err
		}
		return fmt.Errorf("compressed compose readback failed")
	}
	// Recheck the source after the potentially long compression and readback.
	fresh, err := verifiedComposePayload(ctx, dir, key)
	if err != nil {
		return err
	}
	if fresh != original {
		return fmt.Errorf("compose key changed during compression")
	}
	if packedSize := reclaimable(tmp); packedSize <= 0 || packedSize >= reclaimable(source) {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return ReplaceArtifact(tmp, dir)
}
