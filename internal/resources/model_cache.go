package resources

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/vrooli/api-core/retention"
	"github.com/vrooli/vrooli/internal/artifactlock"
	runtimestorage "github.com/vrooli/vrooli/internal/resources/runtime/storage"
	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
)

const modelCacheOwnerCommand = "vrooli resource acquisition model-cache"
const modelCacheArtifactsOwnerCommand = "vrooli resource acquisition model-cache-artifacts"

type ModelCacheUsage struct {
	LastActivity time.Time `json:"last_activity"`
	Event        string    `json:"event"`
	Content      string    `json:"content_fingerprint"`
	Pinned       bool      `json:"pinned"`
}

type ModelCachePreview struct {
	Resource       string    `json:"resource"`
	Entry          string    `json:"entry"`
	Eligible       bool      `json:"eligible"`
	Reason         string    `json:"reason"`
	Bytes          int64     `json:"bytes"` // estimated reclaimable file allocation
	MinIdleSeconds int64     `json:"min_idle_seconds"`
	LastActivity   time.Time `json:"last_activity"`
	Pinned         bool      `json:"pinned"`
	Snapshot       string    `json:"snapshot_sha256"`
}

type ModelCacheResult struct {
	Preview ModelCachePreview `json:"preview"`
	Removed bool              `json:"removed"`
}

type modelCacheStore struct {
	manifest               ResourceManifest
	entryName, root, state string
	age                    time.Duration
	now                    func() time.Time
	running                func() (bool, error)
}

// The model-cache usage events a lifetime records. Cleanup reads the last one
// back by value, so they are stored vocabulary.
const (
	modelCacheEventStarted   = "started"
	modelCacheEventStopped   = "stopped"
	modelCacheEventInstalled = "installed"
)

func modelCacheEntry(manifest ResourceManifest, name string) (ResourceStorageEntry, time.Duration, error) {
	if name == "" || strings.ContainsAny(name, `/\\:`) || name == "." || name == ".." {
		return ResourceStorageEntry{}, 0, fmt.Errorf("invalid model-cache entry identifier")
	}
	if manifest.Storage == nil || manifest.ManagedService == nil {
		return ResourceStorageEntry{}, 0, fmt.Errorf("resource has no owned model cache")
	}
	entry, ok := manifest.Storage.Entries[name]
	if !ok || entry.Reclaim == nil || (entry.Reclaim.Command != modelCacheOwnerCommand+" "+manifest.Name && entry.Reclaim.Command != modelCacheArtifactsOwnerCommand+" "+manifest.Name) || entry.Reclaim.Pruner != "custom" || entry.Budget == nil || entry.Class != "data" || entry.Kind != "dir" {
		return entry, 0, fmt.Errorf("storage entry does not delegate model-cache retention to this owner")
	}
	if !validModelCachePath(entry.Subpath) || strings.Contains(entry.Subpath, "/") {
		return entry, 0, fmt.Errorf("model cache requires one named child of the owned data directory")
	}
	for _, path := range entry.Reclaim.GeneratedFiles {
		if !validModelCachePath(path) {
			return entry, 0, fmt.Errorf("model-cache generated_files requires exact relative file paths")
		}
	}
	if len(entry.Reclaim.ArtifactNames) > 0 {
		if len(entry.Reclaim.GeneratedFiles) > 0 {
			return entry, 0, fmt.Errorf("model-cache artifact selection cannot be combined with generated_files")
		}
		selected := map[string]bool{}
		for _, name := range entry.Reclaim.ArtifactNames {
			if strings.TrimSpace(name) == "" || selected[name] {
				return entry, 0, fmt.Errorf("model-cache artifact_names must be unique non-empty names")
			}
			selected[name] = true
		}
		artifacts := map[string]resourcedeployment.ManagedServiceDataArtifact{}
		artifactCounts := map[string]int{}
		for _, artifact := range manifest.ManagedService.DataArtifacts {
			artifacts[artifact.Name] = artifact
			artifactCounts[artifact.Name]++
		}
		group := ""
		for name := range selected {
			artifact, ok := artifacts[name]
			if !ok || artifactCounts[name] != 1 || artifact.AcquisitionMode != "on-demand" || strings.TrimSpace(artifact.Group) == "" {
				return entry, 0, fmt.Errorf("model-cache artifact %q must name an on-demand data artifact", name)
			}
			if group != "" && group != artifact.Group {
				return entry, 0, fmt.Errorf("model-cache artifact_names must belong to one on-demand data group")
			}
			group = artifact.Group
			path := filepath.Clean(filepath.FromSlash(artifact.Path))
			rel, err := filepath.Rel(entry.Subpath, path)
			if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
				return entry, 0, fmt.Errorf("model-cache artifact %q must be inside the owned storage entry", name)
			}
		}
	}
	age, err := retention.ParseAge(entry.Budget.MaxAge)
	if err != nil || age <= 0 {
		return entry, 0, fmt.Errorf("model cache requires a positive declared max_age")
	}
	return entry, age, nil
}

