// Package kopiastorage enforces the optional host-local Kopia filesystem policy.
package kopiastorage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const PolicyFilename = "storage-policy.json"

// ConfigRoot returns the resource's config-class root, including site overrides.
func ConfigRoot(home string) string {
	if configDir := strings.TrimSpace(os.Getenv("KOPIA_CONFIG_DIR")); configDir != "" {
		return configDir
	}
	base := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME"))
	if base == "" {
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "vrooli", "resources", "kopia")
}

// LoadForHost gives the installed host policy precedence over per-process
// config roots. A site without an installed policy can use its config root.
func LoadForHost(home string) Policy {
	hostConfigRoot := filepath.Join(home, ".config", "vrooli", "resources", "kopia")
	policy := Load(filepath.Join(hostConfigRoot, PolicyFilename))
	if !policy.Enabled() {
		if configRoot := ConfigRoot(home); configRoot != hostConfigRoot {
			return Load(filepath.Join(configRoot, PolicyFilename))
		}
	}
	return policy
}

// Policy pins repository bytes and Kopia's cache, logs and temporary files to
// the configured filesystem. A missing policy preserves normal behavior.
type Policy struct {
	FilesystemUUID string `json:"filesystem_uuid"`
	CacheRoot      string `json:"cache_root"`
	loadErr        error
}

func Load(path string) Policy {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		// Fail closed for a dangling policy symlink too.
		if _, statErr := os.Lstat(path); errors.Is(statErr, os.ErrNotExist) {
			return Policy{}
		}
	}
	var policy Policy
	if err == nil {
		err = json.Unmarshal(raw, &policy)
	}
	if err == nil {
		policy.FilesystemUUID = strings.TrimSpace(policy.FilesystemUUID)
		if policy.FilesystemUUID == "" || !cleanAbsolutePath(policy.CacheRoot) || policy.CacheRoot == "/" {
			err = fmt.Errorf("filesystem_uuid and a clean absolute cache_root are required")
		}
	}
	if err != nil {
		policy.loadErr = fmt.Errorf("load Kopia storage policy %s: %w", path, err)
	}
	return policy
}

func (p Policy) Enabled() bool { return p.FilesystemUUID != "" || p.loadErr != nil }

// RequireFilesystemUUID verifies an optional consumer requirement before the
// resource uses any on-disk repository metadata.
func (p Policy) RequireFilesystemUUID(expected string) error {
	expected = strings.TrimSpace(expected)
	if expected == "" {
		return nil
	}
	if p.loadErr != nil {
		return p.loadErr
	}
	if !strings.EqualFold(expected, p.FilesystemUUID) {
		return fmt.Errorf("Kopia storage policy must require filesystem UUID %s (configured %q)", expected, p.FilesystemUUID)
	}
	return nil
}

// ScratchRoot is the temporary-file root for Kopia and resource-owned scratch
// trees. An empty value selects the platform default when there is no policy.
func (p Policy) ScratchRoot() string {
	if !p.Enabled() {
		return ""
	}
	return filepath.Join(p.CacheRoot, "tmp")
}

// CheckBackend prevents creation or connection of a non-filesystem backend
// before credentials or repository metadata are provisioned.
func (p Policy) CheckBackend(backend string) error {
	if p.loadErr != nil {
		return p.loadErr
	}
	if p.Enabled() && backend != "filesystem" {
		return fmt.Errorf("Kopia storage policy requires the filesystem backend on UUID %s", p.FilesystemUUID)
	}
	return nil
}

// Guard holds open the nearest existing directories for the paths. These
// references prevent ordinary unmounts throughout the guarded operation.
// Check the actual filesystem of each path, including nested mounts and
// symlinks. A new path may only be created below a verified directory.
func (p Policy) Guard(ctx context.Context, paths ...string) (func(), error) {
	if p.loadErr != nil {
		return nil, p.loadErr
	}
	var held []*os.File
	release := func() {
		for _, dir := range held {
			_ = dir.Close()
		}
	}
	if !p.Enabled() {
		return release, nil
	}
	rootUUID, err := mountedUUID(ctx, "/")
	if err != nil {
		return nil, fmt.Errorf("check root filesystem for Kopia storage policy: %w", err)
	}
	if strings.EqualFold(rootUUID, p.FilesystemUUID) {
		return nil, fmt.Errorf("Kopia storage policy cannot use the host root filesystem UUID %s", rootUUID)
	}
	for _, path := range paths {
		dir, err := p.holdPath(ctx, path)
		if err != nil {
			release()
			return nil, err
		}
		held = append(held, dir)
	}
	return release, nil
}

