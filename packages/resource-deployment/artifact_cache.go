package resourcedeployment

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/vrooli/binaryfetch"
)

// ArtifactCacheKey identifies one resource build result. SourceIdentity must
// change whenever any local build input changes; Version and Platform keep
// artifacts from distinct upstream releases and targets isolated.
type ArtifactCacheKey struct {
	Resource       string   `json:"resource"`
	Version        string   `json:"version"`
	Platform       Platform `json:"platform"`
	SourceIdentity string   `json:"source_identity"`
}

// CachedArtifact describes one independently verified file in a cached step.
type CachedArtifact struct {
	Name          string `json:"name"`
	SHA256        string `json:"sha256"`
	ArchiveSHA256 string `json:"archive_sha256,omitempty"`
}

type artifactCacheManifest struct {
	SchemaVersion string           `json:"schema_version"`
	Key           ArtifactCacheKey `json:"key"`
	Artifacts     []CachedArtifact `json:"artifacts"`
}

const (
	artifactCacheManifestName  = "artifact-cache-v1.json"
	artifactCacheSchemaVersion = "v1"
)

var artifactCacheLocks sync.Map

// StageCachedArtifacts reuses a verified per-resource/platform staging step,
// or builds it into an isolated directory and atomically publishes it. The
// caller's output is a union directory: only the files in this key's verified
// manifest are copied there, so unrelated resource failures cannot block it.
func StageCachedArtifacts(ctx context.Context, cacheRoot, outputRoot string, key ArtifactCacheKey, build func(context.Context, string) error) ([]CachedArtifact, error) {
	cacheDir, err := artifactCacheDirectory(cacheRoot, key)
	if err != nil {
		return nil, err
	}
	if build == nil {
		return nil, fmt.Errorf("resource artifact cache build function is required")
	}
	lockValue, _ := artifactCacheLocks.LoadOrStore(cacheDir, make(chan struct{}, 1))
	gate := lockValue.(chan struct{})
	select {
	case gate <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-gate }()
	if artifacts, ok := verifyArtifactCache(ctx, cacheDir, key); ok {
		if err := copyCachedArtifacts(ctx, cacheDir, outputRoot, artifacts); err != nil {
			return nil, err
		}
		return artifacts, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(cacheRoot, 0o755); err != nil {
		return nil, fmt.Errorf("create resource artifact cache: %w", err)
	}
	tmp, err := os.MkdirTemp(cacheRoot, ".resource-artifact-*")
	if err != nil {
		return nil, fmt.Errorf("create resource artifact cache staging directory: %w", err)
	}
	defer os.RemoveAll(tmp)
	if err := build(ctx, tmp); err != nil {
		return nil, err
	}
	artifacts, err := inventoryCachedArtifacts(ctx, tmp)
	if err != nil {
		return nil, err
	}
	if len(artifacts) == 0 {
		return nil, fmt.Errorf("resource artifact cache build produced no artifacts")
	}
	manifestData, err := json.MarshalIndent(artifactCacheManifest{SchemaVersion: artifactCacheSchemaVersion, Key: key, Artifacts: artifacts}, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode resource artifact cache manifest: %w", err)
	}
	if err := os.WriteFile(filepath.Join(tmp, artifactCacheManifestName), append(manifestData, '\n'), 0o644); err != nil {
		return nil, fmt.Errorf("write resource artifact cache manifest: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := os.RemoveAll(cacheDir); err != nil {
		return nil, fmt.Errorf("replace invalid resource artifact cache: %w", err)
	}
	if err := os.Rename(tmp, cacheDir); err != nil {
		return nil, fmt.Errorf("publish resource artifact cache: %w", err)
	}
	if err := copyCachedArtifacts(ctx, cacheDir, outputRoot, artifacts); err != nil {
		return nil, err
	}
	return artifacts, nil
}

func verifyArtifactCache(ctx context.Context, cacheDir string, key ArtifactCacheKey) ([]CachedArtifact, bool) {
	manifest, ok := readCacheManifest(cacheDir)
	if !ok || manifest.Key != key {
		return nil, false
	}
	for _, artifact := range manifest.Artifacts {
		if !safeCacheArtifactName(artifact.Name) {
			return nil, false
		}
		if artifact.ArchiveSHA256 != "" {
			if !verifiedComposeArchive(ctx, cacheDir, artifact) {
				return nil, false
			}
			continue
		}
		digest, err := cacheArtifactDigest(ctx, cacheDir, filepath.Join(cacheDir, filepath.FromSlash(artifact.Name)))
		if err != nil || digest != artifact.SHA256 {
			return nil, false
		}
	}
	return manifest.Artifacts, true
}

func inventoryCachedArtifacts(ctx context.Context, root string) ([]CachedArtifact, error) {
	var artifacts []CachedArtifact
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == root {
			return nil
		}
		if entry.Name() == artifactCacheManifestName || entry.Name() == packedManifestName {
			return fmt.Errorf("resource artifact cache contains unsupported entry %q", path)
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(rel)
		if entry.IsDir() && strings.Contains(name, "/") {
			return nil
		}
		digest, err := cacheArtifactDigest(ctx, root, path)
		if err != nil {
			return err
		}
		artifacts = append(artifacts, CachedArtifact{Name: name, SHA256: digest})
		if entry.IsDir() {
			return filepath.SkipDir
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("inventory resource artifact cache: %w", err)
	}
	sort.Slice(artifacts, func(i, j int) bool { return artifacts[i].Name < artifacts[j].Name })
	return artifacts, nil
}

func cacheArtifactDigest(ctx context.Context, root, path string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		link, err := os.Readlink(path)
		if err != nil {
			return "", err
		}
		if filepath.IsAbs(filepath.FromSlash(link)) {
			return "", fmt.Errorf("cache symlink %q has an absolute target", path)
		}
		resolved := filepath.Clean(filepath.Join(filepath.Dir(path), filepath.FromSlash(link)))
		rel, err := filepath.Rel(root, resolved)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
			return "", fmt.Errorf("cache symlink %q escapes its resource artifact", path)
		}
		actualRoot, err := filepath.EvalSymlinks(root)
		if err != nil {
			return "", err
		}
		actual, err := filepath.EvalSymlinks(path)
		if err != nil {
			return "", fmt.Errorf("cache symlink %q is dangling: %w", path, err)
		}
		rel, err = filepath.Rel(actualRoot, actual)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
			return "", fmt.Errorf("cache symlink %q resolves outside its resource artifact", path)
		}
		sum := sha256.Sum256(append([]byte("symlink\x00"), []byte(link)...))
		return hex.EncodeToString(sum[:]), nil
	}
	if info.IsDir() {
		return binaryfetch.TreeDigestContext(ctx, path)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("resource artifact cache contains unsupported entry %q", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, cacheContextReader{ctx: ctx, source: f}); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func copyCachedArtifacts(ctx context.Context, cacheDir, outputRoot string, artifacts []CachedArtifact) error {
	for _, artifact := range artifacts {
		if !safeCacheArtifactName(artifact.Name) {
			return fmt.Errorf("unsafe cached artifact name %q", artifact.Name)
		}
		source := filepath.Join(cacheDir, filepath.FromSlash(artifact.Name))
		dest := filepath.Join(outputRoot, filepath.FromSlash(artifact.Name))
		if artifact.ArchiveSHA256 != "" {
			return unpackComposeArchive(ctx, cacheDir, dest, artifact)
		}
		if info, err := os.Lstat(source); err != nil {
			return err
		} else if info.IsDir() {
			// The output root is a union of independently staged artifacts. A
			// changed directory artifact must replace its prior tree so entries
			// removed by normalization cannot survive as stale bundle inputs.
			if err := stageVerifiedArtifactTree(ctx, source, dest, artifact.SHA256, true); err != nil {
				return fmt.Errorf("stage cached resource artifact %s: %w", artifact.Name, err)
			}
			continue
		}
		if err := copyCacheEntry(ctx, cacheDir, source, dest); err != nil {
			return fmt.Errorf("copy cached resource artifact %s: %w", artifact.Name, err)
		}
	}
	return nil
}

// StageVerifiedArtifactTree copies a directory to a private sibling and
// publishes it at an absent destination only after the tree matches its pin.
// Callers serialize publication through their artifact owner lock.
func StageVerifiedArtifactTree(ctx context.Context, source, destination, digest string) error {
	return stageVerifiedArtifactTree(ctx, source, destination, digest, false)
}

func stageVerifiedArtifactTree(ctx context.Context, source, destination, digest string, replace bool) error {
	info, err := os.Lstat(source)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("artifact tree source is not a directory")
	}
	rel, err := filepath.Rel(source, destination)
	if err != nil {
		return err
	}
	if rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("artifact tree destination is inside the source")
	}
	parent := filepath.Dir(destination)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(parent, ".artifact-tree-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	tree := filepath.Join(stage, "tree")
	if err := copyCacheEntry(ctx, source, source, tree); err != nil {
		return err
	}
	if err := binaryfetch.VerifyArtifactContext(ctx, tree, "dir", digest); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if replace {
		return ReplaceArtifact(tree, destination)
	}
	if _, err := os.Lstat(destination); !os.IsNotExist(err) {
		if err != nil {
			return err
		}
		return fmt.Errorf("artifact tree destination already exists: %s", destination)
	}
	return os.Rename(tree, destination)
}

// ReplaceArtifact swaps a validated candidate (file or tree)
// into destination, restoring the previous artifact if the swap fails.
func ReplaceArtifact(candidate, destination string) error {
	return replaceArtifactWithRename(candidate, destination, os.Rename)
}

func replaceArtifactWithRename(candidate, destination string, rename func(string, string) error) error {
	parent := filepath.Dir(destination)
	base := filepath.Base(destination)
	backupPath, err := os.MkdirTemp(parent, "."+base+".previous-")
	if err != nil {
		return fmt.Errorf("reserve previous artifact path: %w", err)
	}
	if err := os.Remove(backupPath); err != nil {
		return fmt.Errorf("prepare previous artifact path: %w", err)
	}
	keepBackup := false
	defer func() {
		if !keepBackup {
			_ = os.RemoveAll(backupPath)
		}
	}()

	hadPrevious := false
	if _, err := os.Lstat(destination); err == nil {
		if err := rename(destination, backupPath); err != nil {
			return fmt.Errorf("preserve previous artifact: %w", err)
		}
		hadPrevious = true
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("inspect previous artifact: %w", err)
	}
	if err := rename(candidate, destination); err != nil {
		if hadPrevious {
			if restoreErr := rename(backupPath, destination); restoreErr != nil {
				keepBackup = true
				return fmt.Errorf("commit staged artifact: %w (restore previous artifact from %s: %w)", err, backupPath, restoreErr)
			}
		}
		return fmt.Errorf("commit staged artifact: %w", err)
	}
	return nil
}

func copyCacheEntry(ctx context.Context, root, source, dest string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	info, err := os.Lstat(source)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		if _, err := cacheArtifactDigest(ctx, root, source); err != nil {
			return err
		}
		link, err := os.Readlink(source)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		if existing, err := os.Lstat(dest); err == nil {
			if existing.Mode()&os.ModeSymlink != 0 {
				if existingTarget, readErr := os.Readlink(dest); readErr == nil && existingTarget == link {
					return nil
				}
			}
			if existing.IsDir() {
				return fmt.Errorf("cannot replace directory with cached symlink %q", dest)
			}
			if err := os.Remove(dest); err != nil {
				return err
			}
		} else if !os.IsNotExist(err) {
			return err
		}
		return os.Symlink(link, dest)
	}
	if info.IsDir() {
		if err := os.MkdirAll(dest, info.Mode().Perm()); err != nil {
			return err
		}
		entries, err := os.ReadDir(source)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if err := copyCacheEntry(ctx, root, filepath.Join(source, entry.Name()), filepath.Join(dest, entry.Name())); err != nil {
				return err
			}
		}
		return nil
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("unsupported artifact entry %q", source)
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, info.Mode().Perm())
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, cacheContextReader{ctx: ctx, source: in})
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}