func validModelCachePath(path string) bool {
	return fs.ValidPath(path) && path != "." && !strings.ContainsAny(path, `\:*?[]`)
}

func validateModelCacheOwnerRoute(manifest ResourceManifest, entryName string, selective bool) error {
	if _, _, err := modelCacheEntry(manifest, entryName); err != nil {
		return err
	}
	entry := manifest.Storage.Entries[entryName]
	declared := entry.Reclaim.Command
	if selective {
		if declared != modelCacheArtifactsOwnerCommand+" "+manifest.Name || len(entry.Reclaim.ArtifactNames) == 0 {
			return fmt.Errorf("storage entry does not delegate selective model-cache retention to this owner")
		}
		return nil
	}
	if declared != modelCacheOwnerCommand+" "+manifest.Name || len(entry.Reclaim.ArtifactNames) != 0 {
		return fmt.Errorf("storage entry does not delegate whole-entry model-cache retention to this owner")
	}
	return nil
}

func newModelCacheStore(manifest ResourceManifest, entryName string) (*modelCacheStore, error) {
	entry, age, err := modelCacheEntry(manifest, entryName)
	if err != nil {
		return nil, err
	}
	paths, err := resourceStoragePaths(manifest.Name)
	if err != nil {
		return nil, err
	}
	supervisor := newManagedServiceSupervisor(filepath.Join(paths.StateDir, managedServiceStateFile), filepath.Join(paths.LogsDir, "service.log"))
	return &modelCacheStore{
		manifest: manifest, entryName: entryName, root: filepath.Join(paths.DataDir, entry.Subpath),
		state: filepath.Join(paths.StateDir, "model-cache-"+entryName+".json"), age: age, now: time.Now,
		running: func() (bool, error) { _, running, err := supervisor.Status(); return running, err },
	}, nil
}

