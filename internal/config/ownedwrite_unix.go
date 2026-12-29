//go:build !windows

package config

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/vrooli/vrooli/internal/hostreqkit"
)

// lchown is a seam: only root can really give a file away.
var lchown = os.Lchown

// reconcileHomeOwnership walks home and Lchowns every entry currently owned by
// root (uid 0) to uid:gid. Entries owned by any non-root user are left
// untouched (CD-7). WalkDir does not descend into symlinked directories and
// Lchown does not follow symlinks, so ownership operations never escape home.
// Unreadable entries are skipped, not fatal.
func reconcileHomeOwnership(home string, uid, gid int) (int, error) {
	changed := 0
	walkErr := filepath.WalkDir(home, func(path string, _ fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		info, lerr := os.Lstat(path)
		if lerr != nil {
			return nil
		}
		st, ok := info.Sys().(*syscall.Stat_t)
		if !ok {
			return nil
		}
		if st.Uid != 0 {
			return nil // only reclaim root-owned entries
		}
		if err := os.Lchown(path, uid, gid); err == nil {
			changed++
		}
		return nil
	})
	return changed, walkErr
}

// chownCreatedToInvokingUser chowns each freshly-created component back to the
// invoking (sudo) user, bounded by belongsToInvokingUser. It is a
// no-op when the process is not running root-via-sudo. Lchown is used so a
// symlink is never followed.
func chownCreatedToInvokingUser(created []string) error {
	uid, gid, ok := hostreqkit.InvokingUserIDs()
	if !ok || len(created) == 0 {
		return nil
	}
	for _, path := range created {
		mine, err := belongsToInvokingUser(path)
		if err != nil {
			return err
		}
		if !mine {
			continue
		}
		if err := lchown(path, uid, gid); err != nil {
			return err
		}
	}
	return nil
}

// chownPathToInvokingUser chowns a single path to the invoking (sudo) user when
// it lies within the resolved runtime home. No-op otherwise.
func chownPathToInvokingUser(path string) error {
	uid, gid, ok := hostreqkit.InvokingUserIDs()
	if !ok {
		return nil
	}
	if mine, err := belongsToInvokingUser(path); err != nil || !mine {
		return err
	}
	return lchown(path, uid, gid)
}

func chownFileToInvokingUser(file *os.File) error {
	uid, gid, ok := hostreqkit.InvokingUserIDs()
	if !ok {
		return nil
	}
	if mine, err := belongsToInvokingUser(file.Name()); err != nil || !mine {
		return err
	}
	return file.Chown(uid, gid)
}

// belongsToInvokingUser is the chown boundary: Vrooli's own folder, wherever it
// is, and the person's home. Setup also writes there outside Vrooli's folder:
// the shell's startup files, user services, the checkout.
func belongsToInvokingUser(path string) (bool, error) {
	vrooli, err := VrooliHome()
	if err != nil {
		return false, err
	}
	home, err := HomeDir()
	if err != nil {
		return false, err
	}
	return withinHome(path, vrooli) || withinHome(path, home), nil
}

// withinHome reports whether path is the home root or sits beneath it.
func withinHome(path, home string) bool {
	path = filepath.Clean(path)
	home = filepath.Clean(home)
	return path == home || strings.HasPrefix(path, home+string(filepath.Separator))
}