func safeCacheArtifactName(name string) bool {
	clean := filepath.Clean(filepath.FromSlash(name))
	return name != "" && filepath.ToSlash(clean) == name && clean != "." && !filepath.IsAbs(clean) && clean != ".." && !strings.HasPrefix(clean, ".."+string(filepath.Separator))
}

func artifactCacheDirectory(cacheRoot string, key ArtifactCacheKey) (string, error) {
	if strings.TrimSpace(key.Resource) == "" || strings.TrimSpace(key.Version) == "" || strings.TrimSpace(key.SourceIdentity) == "" || key.Platform.OS == "" || key.Platform.Arch == "" {
		return "", fmt.Errorf("resource artifact cache key requires resource, version, platform, and source identity")
	}
	keyJSON, err := json.Marshal(key)
	if err != nil {
		return "", fmt.Errorf("encode resource artifact cache key: %w", err)
	}
	keyDigest := sha256.Sum256(keyJSON)
	return filepath.Join(cacheRoot, hex.EncodeToString(keyDigest[:])), nil
}

// InspectCachedArtifacts verifies the existing cache without materializing or
// building anything. A miss is never proof that an installed tree is a cache.
func InspectCachedArtifacts(ctx context.Context, cacheRoot string, key ArtifactCacheKey) ([]CachedArtifact, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	path, err := artifactCacheDirectory(cacheRoot, key)
	if err != nil {
		return nil, false, err
	}
	artifacts, hit := verifyArtifactCache(ctx, path, key)
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	return artifacts, hit, nil
}

