package resources

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/vrooli/binaryfetch"
	"github.com/vrooli/vrooli/internal/artifactlock"
	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
)

// Cache recipe identity changes with the compiled acquisition recipe. A local
// wrapper edit leaves unchanged runtime/wheel parts reusable; changing the
// owner recipe invalidates them without a second hand-maintained version pin.
//
//go:embed managed_compose_recipe.go
var composeRecipe []byte

type (
	composeStepCache struct {
		root, resource string
		lockRoot       string
		offline        bool
	}
	offlineComposeKey  struct{}
	compressComposeKey struct{}
)

// WithOfflineCompose requires every external compose part to be in the
// verified owner cache. It never treats an installed expanded tree as a cache.
func WithOfflineCompose(ctx context.Context) context.Context {
	return context.WithValue(ctx, offlineComposeKey{}, true)
}

// WithCompressedComposeCache opts a candidate run into rewriting verified
// wheel caches. Older installations cannot reuse these keys offline.
func WithCompressedComposeCache(ctx context.Context) context.Context {
	return context.WithValue(ctx, compressComposeKey{}, true)
}

func composeManagedServiceArtifactWithCache(ctx context.Context, name string, target binaryfetch.AcquisitionTarget, resourceRoot, artifactRoot string) error {
	if admitted, _ := ctx.Value(admittedArtifactStageKey{}).(bool); admitted {
		// The gateway reserves bulk disk space beside the installed artifact.
		// Compose there directly so an independently mounted cache stays metadata-only.
		if _, err := binaryfetch.PlanCompositionCapacity(target.Compose); err != nil {
			return err
		}
		return composeManagedServiceArtifact(ctx, target, resourceRoot, artifactRoot)
	}
	paths, err := resourceStoragePaths(name)
	if err != nil {
		return err
	}
	lockRoot := filepath.Join(paths.StateDir, "compose-locks")
	unlock, err := acquireComposeCacheOwnerLock(ctx, lockRoot)
	if err != nil {
		return err
	}
	defer unlock()
	offline, _ := ctx.Value(offlineComposeKey{}).(bool)
	return composeManagedServiceArtifactCached(ctx, target, resourceRoot, artifactRoot, &composeStepCache{root: filepath.Join(paths.CacheDir, "compose"), resource: name, offline: offline, lockRoot: lockRoot})
}

func acquireComposeCacheOwnerLock(ctx context.Context, lockRoot string) (func(), error) {
	return artifactlock.AcquireWithPathContext(ctx, "compose-owner:"+lockRoot, func(string) (string, error) {
		return filepath.Join(lockRoot, "owner.lock"), nil
	})
}

func (cache composeStepCache) key(step binaryfetch.ComposeStep, resourceRoot string) (resourcedeployment.ArtifactCacheKey, error) {
	h := sha256.New()
	h.Write(composeRecipe)
	b, err := json.Marshal(step)
	if err != nil {
		return resourcedeployment.ArtifactCacheKey{}, err
	}
	h.Write(b)
	if step.Kind == "python-wheels" {
		// The entire hash lock, rather than a filename or package list, identifies
		// the closure. Only already-validated, resource-owned inputs reach here.
		b, err := os.ReadFile(filepath.Join(resourceRoot, filepath.FromSlash(step.Lockfile)))
		if err != nil {
			return resourcedeployment.ArtifactCacheKey{}, err
		}
		h.Write(b)
	}
	return resourcedeployment.ArtifactCacheKey{Resource: cache.resource, Version: "compose-part", Platform: resourcedeployment.Platform{OS: runtime.GOOS, Arch: runtime.GOARCH}, SourceIdentity: hex.EncodeToString(h.Sum(nil))}, nil
}

