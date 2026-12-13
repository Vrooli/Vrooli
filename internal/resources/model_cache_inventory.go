package resources

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type modelCacheFile struct {
	Path          string
	Size          int64
	Modified      int64
	Mode          fs.FileMode
	Device, Inode uint64
	Links         uint64
	Allocated     int64
}

type modelCacheInventory struct {
	files    []modelCacheFile
	dirs     []modelCacheFile
	selected []string
	bytes    int64
	blocked  bool
}

func (s *modelCacheStore) preview() (ModelCachePreview, error) {
	data, cache, err := s.openCache()
	if err != nil && !os.IsNotExist(err) {
		return ModelCachePreview{}, err
	}
	if data != nil {
		defer data.Close()
		defer cache.Close()
	}
	p, _, err := s.inspectInventory(cache)
	return p, err
}

func (s *modelCacheStore) openCache() (*os.Root, *os.Root, error) {
	data, err := os.OpenRoot(filepath.Dir(s.root))
	if err != nil {
		return nil, nil, err
	}
	cache, err := openModelCacheRoot(data, filepath.Base(s.root))
	if err != nil {
		data.Close()
		return nil, nil, err
	}
	return data, cache, nil
}

func openModelCacheRoot(data *os.Root, path string) (*os.Root, error) {
	info, err := data.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("model cache root is not an owned directory")
	}
	cache, err := data.OpenRoot(path)
	if err != nil {
		return nil, err
	}
	opened, err := cache.Stat(".")
	if err != nil || !os.SameFile(info, opened) {
		cache.Close()
		return nil, fmt.Errorf("model cache root changed while opening")
	}
	return cache, nil
}

// inspectInventory returns the preview and exact paths seen during a walk
// anchored at the same cache root that apply uses.
func (s *modelCacheStore) inspectInventory(cache *os.Root) (ModelCachePreview, modelCacheInventory, error) {
	var inventory modelCacheInventory
	usage, err := s.usage()
	if err != nil {
		return ModelCachePreview{}, inventory, err
	}
	p := ModelCachePreview{Resource: s.manifest.Name, Entry: s.entryName, Pinned: usage.Pinned, LastActivity: usage.LastActivity, MinIdleSeconds: int64(s.age / time.Second)}
	running, err := s.running()
	if err != nil {
		return p, inventory, err
	}
	switch {
	case running:
		p.Reason = "resource is running"
	case usage.Pinned:
		p.Reason = "model cache is pinned"
	case usage.LastActivity.IsZero() || !s.knownContent(usage.Content):
		p.Reason = "usage or model identity is unknown"
	case usage.Event != modelCacheEventStopped && usage.Event != modelCacheEventInstalled:
		p.Reason = "last active lifetime has no confirmed stop; use normal resource stop first"
	case s.now().Sub(usage.LastActivity) < s.age:
		p.Reason = "declared idle retention has not elapsed"
	default:
		p.Eligible = true
	}
	if cache == nil {
		p.Eligible, p.Reason = false, "model cache is absent"
		return p, inventory, nil
	}
	inventory, err = s.inventory(cache)
	if err != nil {
		return p, inventory, err
	}
	switch {
	case inventory.blocked:
		p.Eligible, p.Reason = false, "cache contains undeclared or special files"
	case len(inventory.selected) == 0:
		p.Eligible, p.Reason = false, "selected model cache is absent"
	}
	p.Bytes = inventory.bytes
	snapshot, err := json.Marshal([]any{usage, s.content(true), inventory.dirs, inventory.files})
	if err != nil {
		return p, inventory, err
	}
	p.Snapshot = fmt.Sprintf("%x", sha256.Sum256(snapshot))
	return p, inventory, nil
}

