package providers

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"strings"
	"time"

	coreRetention "github.com/vrooli/api-core/retention"
	"storage-manager/internal/cleanup"
)

// A governed temporary unit is one direct child of a configured root. A
// measurement scoped to a descendant still evaluates the whole enclosing unit.
func (p *FileProvider) temporaryUnitRoot(path string) string {
	if path != filepath.Clean(path) {
		return ""
	}
	parent := filepath.Dir(path)
	if parent == path || !p.isConfiguredRoot(parent) {
		return ""
	}
	for _, other := range p.roots {
		if other != parent && pathContains(path, other) {
			return ""
		}
	}
	return parent
}

func temporaryScopeIncludes(paths []string, unit string) bool {
	if len(paths) == 0 {
		return true
	}
	for _, path := range paths {
		if pathContains(path, unit) || pathContains(unit, path) {
			return true
		}
	}
	return false
}

func (p *FileProvider) measurementRoots(paths []string) []string {
	if len(paths) == 0 {
		return p.roots
	}
	if p.leaseCheck != "temporary" {
		return intersectRoots(p.roots, paths)
	}
	var roots []string
	for _, root := range p.roots {
		if temporaryScopeIncludes(paths, root) {
			roots = append(roots, root)
		}
	}
	return roots
}

func (p *FileProvider) measurementEntries(ctx context.Context, entries []cleanup.FileInfo, paths []string) ([]cleanup.FileInfo, error) {
	if p.leaseCheck != "temporary" {
		return p.expandGovernedUnits(ctx, entries)
	}
	out := entries[:0]
	for _, entry := range entries {
		if p.temporaryUnitRoot(entry.Path) != "" && temporaryScopeIncludes(paths, entry.Path) &&
			!p.insideForeignRoot(entry.Path) && !p.containsForeignRoot(entry.Path) {
			out = append(out, entry)
		}
	}
	return out, nil
}

// An exact temporary request only needs the enclosing direct units. Scanning
// every unrelated sibling can exhaust the observation budget or hide the
// selected unit behind a stale mount elsewhere in the same shared directory.
func (p *FileProvider) readMeasurementEntries(ctx context.Context, root string, paths []string) ([]cleanup.FileInfo, error) {
	if p.leaseCheck != "temporary" || len(paths) == 0 {
		return p.files.ReadDir(ctx, root)
	}
	for _, path := range paths {
		if pathContains(path, root) {
			return p.files.ReadDir(ctx, root)
		}
	}
	var entries []cleanup.FileInfo
	seen := make(map[string]bool)
	for _, path := range paths {
		if !pathContains(root, path) {
			continue
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return nil, err
		}
		name, _, _ := strings.Cut(relative, string(filepath.Separator))
		if seen[name] {
			continue
		}
		seen[name] = true
		unit, err := p.files.Stat(ctx, filepath.Join(root, name))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		entries = append(entries, unit)
	}
	return entries, nil
}

// These owner namespaces can contain recovery and session state that does not
// keep a file open. Their owners decide retention for the individual artifacts.
func temporaryOwnerPath(path string) bool {
	const root = "/tmp"
	if !pathContains(root, path) || filepath.Clean(path) == root {
		return false
	}
	relative, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	unit, _, _ := strings.Cut(relative, string(filepath.Separator))
	if unit == "opencode" {
		return true
	}
	uid, ok := strings.CutPrefix(unit, "claude-")
	if !ok || uid == "" {
		return false
	}
	for _, digit := range uid {
		if digit < '0' || digit > '9' {
			return false
		}
	}
	return true
}

func temporaryQuarantinePath(path string) bool {
	for current := filepath.Clean(path); ; current = filepath.Dir(current) {
		if strings.HasPrefix(filepath.Base(current), coreRetention.TemporaryRemovalPrefix) {
			return true
		}
		if filepath.Dir(current) == current {
			return false
		}
	}
}

// Temporary entries may contain hidden payloads. Git metadata, activity
// markers, and special files protect the entire unit, regardless of their age.
func (p *FileProvider) protectedTemporaryEntry(info cleanup.FileInfo) bool {
	if !info.Mode.IsRegular() && !info.IsDir && info.Mode&fs.ModeSymlink == 0 {
		return true
	}
	return filepath.Base(info.Path) == ".git" || p.temporaryDescendantActive(info.Path) || p.isProtectedPath(info.Path)
}