func (cache composeStepCache) stage(ctx context.Context, step binaryfetch.ComposeStep, resourceRoot, dest string, build func(string) error) error {
	key, err := cache.key(step, resourceRoot)
	if err != nil {
		return err
	}
	// The cache package already owns verification, staging and atomic publish.
	// Add the existing cross-process owner lock for independent CLI callers.
	unlock, err := artifactlock.AcquireWithPathContext(ctx, "compose-"+key.SourceIdentity, func(string) (string, error) { return filepath.Join(cache.lockRoot, key.SourceIdentity+".lock"), nil })
	if err != nil {
		return err
	}
	defer unlock()
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	staging, err := os.MkdirTemp(filepath.Dir(dest), ".compose-part-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(staging)
	artifacts, err := resourcedeployment.StageCachedArtifacts(ctx, cache.root, staging, key, func(ctx context.Context, root string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if cache.offline {
			return errors.New("offline compose requires a verified cached part; network acquisition refused")
		}
		if err := build(filepath.Join(root, "payload")); err != nil {
			return err
		}
		current, err := cache.key(step, resourceRoot)
		if err != nil {
			return err
		}
		if current != key {
			return errors.New("compose inputs changed during cache materialization")
		}
		return nil
	})
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if compress, _ := ctx.Value(compressComposeKey{}).(bool); compress && step.Kind == "python-wheels" && len(artifacts) == 1 && artifacts[0].ArchiveSHA256 == "" {
		if err := resourcedeployment.CompressCachedComposePart(ctx, cache.root, key, composeExclusiveBytes); err != nil {
			return fmt.Errorf("compress %s compose part: %w", step.Role, err)
		}
	}
	if _, err := os.Lstat(dest); !os.IsNotExist(err) {
		return errors.New("compose cache destination must be absent")
	}
	return os.Rename(filepath.Join(staging, "payload"), dest)
}

func composeExclusiveBytes(dir string) int64 {
	uses := map[artifactInode]*artifactFileUse{}
	artifactTreeUsage(dir, uses)
	return reclaimableArtifactBytes(uses)
}

type ComposePartPreview struct {
	Role                  string `json:"role"`
	Kind                  string `json:"kind"`
	CacheState            string `json:"cache_state"`
	CacheFormat           string `json:"cache_format,omitempty"`
	SourceIdentity        string `json:"source_identity"`
	ArchiveDownloadBytes  *int64 `json:"archive_download_bytes,omitempty"`
	NetworkBytes          *int64 `json:"network_bytes"`
	NetworkCapEnforceable bool   `json:"network_cap_enforceable"`
	// The network bound is conditional on offline execution. An online caller
	// may reacquire a part if the verified cache disappears after this preview.
	NetworkBoundMode string `json:"network_bound_mode"`
}

// PreviewComposeCache does not download, build, copy installed trees or invoke
// uv. Unknown byte/peak forecasts stay unknown; offline hits need no network.
func PreviewComposeCache(ctx context.Context, name string, target binaryfetch.AcquisitionTarget, resourceRoot string) ([]ComposePartPreview, error) {
	paths, err := resourceStoragePaths(name)
	if err != nil {
		return nil, err
	}
	cache := composeStepCache{root: filepath.Join(paths.CacheDir, "compose"), resource: name}
	var previews []ComposePartPreview
	for _, step := range target.Compose {
		if step.Kind != "url" && step.Kind != "python-wheels" {
			continue
		}
		key, err := cache.key(step, resourceRoot)
		if err != nil {
			return nil, err
		}
		parts, hit, err := resourcedeployment.InspectCachedArtifacts(ctx, cache.root, key)
		if err != nil {
			return nil, err
		}
		preview := ComposePartPreview{Role: step.Role, Kind: step.Kind, CacheState: "miss", SourceIdentity: key.SourceIdentity, NetworkBoundMode: "offline"}
		// This is the expected identity-encoded payload on an online miss.
		// It excludes transport overhead and is distinct from offline bytes.
		if step.Kind == "url" && step.DownloadBytes > 0 {
			preview.ArchiveDownloadBytes = &step.DownloadBytes
		}
		if hit {
			zero := int64(0)
			preview.CacheState = "hit"
			preview.CacheFormat = "expanded-v1"
			if len(parts) == 1 && parts[0].ArchiveSHA256 != "" {
				preview.CacheFormat = "zip-v2"
			}
			preview.NetworkBytes = &zero
			preview.NetworkCapEnforceable = true
		}
		previews = append(previews, preview)
	}
	return previews, nil
}

func (c *Controller) composeRetentionTarget(ctx context.Context, manifest ResourceManifest) (composeStepCache, []resourcedeployment.ArtifactCacheKey, error) {
	if manifest.ManagedService.Acquisition.Kind != "composed" {
		return composeStepCache{}, nil, nil
	}
	target, _, err := c.managedServiceAcquisitionTargetWithFacts(ctx, manifest)
	if err != nil || target.Unsupported != "" {
		return composeStepCache{}, nil, err
	}
	paths, err := resourceStoragePaths(manifest.Name)
	if err != nil {
		return composeStepCache{}, nil, err
	}
	cache := composeStepCache{root: filepath.Join(paths.CacheDir, "compose"), resource: manifest.Name, lockRoot: filepath.Join(paths.StateDir, "compose-locks")}
	var keys []resourcedeployment.ArtifactCacheKey
	for _, step := range target.Compose {
		if step.Kind != "url" && step.Kind != "python-wheels" {
			continue
		}
		key, err := cache.key(step, filepath.Join(c.Root, "resources", manifest.Name))
		if err != nil {
			return composeStepCache{}, nil, err
		}
		keys = append(keys, key)
	}
	return cache, keys, nil
}

func (c *Controller) manageComposeDuplicates(ctx context.Context, manifest ResourceManifest, apply bool) ([]resourcedeployment.DuplicateCachedTree, int64, error) {
	cache, keys, err := c.composeRetentionTarget(ctx, manifest)
	if err != nil || len(keys) == 0 {
		return nil, 0, err
	}
	unlock, err := acquireComposeCacheOwnerLock(ctx, cache.lockRoot)
	if err != nil {
		return nil, 0, err
	}
	defer unlock()
	duplicates, err := resourcedeployment.PreviewDuplicateCachedTrees(ctx, cache.root, keys)
	if err != nil {
		return nil, 0, err
	}
	uses := map[artifactInode]*artifactFileUse{}
	if !apply {
		for _, duplicate := range duplicates {
			artifactTreeUsage(duplicate.Path, uses)
		}
		return duplicates, reclaimableArtifactBytes(uses), nil
	}
	var removed []resourcedeployment.DuplicateCachedTree
	for _, duplicate := range duplicates {
		if err := cache.removeDuplicate(ctx, duplicate, uses); err != nil {
			return removed, reclaimableArtifactBytes(uses), err
		}
		removed = append(removed, duplicate)
	}
	return removed, reclaimableArtifactBytes(uses), nil
}

func (cache composeStepCache) removeDuplicate(ctx context.Context, duplicate resourcedeployment.DuplicateCachedTree, removedUses map[artifactInode]*artifactFileUse) error {
	for _, key := range []resourcedeployment.ArtifactCacheKey{duplicate.ActiveKey, duplicate.Key} {
		if digest, err := hex.DecodeString(key.SourceIdentity); err != nil || len(digest) != sha256.Size {
			return fmt.Errorf("invalid compose cache source identity")
		}
		unlock, err := artifactlock.AcquireWithPathContext(ctx, "compose-"+key.SourceIdentity, func(string) (string, error) {
			return filepath.Join(cache.lockRoot, key.SourceIdentity+".lock"), nil
		})
		if err != nil {
			return err
		}
		defer unlock()
	}
	if !resourcedeployment.VerifyDuplicateCachedTree(ctx, cache.root, duplicate) {
		return fmt.Errorf("compose cache duplicate changed before removal: %s", duplicate.Path)
	}
	uses := map[artifactInode]*artifactFileUse{}
	artifactTreeUsage(duplicate.Path, uses)
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.RemoveAll(duplicate.Path); err != nil {
		return err
	}
	for inode, use := range uses {
		if previous := removedUses[inode]; previous != nil {
			previous.found += use.found
		} else {
			removedUses[inode] = use
		}
	}
	return nil
}