type DuplicateCachedTree struct {
	Path       string           `json:"path"`
	Key        ArtifactCacheKey `json:"key"`
	ActiveKey  ArtifactCacheKey `json:"active_key"`
	TreeSHA256 string           `json:"tree_sha256"`
}

// VerifyDuplicateCachedTree rechecks both keys after the caller has locked
// them. The candidate must still be a distinct directory under the same root.
func VerifyDuplicateCachedTree(ctx context.Context, root string, duplicate DuplicateCachedTree) bool {
	path, err := artifactCacheDirectory(root, duplicate.Key)
	if err != nil || path != duplicate.Path || duplicate.Key == duplicate.ActiveKey {
		return false
	}
	for _, key := range []ArtifactCacheKey{duplicate.Key, duplicate.ActiveKey} {
		artifacts, ok, err := InspectCachedArtifacts(ctx, root, key)
		if err != nil || !ok || len(artifacts) != 1 || artifacts[0].Name != "payload" || artifacts[0].SHA256 != duplicate.TreeSHA256 {
			return false
		}
	}
	return true
}

// PreviewDuplicateCachedTrees lists inactive keys with the same verified
// payload as an active key. It does not authorize deletion.
func PreviewDuplicateCachedTrees(ctx context.Context, root string, active []ArtifactCacheKey) ([]DuplicateCachedTree, error) {
	if len(active) == 0 {
		return nil, nil
	}
	protected := map[string]bool{}
	payloads := map[string]ArtifactCacheKey{}
	for _, key := range active {
		path, err := artifactCacheDirectory(root, key)
		if err != nil {
			return nil, err
		}
		protected[path] = true
		if artifacts, hit := verifyArtifactCache(ctx, path, key); hit && len(artifacts) == 1 && artifacts[0].Name == "payload" {
			payloads[artifacts[0].SHA256] = key
		}
	}
	entries, err := os.ReadDir(root)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var duplicates []DuplicateCachedTree
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		path := filepath.Join(root, entry.Name())
		if !entry.IsDir() || protected[path] {
			continue
		}
		manifest, valid := readCacheManifest(path)
		if !valid || len(manifest.Artifacts) != 1 ||
			manifest.Artifacts[0].Name != "payload" {
			continue
		}
		digest := manifest.Artifacts[0].SHA256
		activeKey, matches := payloads[digest]
		if !matches {
			continue
		}
		key := manifest.Key
		if key.Resource != active[0].Resource || key.Version != active[0].Version || key.Platform != active[0].Platform {
			continue
		}
		expectedPath, err := artifactCacheDirectory(root, key)
		if err != nil || expectedPath != path {
			continue
		}
		if _, hit := verifyArtifactCache(ctx, path, key); hit {
			duplicates = append(duplicates, DuplicateCachedTree{Path: path, Key: key, ActiveKey: activeKey, TreeSHA256: digest})
		}
	}
	return duplicates, ctx.Err()
}

type cacheContextReader struct {
	ctx    context.Context
	source io.Reader
}

func (r cacheContextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.source.Read(p)
}