func (p Policy) holdPath(ctx context.Context, path string) (*os.File, error) {
	if !cleanAbsolutePath(path) {
		return nil, fmt.Errorf("Kopia storage policy requires a clean absolute path, got %q", path)
	}
	parent, err := existingDirectory(path)
	if err != nil {
		return nil, fmt.Errorf("resolve Kopia storage path %q: %w", path, err)
	}
	dir, err := os.Open(parent)
	if err != nil {
		return nil, fmt.Errorf("open Kopia storage directory %q: %w", parent, err)
	}
	mounts, err := mountedFilesystems(ctx, parent, true)
	if err != nil {
		_ = dir.Close()
		return nil, fmt.Errorf("identify mounted filesystem for Kopia storage path %q: %w", path, err)
	}
	if len(mounts) == 0 || !strings.EqualFold(mounts[0].UUID, p.FilesystemUUID) {
		_ = dir.Close()
		return nil, fmt.Errorf("Kopia storage path %q requires mounted filesystem UUID %s", path, p.FilesystemUUID)
	}
	// A nested mount at an existing path can divert cache or sharded
	// repository writes even though the top-level directory is on the drive.
	// Missing paths have no descendants to check.
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		for _, mount := range mounts[1:] {
			if pathBelow(resolved, mount.Target) && !strings.EqualFold(mount.UUID, p.FilesystemUUID) {
				_ = dir.Close()
				return nil, fmt.Errorf("Kopia storage path %q contains mount %q on a different filesystem (UUID %q)", path, mount.Target, mount.UUID)
			}
		}
	}
	openedDir, openErr := dir.Stat()
	currentParent, resolveErr := existingDirectory(path)
	currentDir, statErr := os.Stat(currentParent)
	if openErr != nil || resolveErr != nil || statErr != nil || !os.SameFile(openedDir, currentDir) {
		_ = dir.Close()
		return nil, fmt.Errorf("Kopia storage directory %q changed while checking the mounted filesystem", parent)
	}
	return dir, nil
}

func existingDirectory(path string) (string, error) {
	for {
		resolved, err := filepath.EvalSymlinks(path)
		if err == nil {
			info, err := os.Stat(resolved)
			if err != nil {
				return "", err
			}
			if !info.IsDir() {
				return "", fmt.Errorf("%q is not a directory", resolved)
			}
			return resolved, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		// A dangling symlink is an invalid existing component, not a
		// directory that can be created below a verified ancestor.
		if _, linkErr := os.Lstat(path); !errors.Is(linkErr, os.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(path)
		if parent == path {
			return "", err
		}
		path = parent
	}
}

func mountedUUID(ctx context.Context, path string) (string, error) {
	mounts, err := mountedFilesystems(ctx, path, false)
	if err != nil {
		return "", err
	}
	if len(mounts) != 1 {
		return "", fmt.Errorf("expected one mount for %q", path)
	}
	return mounts[0].UUID, nil
}

type mount struct {
	Target string `json:"target"`
	UUID   string `json:"uuid"`
}

func mountedFilesystems(ctx context.Context, path string, includeSubmounts bool) ([]mount, error) {
	args := []string{"--json", "--target", path, "--output", "TARGET,UUID"}
	if includeSubmounts {
		args = append(args, "--list", "--submounts")
	}
	out, err := exec.CommandContext(ctx, "findmnt", args...).Output()
	if err != nil {
		return nil, err
	}
	var report struct {
		Filesystems []mount `json:"filesystems"`
	}
	if err := json.Unmarshal(out, &report); err != nil {
		return nil, err
	}
	return report.Filesystems, nil
}

func cleanAbsolutePath(path string) bool {
	return filepath.IsAbs(path) && filepath.Clean(path) == path
}

type NativeConnection struct {
	RepositoryPath string
	CachePath      string
	ReadOnly       bool
}

// ReadNativeConnection reads the settings Kopia will use for an existing config.
func ReadNativeConnection(config string) (NativeConnection, error) {
	var native struct {
		Storage struct {
			Type   string `json:"type"`
			Config struct {
				Path string `json:"path"`
			} `json:"config"`
		} `json:"storage"`
		Caching struct {
			Directory string `json:"cacheDirectory"`
		} `json:"caching"`
		ReadOnly bool `json:"readonly"`
	}
	raw, err := os.ReadFile(config)
	if err != nil {
		return NativeConnection{}, err
	}
	if err := json.Unmarshal(raw, &native); err != nil {
		return NativeConnection{}, err
	}
	if native.Storage.Type != "filesystem" || !cleanAbsolutePath(native.Storage.Config.Path) || native.Caching.Directory == "" {
		return NativeConnection{}, fmt.Errorf("Kopia config requires filesystem storage with an absolute repository path and an explicit cache path")
	}
	cache := native.Caching.Directory
	if !filepath.IsAbs(cache) {
		// Kopia stores cache paths relative to its configuration directory
		// when the platform can represent that relationship.
		cache = filepath.Join(filepath.Dir(config), cache)
	}
	return NativeConnection{RepositoryPath: native.Storage.Config.Path, CachePath: filepath.Clean(cache), ReadOnly: native.ReadOnly}, nil
}

// CheckCachePath confines caches to the policy's dedicated cache tree.
func (p Policy) CheckCachePath(path string) error {
	if p.loadErr != nil {
		return p.loadErr
	}
	if !p.Enabled() {
		return nil
	}
	if !pathBelow(p.CacheRoot, path) {
		return fmt.Errorf("Kopia cache path %q must be below %q; reconnect to rebind repository cache", path, p.CacheRoot)
	}
	return nil
}

func pathBelow(parent, path string) bool {
	rel, err := filepath.Rel(parent, path)
	return cleanAbsolutePath(path) && err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
