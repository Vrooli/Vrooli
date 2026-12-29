package destinations

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"data-backup-manager/internal/destinationreadiness"
	"data-backup-manager/internal/sysmounts"
)

const RequiredVolumeUUIDEnv = "DATA_BACKUP_MANAGER_REQUIRED_VOLUME_UUID"
const RequiredVolumeUUIDFile = "required-volume-uuid"

// LoadRequiredVolumeUUID combines the canonical host policy with any scenario
// config override. Every configured value must agree.
func LoadRequiredVolumeUUID(configDirs ...string) (string, error) {
	configured := strings.TrimSpace(os.Getenv(RequiredVolumeUUIDEnv))
	source := RequiredVolumeUUIDEnv
	for _, dir := range configDirs {
		path := filepath.Join(dir, RequiredVolumeUUIDFile)
		info, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", fmt.Errorf("inspect backup volume policy: %w", err)
		}
		if !info.Mode().IsRegular() {
			return "", fmt.Errorf("backup volume policy %q must be a regular file", path)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return "", fmt.Errorf("read backup volume policy: %w", err)
		}
		uuid := strings.TrimSpace(string(raw))
		if uuid == "" {
			return "", fmt.Errorf("backup volume policy %q requires a filesystem UUID", path)
		}
		if configured != "" && !strings.EqualFold(configured, uuid) {
			return "", fmt.Errorf("backup volume policy %q conflicts with %s", path, source)
		}
		configured, source = uuid, path
	}
	for _, r := range configured {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-') {
			return "", errors.New("backup volume policy requires a single filesystem UUID")
		}
	}
	return configured, nil
}

type volumePolicyInspector interface {
	Inspect(context.Context, string) (destinationreadiness.Inspection, error)
	InspectDevice(context.Context, destinationreadiness.DeviceIdentity) (destinationreadiness.Inspection, error)
}

// RequiredVolumePolicy restricts DBM repository writes to a mounted filesystem
// UUID. The same identity is used to locate the reserved safety repository.
type RequiredVolumePolicy struct {
	uuid      string
	inspector volumePolicyInspector
}

func NewRequiredVolumePolicy(uuid string, inspector volumePolicyInspector) *RequiredVolumePolicy {
	if uuid == "" {
		return nil
	}
	return &RequiredVolumePolicy{uuid: uuid, inspector: inspector}
}

func (p *RequiredVolumePolicy) requiresFilesystem(backend BackendKind) error {
	if p != nil && backend != BackendFilesystem {
		return p.refuse("repository writes require a filesystem destination")
	}
	return nil
}

func (p *RequiredVolumePolicy) validateBinding(d Destination) error {
	if p == nil {
		return nil
	}
	if err := p.requiresFilesystem(d.BackendKind); err != nil {
		return err
	}
	if d.DeviceIdentity == nil || !p.matches(*d.DeviceIdentity) || strings.TrimSpace(d.RelativePath) == "" {
		return p.refuse("destination is not bound to the required volume")
	}
	return nil
}

func (p *RequiredVolumePolicy) matches(identity destinationreadiness.DeviceIdentity) bool {
	return strings.EqualFold(p.uuid, strings.TrimSpace(identity.UUID))
}

func (p *RequiredVolumePolicy) refuse(reason string) error {
	return ErrInvalidDestination{Field: "location", Reason: fmt.Sprintf("required backup volume UUID %q: %s", p.uuid, reason)}
}

// validatePaths proves the effective filesystem of each pathname, including
// the repository path, which can sit on a nested mount under the bundle root.
// Missing leaf directories are permitted during provisioning.
func (p *RequiredVolumePolicy) validatePaths(ctx context.Context, paths ...string) error {
	if p == nil {
		return nil
	}
	for _, path := range paths {
		path = filepath.Clean(path)
		resolved, existing, err := resolveProspectivePath(path)
		if err != nil || !filepath.IsAbs(path) || path != resolved {
			return p.refuse(fmt.Sprintf("path %q must be absolute and free of symbolic links", path))
		}
		observed, err := p.inspector.Inspect(ctx, path)
		if err != nil {
			return p.refuse(fmt.Sprintf("cannot establish the mounted volume for %q: %v", path, err))
		}
		mount := filepath.Clean(observed.Identity.Mountpoint)
		if !observed.Mounted || observed.ReadOnly || observed.DeviceWriteProtected || !p.matches(observed.Identity) ||
			!filepath.IsAbs(mount) || mount == string(filepath.Separator) || mount == path || !pathContains(mount, path) {
			return p.refuse(fmt.Sprintf("path %q is not on the required writable mount", path))
		}
		// The mount inventory intentionally omits pseudo filesystems such as
		// tmpfs. On Unix, also compare kernel device IDs to catch those overlays
		// and detect a remount between path resolution and mount inspection.
		if key := sysmounts.DeviceKey(mount); key != "" && sysmounts.DeviceKey(existing) != key {
			return p.refuse(fmt.Sprintf("path %q is backed by a different filesystem than %q", path, mount))
		}
	}
	return nil
}

