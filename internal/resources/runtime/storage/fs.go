package storage

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/vrooli/vrooli/internal/securestore"
	"github.com/vrooli/vrooli/internal/tuning"

	"github.com/vrooli/vrooli/internal/config"
)

const (
	DefaultDirPerm  = tuning.PermDir
	DefaultFilePerm = tuning.PermFile
)

func EnsureAllDirs(r *Resolver, opts Options, perm os.FileMode) (Paths, error) {
	if perm == 0 {
		perm = DefaultDirPerm
	}
	paths, err := r.Resolve(opts)
	if err != nil {
		return Paths{}, err
	}
	for _, item := range []struct {
		dir  string
		perm os.FileMode
	}{{paths.ConfigDir, perm}, {paths.DataDir, perm}, {paths.CredentialDir, tuning.PermPrivateDir}, {paths.CacheDir, perm}, {paths.LogsDir, perm}, {paths.StateDir, perm}} {
		dir := item.dir
		if err := requireExistingAncestorOwnedByCurrentUser(dir, opts.AllowRootManagement); err != nil {
			return Paths{}, err
		}
		created := missingStorageAncestors(dir)
		if err := os.MkdirAll(dir, item.perm); err != nil {
			return Paths{}, &Error{Kind: ErrResolve, Message: "ensure storage dir", Details: dir, Err: err}
		}
		if dir == paths.CredentialDir {
			classRoot := filepath.Dir(filepath.Dir(dir))
			for candidate := dir; ; candidate = filepath.Dir(candidate) {
				if err := os.Chmod(candidate, tuning.PermPrivateDir); err != nil {
					return Paths{}, &Error{Kind: ErrResolve, Message: "secure credential storage dir", Details: candidate, Err: err}
				}
				if err := securestore.RestrictCredentialDirectory(candidate); err != nil {
					return Paths{}, &Error{Kind: ErrOwnership, Message: "restrict credential storage access", Details: candidate, Err: err}
				}
				if candidate == classRoot {
					break
				}
				if !withinStorageHome(candidate, classRoot) {
					return Paths{}, &Error{Kind: ErrOwnership, Message: "credential storage path escaped its class root", Details: candidate}
				}
			}
		}
		if err := restoreCreatedStorageOwnership(created); err != nil {
			return Paths{}, err
		}
		if err := requirePathOwnedByCurrentUser(dir, opts.AllowRootManagement); err != nil {
			return Paths{}, err
		}
	}
	return paths, nil
}

func missingStorageAncestors(dir string) []string {
	dir = filepath.Clean(dir)
	var missing []string
	for candidate := dir; ; candidate = filepath.Dir(candidate) {
		if _, err := os.Lstat(candidate); err == nil {
			return missing
		}
		missing = append(missing, candidate)
		parent := filepath.Dir(candidate)
		if parent == candidate {
			return missing
		}
	}
}

// requireExistingAncestorOwnedByCurrentUser prevents an alternate account (or
// an elevated helper) from creating per-user resource state beneath another
// user's XDG tree. MkdirAll otherwise succeeds whenever an ancestor is
// traversable, permanently stranding the intended user behind foreign-owned
// directories.
func requireExistingAncestorOwnedByCurrentUser(path string, allowRootManagement bool) error {
	for candidate := filepath.Clean(path); ; candidate = filepath.Dir(candidate) {
		info, err := os.Lstat(candidate)
		if err == nil {
			return requireFileInfoOwnedByCurrentUser(candidate, info, allowRootManagement)
		}
		if !os.IsNotExist(err) {
			return &Error{Kind: ErrResolve, Message: "inspect storage parent", Details: candidate, Err: err}
		}
		parent := filepath.Dir(candidate)
		if parent == candidate {
			return &Error{Kind: ErrResolve, Message: "find existing storage parent", Details: path, Err: fmt.Errorf("no existing ancestor")}
		}
	}
}

func requirePathOwnedByCurrentUser(path string, allowRootManagement bool) error {
	info, err := os.Lstat(path)
	if err != nil {
		return &Error{Kind: ErrResolve, Message: "inspect storage dir", Details: path, Err: err}
	}
	return requireFileInfoOwnedByCurrentUser(path, info, allowRootManagement)
}

func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	if perm == 0 {
		perm = DefaultFilePerm
	}
	return config.WriteOwnedFileAtomic(path, data, perm)
}