func (s *modelCacheStore) content(selectionAware bool) string {
	entry := s.manifest.Storage.Entries[s.entryName]
	identity := []any{s.manifest.ManagedService.DataArtifacts, entry.Reclaim.GeneratedFiles}
	if selectionAware {
		identity = append(identity, entry.Reclaim.ArtifactNames)
	}
	data, _ := json.Marshal(identity)
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

// usageContent binds selective idle evidence to the selected artifacts and
// owned storage entry. The preview snapshot still includes the full manifest
// declaration so changes affecting which paths are safe to remove force review.
func (s *modelCacheStore) usageContent() string {
	entry := s.manifest.Storage.Entries[s.entryName]
	if len(entry.Reclaim.ArtifactNames) == 0 {
		return s.content(true)
	}
	var selected []resourcedeployment.ManagedServiceDataArtifact
	for _, artifact := range s.manifest.ManagedService.DataArtifacts {
		if slices.Contains(entry.Reclaim.ArtifactNames, artifact.Name) {
			selected = append(selected, artifact)
		}
	}
	sort.Slice(selected, func(i, j int) bool { return selected[i].Name < selected[j].Name })
	data, _ := json.Marshal([]any{"selective-model-cache-v1", s.manifest.Name, s.entryName, entry.Subpath, selected})
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

func (s *modelCacheStore) knownContent(content string) bool {
	return content == s.usageContent() || content == s.content(true) ||
		len(s.manifest.Storage.Entries[s.entryName].Reclaim.ArtifactNames) == 0 && content == s.content(false)
}

func (s *modelCacheStore) usage() (ModelCacheUsage, error) {
	var usage ModelCacheUsage
	info, err := os.Lstat(s.state)
	if os.IsNotExist(err) {
		return usage, nil
	}
	if err != nil {
		return usage, err
	}
	if !info.Mode().IsRegular() {
		return usage, fmt.Errorf("model-cache usage state is not a regular owned file")
	}
	// Repair legacy root-owned state only when this exact owner path is invoked
	// through sudo. The helper is a no-op for ordinary calls and confines its
	// ownership change to the invoking user's runtime home.
	if _, err := runtimestorage.RepairRootOwnedFileForInvokingUser(s.state); err != nil {
		return usage, fmt.Errorf("repair model-cache usage ownership: %w", err)
	}
	data, err := os.ReadFile(s.state)
	if os.IsNotExist(err) {
		return usage, nil
	}
	if err != nil {
		return usage, err
	}
	if len(data) > 65536 {
		return usage, fmt.Errorf("model-cache state exceeds 64KiB")
	}
	if err := json.Unmarshal(data, &usage); err != nil {
		return usage, fmt.Errorf("corrupt model-cache usage: %w", err)
	}
	return usage, nil
}

func (s *modelCacheStore) save(usage ModelCacheUsage) error {
	data, err := json.Marshal(usage)
	if err != nil {
		return err
	}
	return runtimestorage.WriteFileAtomic(s.state, data, 0o600)
}

func (s *modelCacheStore) note(event string) error {
	usage, err := s.usage()
	if err != nil {
		return err
	}
	running, err := s.running()
	if err != nil {
		return err
	}
	if running {
		event = modelCacheEventStarted
	}
	usage.LastActivity, usage.Content, usage.Event = s.now().UTC(), s.usageContent(), event
	return s.save(usage)
}

// ModelCache retains lifecycle and acquisition fences until the exact preview
// has been revalidated and applied. It never stops a resource to reclaim disk.
func (c *Controller) ModelCache(ctx context.Context, name, entry string, pin *bool, reviewed *ModelCachePreview) (ModelCacheResult, error) {
	return c.modelCache(ctx, name, entry, pin, reviewed, false)
}

// ModelCacheArtifacts is the versioned owner route for selective, exact
// on-demand artifact retention. Keeping a distinct command identity makes an
// older binary that knows only whole-entry eviction fail closed.
func (c *Controller) ModelCacheArtifacts(ctx context.Context, name, entry string, pin *bool, reviewed *ModelCachePreview) (ModelCacheResult, error) {
	return c.modelCache(ctx, name, entry, pin, reviewed, true)
}

func (c *Controller) modelCache(ctx context.Context, name, entry string, pin *bool, reviewed *ModelCachePreview, selective bool) (ModelCacheResult, error) {
	manifest, err := c.ResourceManifest(name)
	if err != nil {
		return ModelCacheResult{}, err
	}
	if err := validateModelCacheOwnerRoute(manifest, entry, selective); err != nil {
		return ModelCacheResult{}, err
	}
	release, err := acquireManagedLifecycleLocks(ctx, manifest)
	if err != nil {
		return ModelCacheResult{}, err
	}
	defer release()
	releaseData, err := artifactlock.AcquireContext(ctx, "resource-data:"+manifest.Name)
	if err != nil {
		return ModelCacheResult{}, err
	}
	defer releaseData()
	store, err := newModelCacheStore(manifest, entry)
	if err != nil {
		return ModelCacheResult{}, err
	}
	if pin != nil {
		if reviewed != nil {
			return ModelCacheResult{}, fmt.Errorf("pin and apply must be separate operations")
		}
		usage, err := store.usage()
		if err != nil {
			return ModelCacheResult{}, err
		}
		usage.Pinned = *pin
		if err := store.save(usage); err != nil {
			return ModelCacheResult{}, err
		}
	}
	if reviewed != nil {
		return store.apply(*reviewed)
	}
	p, err := store.preview()
	return ModelCacheResult{Preview: p}, err
}

// Caller already holds resource-data. A successful acquisition starts a fresh
// window even when weights were reacquired after an earlier retention sweep.
func noteModelCachesLocked(manifest ResourceManifest, event string, acquired []resourcedeployment.ManagedServiceDataArtifact) error {
	if manifest.Storage == nil {
		return nil
	}
	for name, entry := range manifest.Storage.Entries {
		if entry.Reclaim == nil || (entry.Reclaim.Command != modelCacheOwnerCommand+" "+manifest.Name && entry.Reclaim.Command != modelCacheArtifactsOwnerCommand+" "+manifest.Name) {
			continue
		}
		if len(acquired) > 0 && len(entry.Reclaim.ArtifactNames) > 0 &&
			!slices.ContainsFunc(acquired, func(artifact resourcedeployment.ManagedServiceDataArtifact) bool {
				return slices.Contains(entry.Reclaim.ArtifactNames, artifact.Name)
			}) {
			continue
		}
		store, err := newModelCacheStore(manifest, name)
		if err != nil {
			return err
		}
		if err := store.note(event); err != nil {
			return err
		}
	}
	return nil
}

func noteModelCaches(ctx context.Context, manifest ResourceManifest, event string) error {
	release, err := artifactlock.AcquireContext(ctx, "resource-data:"+manifest.Name)
	if err != nil {
		return err
	}
	defer release()
	return noteModelCachesLocked(manifest, event, nil)
}

// Called while the selected member's group lock is held. Retention is an
// opportunistic owner action at model activation, never a private scenario
// deleter and never a reason to stop a running peer. Unknown history is kept.
func pruneIdleExclusiveModelCaches(ctx context.Context, controller *Controller, selected ResourceManifest) error {
	if selected.Lifecycle.ExclusiveGroup == "" {
		return nil
	}
	items, err := controller.Discover()
	if err != nil {
		return err
	}
	for _, item := range items {
		if item.Name == selected.Name {
			continue
		}
		peer, err := controller.ResourceManifest(item.Name)
		if err != nil || peer.Lifecycle.ExclusiveGroup != selected.Lifecycle.ExclusiveGroup || peer.Storage == nil {
			continue
		}
		for name, entry := range peer.Storage.Entries {
			if entry.Reclaim == nil || entry.Reclaim.Command != modelCacheOwnerCommand+" "+peer.Name {
				continue
			}
			if err := pruneIdlePeerModelCache(ctx, peer, name); err != nil {
				return err
			}
		}
	}
	return nil
}

func pruneIdlePeerModelCache(ctx context.Context, peer ResourceManifest, entry string) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	release, err := acquireManagedServiceLifecycleLock(ctx, peer.Name)
	if err != nil {
		return err
	}
	defer release()
	releaseData, err := artifactlock.AcquireContext(ctx, "resource-data:"+peer.Name)
	if err != nil {
		return err
	}
	defer releaseData()
	store, err := newModelCacheStore(peer, entry)
	if err != nil {
		return err
	}
	p, err := store.preview()
	if err != nil || !p.Eligible {
		return err
	}
	result, err := store.apply(p)
	if err == nil && result.Removed {
		_, _ = fmt.Fprintf(os.Stderr, "model-cache retention: reclaimed %d bytes from inactive %s/%s\n", p.Bytes, peer.Name, entry)
	}
	return err
}