// resolveProspectivePath resolves the existing part of a path. Lstat keeps
// dangling symbolic links from being mistaken for absent directories.
func resolveProspectivePath(path string) (resolved, existing string, err error) {
	if _, err := os.Lstat(path); err == nil {
		resolved, err := filepath.EvalSymlinks(path)
		return resolved, resolved, err
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", "", err
	}
	parent := filepath.Dir(path)
	if parent == path {
		return "", "", os.ErrNotExist
	}
	resolved, existing, err = resolveProspectivePath(parent)
	if err != nil {
		return "", "", err
	}
	return filepath.Join(resolved, filepath.Base(path)), existing, nil
}

// SafetyLocation uses the current mountpoint, which can change on replug.
func (p *RequiredVolumePolicy) SafetyLocation(ctx context.Context) (string, error) {
	root, err := p.mountedRoot(ctx)
	if err != nil {
		return "", err
	}
	location := filepath.Join(root, "vrooli-baseline-safety")
	if err := p.validatePaths(ctx, location); err != nil {
		return "", err
	}
	return location, nil
}

func (p *RequiredVolumePolicy) mountedRoot(ctx context.Context) (string, error) {
	observed, err := p.inspector.InspectDevice(ctx, destinationreadiness.DeviceIdentity{UUID: p.uuid})
	if err != nil {
		return "", p.refuse(fmt.Sprintf("cannot locate the mounted volume: %v", err))
	}
	root := filepath.Clean(observed.Identity.Mountpoint)
	if !observed.Mounted || observed.ReadOnly || observed.DeviceWriteProtected ||
		!p.matches(observed.Identity) || !filepath.IsAbs(root) || root == string(filepath.Separator) {
		return "", p.refuse("the configured volume must be mounted and writable")
	}
	return root, nil
}

// OpenScratch pins the verified mount through scratch creation, use and cleanup.
// The open directory keeps a normal unmount from exposing the internal mount
// directory while a writer uses the returned pathname. Scratch and repository
// operations can overlap without nesting the exclusive host operation lease.
func (p *RequiredVolumePolicy) OpenScratch(ctx context.Context, purpose string, create bool) (string, func(), error) {
	switch purpose {
	case "staging", "restore", "verify", "audit", "wallet", "kept":
	default:
		return "", nil, p.refuse("unknown managed scratch purpose")
	}
	mount, err := p.mountedRoot(ctx)
	if err != nil {
		return "", nil, err
	}
	const dirname = ".vrooli-data-backup-manager-scratch"
	relative := filepath.Join(dirname, purpose)
	parent := filepath.Join(mount, dirname)
	location := filepath.Join(mount, relative)
	root, err := os.OpenRoot(mount)
	if err != nil {
		return "", nil, fmt.Errorf("pin required backup volume: %w", err)
	}
	release := func() { _ = root.Close() }
	ready := false
	defer func() {
		if !ready {
			release()
		}
	}()
	pinned, err := root.Stat(".")
	if err != nil {
		return "", nil, err
	}
	if err := p.validatePaths(ctx, parent, location); err != nil {
		return "", nil, err
	}
	current, err := os.Stat(mount)
	if err != nil || !os.SameFile(pinned, current) {
		return "", nil, p.refuse("the mounted volume changed while opening scratch")
	}
	if create {
		if err := root.MkdirAll(relative, 0o700); err != nil {
			return "", nil, fmt.Errorf("create managed scratch: %w", err)
		}
	}
	if err := p.validatePaths(ctx, parent, location); err != nil {
		return "", nil, err
	}
	ready = true
	return location, release, nil
}
