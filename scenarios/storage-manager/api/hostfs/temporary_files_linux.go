//go:build linux

package hostfs

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	coreRetention "github.com/vrooli/api-core/retention"
	"golang.org/x/sys/unix"
	"storage-manager/internal/cleanup"
)

// OpenTemporaryWalk attaches a strict walk to the configured root. Linux
// openat2 rejects crossing a mount, including same-device bind mounts, or
// following a symlink in a parent directory.
func (f *FS) OpenTemporaryWalk(ctx context.Context, root, path string) (cleanup.FileWalk, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	rootFD, err := openTemporaryWalkRoot(root, path)
	if err != nil {
		return nil, err
	}
	walk, err := coreRetention.OpenDirectoryWalk(path)
	if err != nil {
		_ = unix.Close(rootFD)
		return nil, err
	}
	return &temporaryWalk{rootFD: rootFD, root: root, walk: walk, restrictToOwner: f.restrictToOwner}, nil
}

func openTemporaryWalkRoot(root, path string) (int, error) {
	if !filepath.IsAbs(root) || root != filepath.Clean(root) || path != filepath.Clean(path) ||
		path == root || !withinTemporaryRoot(root, path) {
		return -1, fmt.Errorf("temporary entry is outside its configured root")
	}
	fd, err := unix.Openat2(unix.AT_FDCWD, root, &unix.OpenHow{
		Flags:   unix.O_PATH | unix.O_DIRECTORY | unix.O_CLOEXEC,
		Resolve: unix.RESOLVE_NO_SYMLINKS,
	})
	if err != nil {
		return -1, fmt.Errorf("open temporary root without following symlinks: %w", err)
	}
	return fd, nil
}