func (s *modelCacheStore) inventory(cache *os.Root) (modelCacheInventory, error) {
	var inventory modelCacheInventory
	entry := s.manifest.Storage.Entries[s.entryName]
	root := filepath.Base(s.root)
	info, err := cache.Stat(".")
	if err != nil {
		return inventory, err
	}
	rootInode, _, _ := artifactFileIdentity(info)

	selectedNames := make(map[string]bool, len(entry.Reclaim.ArtifactNames))
	for _, name := range entry.Reclaim.ArtifactNames {
		selectedNames[name] = true
	}
	wholeEntry := len(selectedNames) == 0
	expectedFiles := map[string]bool{}
	expectedDirs := map[string]bool{".": true}
	declareFile := func(path string, selected bool) error {
		for _, name := range []string{path, path + ".sha256"} {
			if current, exists := expectedFiles[name]; exists && current != selected {
				return fmt.Errorf("model cache has conflicting selection for path %q", name)
			}
			expectedFiles[name] = selected
		}
		for dir := filepath.Dir(path); dir != "."; dir = filepath.Dir(dir) {
			expectedDirs[dir] = true
		}
		return nil
	}
	for _, artifact := range s.manifest.ManagedService.DataArtifacts {
		path := filepath.Clean(filepath.FromSlash(artifact.Path))
		if relative, inside := strings.CutPrefix(path, root+string(filepath.Separator)); inside {
			if !validModelCachePath(filepath.ToSlash(relative)) {
				return inventory, fmt.Errorf("model-cache artifact %q requires an exact relative file path", artifact.Name)
			}
			if err := declareFile(relative, wholeEntry || selectedNames[artifact.Name]); err != nil {
				return inventory, err
			}
		}
	}
	for _, file := range entry.Reclaim.GeneratedFiles {
		if !validModelCachePath(file) {
			return inventory, fmt.Errorf("model-cache generated_files requires exact relative file paths")
		}
		if err := declareFile(filepath.FromSlash(file), wholeEntry); err != nil {
			return inventory, err
		}
	}
	if len(expectedFiles) == 0 {
		return inventory, fmt.Errorf("model cache has no declared model files")
	}

	uses := map[artifactInode]*artifactFileUse{}
	pathCount := 0
	err = fs.WalkDir(cache.FS(), ".", func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return fmt.Errorf("read model cache path %q: %w", path, walkErr)
		}
		path = filepath.FromSlash(path)
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("model cache contains a symlink")
		}
		stat, err := entry.Info()
		if err != nil {
			return fmt.Errorf("read model cache metadata for %q: %w", path, err)
		}
		key, links, allocated := artifactFileIdentity(stat)
		if rootInode != (artifactInode{}) && key.dev != rootInode.dev {
			return fmt.Errorf("model cache crosses a filesystem boundary at %q", path)
		}
		record := modelCacheFile{Path: path, Size: stat.Size(), Modified: stat.ModTime().UnixNano(), Mode: stat.Mode(), Device: key.dev, Inode: key.ino, Links: links, Allocated: allocated}
		pathCount++
		if pathCount > 100000 {
			return fmt.Errorf("model-cache inventory exceeds 100000 paths")
		}
		if entry.IsDir() {
			if !expectedDirs[path] {
				inventory.blocked = true
				return fs.SkipDir
			}
			inventory.dirs = append(inventory.dirs, record)
			return nil
		}
		inventory.files = append(inventory.files, record)
		selected, declared := expectedFiles[path]
		if !stat.Mode().IsRegular() || !declared {
			inventory.blocked = true
			return nil
		}
		if selected {
			inventory.selected = append(inventory.selected, path)
			if key == (artifactInode{}) {
				inventory.bytes += allocated
			} else {
				noteArtifactFileUse(uses, key, links, allocated)
			}
		}
		return nil
	})
	inventory.bytes += reclaimableArtifactBytes(uses)
	return inventory, err
}

func (s *modelCacheStore) apply(reviewed ModelCachePreview) (ModelCacheResult, error) {
	data, cache, err := s.openCache()
	if err != nil && !os.IsNotExist(err) {
		return ModelCacheResult{}, err
	}
	if data != nil {
		defer data.Close()
		defer cache.Close()
	}
	current, inventory, err := s.inspectInventory(cache)
	result := ModelCacheResult{Preview: current}
	if err != nil {
		return result, err
	}
	if reviewed != current || !current.Eligible {
		return result, fmt.Errorf("model-cache preview changed or cache is protected: %s", current.Reason)
	}
	for _, path := range inventory.selected {
		if err := cache.Remove(path); err != nil && !os.IsNotExist(err) {
			return result, err
		}
	}
	if len(s.manifest.Storage.Entries[s.entryName].Reclaim.ArtifactNames) == 0 {
		// Remove only the reviewed directories, deepest first. Remove
		// rejects a nonempty directory if an unexpected file arrived.
		for i := len(inventory.dirs) - 1; i > 0; i-- {
			if err := cache.Remove(inventory.dirs[i].Path); err != nil && !os.IsNotExist(err) {
				return result, err
			}
		}
		root := filepath.Base(s.root)
		info, err := data.Lstat(root)
		if err != nil {
			return result, err
		}
		opened, err := cache.Stat(".")
		if err != nil || !os.SameFile(info, opened) {
			return result, fmt.Errorf("model cache root changed during removal")
		}
		if err := data.Remove(root); err != nil {
			return result, err
		}
	}
	result.Removed = true
	return result, nil
}
