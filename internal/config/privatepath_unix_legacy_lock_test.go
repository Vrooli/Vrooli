//go:build !windows && !darwin

package config

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	platform "github.com/vrooli/platform-go"
)

func emptyLegacyPrivateLockTestParent(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	parent := filepath.Join(root, "private")
	if err := os.Mkdir(parent, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(parent, 0o700); err != nil {
		t.Fatal(err)
	}
	return parent
}

func emptyLegacyPrivateLockTestFile(t *testing.T, path string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func TestLegacyEmptyPrivateLockModesNarrowInPlace(t *testing.T) {
	for i, mode := range []os.FileMode{0o644, 0o640, 0o604, 0o600} {
		t.Run(fmt.Sprintf("mode-%d-%#o", i, mode), func(t *testing.T) {
			path := filepath.Join(emptyLegacyPrivateLockTestParent(t), "operation.lock")
			emptyLegacyPrivateLockTestFile(t, path, mode)
			before, err := os.Lstat(path)
			if err != nil {
				t.Fatal(err)
			}
			release, err := AcquirePrivateFileLock(t.Context(), path, PrivatePathPolicy{})
			if err != nil {
				t.Fatal(err)
			}
			after, err := os.Lstat(path)
			if err != nil {
				release()
				t.Fatal(err)
			}
			if !os.SameFile(before, after) {
				release()
				t.Fatal("legacy lock inode was replaced")
			}
			if after.Mode().Perm() != 0o600 {
				release()
				t.Fatalf("legacy lock mode after acquisition = %o, want 600", after.Mode().Perm())
			}
			if err := VerifyPrivatePath(path, after, PrivatePathPolicy{}); err != nil {
				release()
				t.Fatalf("narrowed lock is not private: %v", err)
			}
			release()
			reacquired, err := AcquirePrivateFileLock(t.Context(), path, PrivatePathPolicy{})
			if err != nil {
				t.Fatal("released legacy lock was not reusable", err)
			}
			reacquired()
		})
	}
}

func TestLegacyPrivateLockOldPlatformWriterUmaskAndMutualExclusion(t *testing.T) {
	parent := emptyLegacyPrivateLockTestParent(t)
	path := filepath.Join(parent, "writer.lock")
	oldUmask := syscall.Umask(0o022)
	defer syscall.Umask(oldUmask)
	oldRelease, err := platform.AcquireFileLockContext(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	oldRelease()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o644 {
		t.Fatalf("old platform writer mode = %o, want 644", info.Mode().Perm())
	}

	release, err := AcquirePrivateFileLock(t.Context(), path, PrivatePathPolicy{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Millisecond)
	defer cancel()
	if blocked, err := platform.AcquireFileLockContext(ctx, path); !errors.Is(err, context.DeadlineExceeded) {
		if blocked != nil {
			blocked()
		}
		release()
		t.Fatal("old platform writer entered a held private lock", err)
	}
	release()

	oldRelease, err = platform.AcquireFileLockContext(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	ctx2, cancel2 := context.WithTimeout(t.Context(), 30*time.Millisecond)
	defer cancel2()
	if blocked, err := AcquirePrivateFileLock(ctx2, path, PrivatePathPolicy{}); !errors.Is(err, context.DeadlineExceeded) {
		if blocked != nil {
			blocked()
		}
		oldRelease()
		t.Fatal("private lock entered a held old platform lock", err)
	}
	oldRelease()

	reacquire, err := AcquirePrivateFileLock(t.Context(), path, PrivatePathPolicy{})
	if err != nil {
		t.Fatal("legacy lock was not reusable after contention", err)
	}
	reacquire()
	final, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(info, final) || final.Mode().Perm() != 0o600 {
		t.Fatal("legacy lock inode or permissions changed during contention")
	}
}

func TestPrivateLockRefusesUnsafeLegacyCandidatesAndPreservesThem(t *testing.T) {
	t.Run("public or special modes", func(t *testing.T) {
		for _, mode := range []os.FileMode{0o642, 0o660, 0o606, 0o666, 0o755, 0o700, 0o644 | os.ModeSetuid} {
			path := filepath.Join(emptyLegacyPrivateLockTestParent(t), "unsafe.lock")
			emptyLegacyPrivateLockTestFile(t, path, mode)
			before, err := os.Lstat(path)
			if err != nil {
				t.Fatal(err)
			}
			if mode&os.ModeSetuid != 0 && before.Mode()&os.ModeSetuid == 0 {
				continue
			}
			if _, closeFile, err := openNativePrivateLock(path, PrivatePathPolicy{}); err == nil {
				closeFile()
				t.Fatalf("mode %o admitted as a private lock", mode)
			}
			after, err := os.Lstat(path)
			if err != nil {
				t.Fatal(err)
			}
			if !os.SameFile(before, after) || after.Mode() != before.Mode() {
				t.Fatalf("rejected mode %o was mutated to %o", before.Mode(), after.Mode())
			}
		}
	})

	t.Run("nonempty content", func(t *testing.T) {
		for _, mode := range []os.FileMode{0o644, 0o600} {
			path := filepath.Join(emptyLegacyPrivateLockTestParent(t), "content.lock")
			if err := os.WriteFile(path, []byte("foreign content"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(path, mode); err != nil {
				t.Fatal(err)
			}
			if _, closeFile, err := openNativePrivateLock(path, PrivatePathPolicy{}); err == nil {
				closeFile()
				t.Fatal("nonempty path admitted as a lock")
			}
			info, err := os.Lstat(path)
			if err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if info.Mode().Perm() != mode || string(data) != "foreign content" {
				t.Fatal("rejected content path was modified")
			}
		}
	})

	t.Run("symlink hardlink and directory", func(t *testing.T) {
		parent := emptyLegacyPrivateLockTestParent(t)
		target := filepath.Join(parent, "target.lock")
		emptyLegacyPrivateLockTestFile(t, target, 0o644)
		link := filepath.Join(parent, "alias.lock")
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		if _, closeFile, err := openNativePrivateLock(link, PrivatePathPolicy{}); err == nil {
			closeFile()
			t.Fatal("symlink admitted as a lock")
		}
		if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
			t.Fatal("rejected symlink was replaced", err)
		}
		if info, err := os.Lstat(target); err != nil || info.Mode().Perm() != 0o644 {
			t.Fatal("symlink target was modified", err)
		}

		hardTarget := filepath.Join(parent, "hard-target.lock")
		emptyLegacyPrivateLockTestFile(t, hardTarget, 0o644)
		hardLink := filepath.Join(parent, "hard.lock")
		if err := os.Link(hardTarget, hardLink); err != nil {
			t.Fatal(err)
		}
		before, err := os.Lstat(hardLink)
		if err != nil {
			t.Fatal(err)
		}
		if _, closeFile, err := openNativePrivateLock(hardLink, PrivatePathPolicy{}); err == nil {
			closeFile()
			t.Fatal("hardlinked lock admitted")
		}
		after, err := os.Lstat(hardLink)
		if err != nil {
			t.Fatal(err)
		}
		if !os.SameFile(before, after) || after.Mode().Perm() != 0o644 {
			t.Fatal("rejected hardlink was modified")
		}

		dir := filepath.Join(parent, "directory.lock")
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if _, closeFile, err := openNativePrivateLock(dir, PrivatePathPolicy{}); err == nil {
			closeFile()
			t.Fatal("directory admitted as a lock")
		}
		if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
			t.Fatal("rejected directory was replaced", err)
		}
	})

	t.Run("foreign owner", func(t *testing.T) {
		parent := emptyLegacyPrivateLockTestParent(t)
		path := filepath.Join(parent, "foreign.lock")
		emptyLegacyPrivateLockTestFile(t, path, 0o644)
		info, err := os.Lstat(path)
		if err != nil {
			t.Fatal(err)
		}
		if os.Geteuid() == 0 {
			if err := os.Chown(path, 65534, -1); err != nil {
				t.Fatal(err)
			}
			if _, closeFile, err := openNativePrivateLock(path, PrivatePathPolicy{}); err == nil {
				closeFile()
				t.Fatal("foreign-owned lock admitted")
			}
			after, err := os.Lstat(path)
			if err != nil {
				t.Fatal(err)
			}
			if !os.SameFile(info, after) || after.Mode().Perm() != 0o644 {
				t.Fatal("rejected foreign lock was modified")
			}
			return
		}
		// Non-root cannot create a foreign-owned file; check the inode guard directly.
		st := *info.Sys().(*syscall.Stat_t)
		st.Uid = uint32(os.Geteuid() + 1)
		if err := verifyNativePrivateLockInode(foreignFileInfo{FileInfo: info, stat: st}); err == nil {
			t.Fatal("foreign inode owner admitted")
		}
	})

	t.Run("unsafe parent", func(t *testing.T) {
		root, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		for i, parentMode := range []os.FileMode{0o755, 0o770, os.ModeSticky | 0o700} {
			parent := filepath.Join(root, fmt.Sprintf("parent-%d", i))
			if err := os.Mkdir(parent, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(parent, parentMode); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(parent, "unsafe.lock")
			emptyLegacyPrivateLockTestFile(t, path, 0o644)
			if _, closeFile, err := openNativePrivateLock(path, PrivatePathPolicy{}); err == nil {
				closeFile()
				t.Fatalf("lock under parent mode %o admitted", parentMode)
			}
			if info, err := os.Lstat(path); err != nil || info.Mode().Perm() != 0o644 {
				t.Fatal("lock under unsafe parent was modified", err)
			}
			if info, err := os.Lstat(parent); err != nil || info.Mode().Perm() != parentMode.Perm() || info.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != parentMode&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) {
				t.Fatal("unsafe parent was modified", err)
			}
		}

		safe := filepath.Join(root, "safe")
		if err := os.Mkdir(safe, 0o700); err != nil {
			t.Fatal(err)
		}
		alias := filepath.Join(root, "alias-parent")
		if err := os.Symlink(safe, alias); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(alias, "unsafe.lock")
		emptyLegacyPrivateLockTestFile(t, filepath.Join(safe, "unsafe.lock"), 0o644)
		if _, closeFile, err := openNativePrivateLock(path, PrivatePathPolicy{}); err == nil {
			closeFile()
			t.Fatal("lock through symlinked parent admitted")
		}
		if info, err := os.Lstat(filepath.Join(safe, "unsafe.lock")); err != nil || info.Mode().Perm() != 0o644 {
			t.Fatal("lock through symlinked parent was modified", err)
		}

		if os.Geteuid() == 0 {
			foreign := filepath.Join(root, "foreign-parent")
			if err := os.Mkdir(foreign, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Chown(foreign, 65534, -1); err != nil {
				t.Fatal(err)
			}
			foreignPath := filepath.Join(foreign, "unsafe.lock")
			emptyLegacyPrivateLockTestFile(t, foreignPath, 0o644)
			if _, closeFile, err := openNativePrivateLock(foreignPath, PrivatePathPolicy{}); err == nil {
				closeFile()
				t.Fatal("lock under foreign parent admitted")
			}
			if info, err := os.Lstat(foreignPath); err != nil || info.Mode().Perm() != 0o644 {
				t.Fatal("lock under foreign parent was modified", err)
			}
		}
	})
}

func TestVerifyPrivatePathStillRejectsLegacyPublicLock(t *testing.T) {
	path := filepath.Join(emptyLegacyPrivateLockTestParent(t), "public.lock")
	emptyLegacyPrivateLockTestFile(t, path, 0o644)
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyPrivatePath(path, info, PrivatePathPolicy{}); err == nil {
		t.Fatal("general private path validation accepted a public file")
	}
	after, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if after.Mode().Perm() != 0o644 {
		t.Fatal("general private path validation changed public file permissions")
	}
}

type foreignFileInfo struct {
	os.FileInfo
	stat syscall.Stat_t
}

func (i foreignFileInfo) Sys() any { return &i.stat }