func withinTemporaryRoot(root, path string) bool {
	relative, err := filepath.Rel(root, path)
	return err == nil && relative != "." && relative != ".." && !filepath.IsAbs(relative) && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

type temporaryWalk struct {
	rootFD          int
	root            string
	walk            *coreRetention.DirectoryWalkCursor
	restrictToOwner bool
}

func (w *temporaryWalk) Next(ctx context.Context) (cleanup.FileInfo, error) {
	path, native, err := w.walk.Next(ctx)
	if err != nil {
		return cleanup.FileInfo{}, err
	}
	relative, err := filepath.Rel(w.root, path)
	if err != nil {
		return cleanup.FileInfo{}, err
	}
	fd, stat, err := openTemporaryObject(w.rootFD, relative)
	if err != nil {
		return cleanup.FileInfo{}, fmt.Errorf("verify temporary mount and identity for %s: %w", path, err)
	}
	defer unix.Close(fd)
	original, ok := native.Sys().(*syscall.Stat_t)
	if !ok || stat.Dev != uint64(original.Dev) || stat.Ino != original.Ino || stat.Uid != original.Uid ||
		!native.ModTime().Equal(temporaryModTime(stat)) {
		return cleanup.FileInfo{}, fmt.Errorf("temporary entry changed during observation: %s", path)
	}
	if w.restrictToOwner && stat.Uid != uint32(currentUID) {
		return cleanup.FileInfo{}, fmt.Errorf("temporary observation of %s: %w", path, fs.ErrPermission)
	}
	info := toFileInfo(path, native)
	// Linux reports allocated storage in 512-byte units. Files with multiple
	// links may remain allocated after the unit is removed, so give no credit
	// for their blocks without a separate link inventory.
	info.Size = temporaryAllocatedBytes(stat)
	return info, nil
}

func (w *temporaryWalk) Close() error {
	if w.rootFD >= 0 {
		_ = unix.Close(w.rootFD)
		w.rootFD = -1
	}
	return w.walk.Close()
}

func openTemporaryRoot(root, path string) (int, string, error) {
	if !filepath.IsAbs(root) || root != filepath.Clean(root) || path != filepath.Clean(path) ||
		path == root || filepath.Dir(path) != root {
		return -1, "", fmt.Errorf("temporary entry is outside its configured root")
	}
	fd, err := unix.Openat2(unix.AT_FDCWD, root, &unix.OpenHow{
		Flags: unix.O_PATH | unix.O_DIRECTORY | unix.O_CLOEXEC, Resolve: unix.RESOLVE_NO_SYMLINKS,
	})
	if err != nil {
		return -1, "", fmt.Errorf("open temporary root without following symlinks: %w", err)
	}
	return fd, filepath.Base(path), nil
}

func openTemporaryChild(parent int, name string, flags uint64) (int, error) {
	return unix.Openat2(parent, name, &unix.OpenHow{
		Flags:   flags | unix.O_NOFOLLOW | unix.O_CLOEXEC,
		Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_XDEV | unix.RESOLVE_NO_SYMLINKS,
	})
}

// EmptyTemporaryGitMarker distinguishes an empty placeholder from repository
// metadata. Inspect actual names, including links and entries owned by other
// users, without crossing a mount or following a link.
func (f *FS) EmptyTemporaryGitMarker(ctx context.Context, root string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	rootFD, name, err := openTemporaryRoot(root, filepath.Join(root, ".git"))
	if err != nil {
		return false, err
	}
	defer unix.Close(rootFD)
	fd, err := openTemporaryChild(rootFD, name, unix.O_RDONLY|unix.O_DIRECTORY)
	if err != nil {
		return false, err
	}
	dir := os.NewFile(uintptr(fd), name)
	defer dir.Close()
	_, err = dir.Readdirnames(1)
	if errors.Is(err, io.EOF) {
		return true, nil
	}
	return false, err
}

func openTemporaryObject(parent int, name string) (int, unix.Stat_t, error) {
	var stat unix.Stat_t
	fd, err := openTemporaryChild(parent, name, unix.O_PATH)
	if err != nil {
		return -1, stat, err
	}
	if err := unix.Fstat(fd, &stat); err != nil {
		_ = unix.Close(fd)
		return -1, stat, err
	}
	return fd, stat, nil
}

func matchesTemporaryInfo(stat unix.Stat_t, info cleanup.FileInfo) bool {
	return info.Identity == fmt.Sprintf("%d:%d", stat.Dev, stat.Ino) &&
		info.ModTime.Equal(temporaryModTime(stat))
}

func temporaryModTime(stat unix.Stat_t) time.Time {
	return time.Unix(int64(stat.Mtim.Sec), int64(stat.Mtim.Nsec))
}

func temporaryAllocatedBytes(stat unix.Stat_t) int64 {
	if stat.Mode&unix.S_IFMT == unix.S_IFREG && stat.Nlink > 1 {
		return 0
	}
	return int64(stat.Blocks) * 512
}

// RemoveTemporary transfers the observed object into a private directory before
// unlinking it. The second identity check catches a replacement between open
// and rename. If removal is refused, the parked name is restored without
// overwriting any replacement at the original name.
func (f *FS) RemoveTemporary(ctx context.Context, root string, info cleanup.FileInfo, measuredBytes int64, verify func(context.Context, string) error) (removed bool, reclaimed int64, resultErr error) {
	if err := ctx.Err(); err != nil {
		return false, 0, err
	}
	if verify == nil {
		return false, 0, fmt.Errorf("temporary removal requires effect-boundary activity verification")
	}
	if err := f.scope.CheckPath(info.Path); err != nil {
		return false, 0, err
	}
	if err := f.scope.CheckPath(root); err != nil {
		return false, 0, err
	}
	rootFD, name, err := openTemporaryRoot(root, info.Path)
	if err != nil {
		return false, 0, err
	}
	defer unix.Close(rootFD)
	fd, before, err := openTemporaryObject(rootFD, name)
	if errors.Is(err, unix.ENOENT) {
		return false, 0, nil
	}
	if err != nil {
		return false, 0, fmt.Errorf("open temporary removal unit: %w", err)
	}
	defer func() {
		if fd >= 0 {
			_ = unix.Close(fd)
		}
	}()
	if before.Uid != uint32(currentUID) || !matchesTemporaryInfo(before, info) {
		return false, 0, fmt.Errorf("temporary entry changed before removal")
	}
	park := coreRetention.TemporaryRemovalPrefix + rand.Text()
	if err := unix.Mkdirat(rootFD, park, 0o700); err != nil {
		return false, 0, fmt.Errorf("create private temporary removal directory: %w", err)
	}
	defer func() {
		if err := unix.Unlinkat(rootFD, park, unix.AT_REMOVEDIR); err != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("temporary removal directory retained at %s: %w", filepath.Join(root, park), err))
		}
	}()
	parkFD, parkedDir, err := openTemporaryObject(rootFD, park)
	if err != nil {
		return false, 0, err
	}
	defer unix.Close(parkFD)
	if parkedDir.Uid != uint32(currentUID) || parkedDir.Mode&0o777 != 0o700 {
		return false, 0, fmt.Errorf("temporary removal directory is not private")
	}
	if err := unix.Renameat2(rootFD, name, parkFD, name, unix.RENAME_NOREPLACE); err != nil {
		return false, 0, fmt.Errorf("park temporary removal unit: %w", err)
	}
	effect := temporaryUnlinkProgress{allocated: measuredBytes}
	defer func() {
		if !removed {
			if effect.unlinked {
				resultErr = errors.Join(resultErr, fmt.Errorf("partially removed temporary entry retained at %s (%d estimated allocated bytes remain)", filepath.Join(root, park, name), max(effect.allocated, 0)))
			} else if err := unix.Renameat2(parkFD, name, rootFD, name, unix.RENAME_NOREPLACE); err != nil {
				resultErr = errors.Join(resultErr, fmt.Errorf("restore temporary entry from %s (%d estimated allocated bytes): %w", filepath.Join(root, park, name), measuredBytes, err))
			}
		}
	}()
	parkedFD, after, err := openTemporaryObject(parkFD, name)
	if err != nil {
		return false, 0, err
	}
	_ = unix.Close(parkedFD)
	if before.Dev != after.Dev || before.Ino != after.Ino || before.Mode != after.Mode || before.Uid != after.Uid || before.Mtim != after.Mtim {
		return false, 0, fmt.Errorf("temporary entry changed while parking for removal")
	}
	// The observer should see workload descriptors only. In particular a
	// regular-file candidate's own O_PATH descriptor would look active.
	_ = unix.Close(fd)
	fd = -1
	if err := verify(ctx, filepath.Join(root, park, name)); err != nil {
		return false, 0, err
	}
	parkedFD, checked, err := openTemporaryObject(parkFD, name)
	if err != nil {
		return false, 0, err
	}
	defer unix.Close(parkedFD)
	if after.Dev != checked.Dev || after.Ino != checked.Ino || after.Ctim != checked.Ctim || after.Mtim != checked.Mtim {
		return false, 0, fmt.Errorf("temporary entry changed after activity verification")
	}
	if err := removeTemporaryObject(ctx, parkFD, name, parkedFD, checked, 0, &effect); err != nil {
		return false, 0, err
	}
	return true, effect.reclaimed, nil
}