// Evaluate the original direct-child name even when applying to a parked
// directory. Keep the contract floor and all descendant and activity checks.
func (p *FileProvider) goWorkAge(path string, directory bool, normal, disposable time.Duration) time.Duration {
	if p.meta.ID != "go-work-dirs" || p.leaseCheck != "open_handle" || !directory || disposable <= 0 || p.retentionMaxAge <= 0 || p.temporaryUnitRoot(path) == "" {
		return normal
	}
	digits, ok := strings.CutPrefix(filepath.Base(path), "go-build")
	if (!ok || digits == "" || strings.Trim(digits, "0123456789") != "") && !imageCatalogTest.MatchString(filepath.Base(path)) {
		return normal
	}
	return min(normal, max(disposable, p.retentionMaxAge, p.ageFloor))
}

func (p *FileProvider) temporaryEntryMinAge(ctx context.Context, entry cleanup.FileInfo, normal, disposable time.Duration) time.Duration {
	if p.leaseCheck == "open_handle" {
		return p.goWorkAge(entry.Path, entry.IsDir, normal, disposable)
	}
	if p.leaseCheck != "temporary" || !entry.IsDir || disposable <= 0 || disposable >= normal ||
		p.temporaryUnitRoot(entry.Path) != "/tmp" || !coreRetention.IsBuildSnapshotTemporaryName(entry.Path) {
		return normal
	}
	if p.holdsSnapshotMarker(ctx, entry.Path) {
		return disposable
	}
	return normal
}

// holdsSnapshotMarker reports the empty marker file the build-snapshot producer
// writes. Its permission bits are no part of the declaration: the producer
// makes the whole copy read-only, marker included.
func (p *FileProvider) holdsSnapshotMarker(ctx context.Context, dir string) bool {
	marker, err := p.files.Stat(ctx, filepath.Join(dir, coreRetention.BuildSnapshotTemporaryMarker))
	return err == nil && marker.Mode.IsRegular() && !marker.IsDir && marker.Size == 0
}

// Native temporary traversal binds a candidate to its configured root and
// rejects mount boundaries, including bind mounts within the same device.
type temporaryWalkFileSystem interface {
	OpenTemporaryWalk(context.Context, string, string) (cleanup.FileWalk, error)
}

type temporaryRemoveFileSystem interface {
	RemoveTemporary(context.Context, string, cleanup.FileInfo, int64, func(context.Context, string) error) (bool, int64, error)
}

type temporaryBoundaryCapability interface {
	TemporaryBoundaryVerified() bool
}

func (p *FileProvider) openEntryWalk(ctx context.Context, fsys cleanup.ResumableFileSystem, path string) (cleanup.FileWalk, error) {
	return p.openEntryWalkWithRoot(ctx, fsys, p.temporaryUnitRoot(path), path)
}

func (p *FileProvider) openEntryWalkWithRoot(ctx context.Context, fsys cleanup.ResumableFileSystem, root, path string) (cleanup.FileWalk, error) {
	if strict, ok := p.files.(temporaryWalkFileSystem); ok && p.leaseCheck == "temporary" {
		return strict.OpenTemporaryWalk(ctx, root, path)
	}
	return fsys.OpenWalk(ctx, path)
}

func (p *FileProvider) walkTemporaryEntry(ctx context.Context, path string, visit func(cleanup.FileInfo) error) error {
	if resumable, ok := p.files.(cleanup.ResumableFileSystem); ok {
		walk, err := p.openEntryWalk(ctx, resumable, path)
		if err != nil {
			return err
		}
		defer walk.Close()
		for {
			info, err := walk.Next(ctx)
			if errors.Is(err, io.EOF) {
				return nil
			}
			if err != nil {
				return err
			}
			if !pathContains(path, info.Path) {
				return fmt.Errorf("temporary traversal escaped its unit")
			}
			if err := visit(info); err != nil {
				return err
			}
		}
	}
	return p.files.Walk(ctx, path, visit)
}

// A directory mtime changes when a new worktree, lease or other child is
// added. Recheck all measured directory entries after the move, so changes
// during activity observation can refuse removal before any unlink.
func (p *FileProvider) recheckTemporaryDirectories(ctx context.Context, original, parked string, directories []cleanup.FileInfo) error {
	for _, observed := range directories {
		relative, err := filepath.Rel(original, observed.Path)
		if err != nil {
			return err
		}
		current, err := p.files.Stat(ctx, filepath.Join(parked, relative))
		if err != nil {
			return err
		}
		if !current.IsDir || current.Identity != observed.Identity || !current.ModTime.Equal(observed.ModTime) {
			return fmt.Errorf("temporary descendant structure changed during revalidation")
		}
	}
	return nil
}