type temporaryUnlinkProgress struct {
	unlinked  bool
	allocated int64
	reclaimed int64
}

func removeTemporaryObject(ctx context.Context, parent int, name string, fd int, stat unix.Stat_t, depth int, effect *temporaryUnlinkProgress) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if stat.Uid != uint32(currentUID) {
		return fmt.Errorf("temporary descendant is owned by another user")
	}
	var flags int
	switch stat.Mode & unix.S_IFMT {
	case unix.S_IFDIR:
		if depth >= 256 {
			return fmt.Errorf("temporary removal depth exceeded")
		}
		flags = unix.AT_REMOVEDIR
		if err := removeTemporaryChildren(ctx, fd, stat, depth, effect); err != nil {
			return err
		}
	case unix.S_IFREG, unix.S_IFLNK:
	default:
		return fmt.Errorf("temporary descendant is a protected special file")
	}
	var current unix.Stat_t
	if err := unix.Fstatat(parent, name, &current, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return err
	}
	if current.Dev != stat.Dev || current.Ino != stat.Ino || current.Uid != stat.Uid {
		return fmt.Errorf("temporary entry changed during removal")
	}
	if err := unix.Unlinkat(parent, name, flags); err != nil {
		return err
	}
	effect.unlinked = true
	bytes := temporaryAllocatedBytes(current)
	effect.allocated -= bytes
	effect.reclaimed += bytes
	return nil
}

func removeTemporaryChildren(ctx context.Context, fd int, stat unix.Stat_t, depth int, effect *temporaryUnlinkProgress) (resultErr error) {
	var git unix.Stat_t
	if err := unix.Fstatat(fd, ".git", &git, unix.AT_SYMLINK_NOFOLLOW); !errors.Is(err, unix.ENOENT) {
		if err != nil {
			return err
		}
		return fmt.Errorf("temporary tree contains protected Git metadata")
	}
	readFD, err := openTemporaryChild(fd, ".", unix.O_RDONLY|unix.O_DIRECTORY)
	if err != nil {
		return err
	}
	dir := os.NewFile(uintptr(readFD), "temporary directory")
	defer dir.Close()
	mode := stat.Mode & 0o7777
	if mode&0o200 == 0 {
		if err := unix.Fchmod(readFD, mode|0o200); err != nil {
			return err
		}
		defer func() {
			resultErr = errors.Join(resultErr, unix.Fchmod(readFD, mode))
		}()
	}
	for {
		children, err := dir.ReadDir(128)
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		for _, child := range children {
			if child.Name() == ".git" {
				return fmt.Errorf("temporary tree contains protected Git metadata")
			}
			childFD, childStat, err := openTemporaryObject(fd, child.Name())
			if err != nil {
				return err
			}
			err = removeTemporaryObject(ctx, fd, child.Name(), childFD, childStat, depth+1, effect)
			_ = unix.Close(childFD)
			if err != nil {
				return err
			}
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
	}
}
