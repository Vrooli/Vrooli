package appdata

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/config"
)

// DesktopOwnerFile stays with kept data after removal. A desktop release must
// not inherit a personal app, another publisher's data, or a terminal install
// with the same ID. All-users installation of the shell still has a separate
// app and data owner for each user.
const DesktopOwnerFile = "desktop-owner.json"

type DesktopOwner struct {
	SchemaVersion int    `json:"schema_version"`
	Binding       string `json:"binding_sha256"`
	Publisher     string `json:"publisher"`
}

const (
	wrongOwner   = Refusal("This app or its saved data belongs to a different installation. Open it from the account and installation that created it.")
	unsafeFolder = Refusal("Vrooli could not verify private access to this app’s folders. Check the account and folder permissions, then try again.")
)

// OpenDesktop selects private storage for a user running the installed shell.
// The release public key comes from its verified catalog. A change of authority
// needs a separate transfer, even if the app and publisher names match.
func OpenDesktop(home, appsRoot, app string, key []byte) Store {
	s := Open(home, appsRoot, app)
	s.desktop = true
	s.authority = sha256.Sum256(key)
	return s
}

// desktopDirectory checks the path before looking inside it. Existing
// permissions are never widened or repaired. An alias in any ancestor would
// let a different directory stand in for the one the user confirmed.
func (s Store) desktopDirectory(path, principal string, create bool) error {
	rel, err := filepath.Rel(s.home, path)
	if err != nil || !filepath.IsLocal(rel) || rel == "." || !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return unsafeFolder
	}
	for dir := path; ; dir = filepath.Dir(dir) {
		info, err := os.Lstat(dir)
		if err == nil {
			if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
				return unsafeFolder
			}
			if dir == s.home || dir == path {
				owner, err := config.PrivatePathOwner(dir, info)
				if err != nil || owner != principal {
					return unsafeFolder
				}
			}
			if dir == path {
				if err := config.VerifyPrivatePath(dir, info, config.PrivatePathPolicy{}); err != nil {
					return fmt.Errorf("%w: %w", unsafeFolder, err)
				}
			}
		} else if !errors.Is(err, fs.ErrNotExist) || dir == s.home {
			return fmt.Errorf("%w: %w", unsafeFolder, err)
		}
		if dir == s.home {
			break
		}
		if filepath.Dir(dir) == dir {
			return unsafeFolder
		}
	}
	if create {
		if err := config.EnsurePrivateDirectory(path, config.PrivatePathPolicy{}); err != nil {
			return fmt.Errorf("%w: %w", unsafeFolder, err)
		}
	}
	return nil
}

func (s Store) desktopPaths(create bool) (string, []string, error) {
	principal, err := config.CurrentPrivatePrincipal()
	if err != nil || !repocontract.IsScenarioSlug(s.app) || !filepath.IsAbs(s.home) || filepath.Clean(s.home) != s.home {
		return "", nil, unsafeFolder
	}
	dirs, err := s.stored()
	if err != nil {
		return "", nil, err
	}
	dirs = append(dirs, s.dir)
	for _, dir := range append([]string{s.appsRoot, filepath.Join(s.appsRoot, ".locks")}, dirs...) {
		if err := s.desktopDirectory(dir, principal, create); err != nil {
			return "", nil, err
		}
	}
	raw, err := json.Marshal([]any{"desktop-user-v1", runtime.GOOS, runtime.GOARCH, principal, s.authority, s.app, dirs})
	if err != nil {
		return "", nil, err
	}
	return fmt.Sprintf("%x", sha256.Sum256(raw)), dirs, nil
}

// Ownership is read-only, including on a clean account. Before an app is
// installed the returned binding can be included in an approval digest.
func (s Store) Ownership() (DesktopOwner, bool, error) {
	path := s.path(DesktopOwnerFile)
	if !s.desktop {
		if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
			if err != nil {
				return DesktopOwner{}, false, err
			}
			return DesktopOwner{}, true, wrongOwner
		}
		return DesktopOwner{}, false, nil
	}
	binding, dirs, err := s.desktopPaths(false)
	if err != nil {
		return DesktopOwner{}, false, err
	}
	var owner DesktopOwner
	if err := readRecord(path, &owner); err == nil {
		if owner.SchemaVersion != RecordVersion || owner.Binding != binding || owner.Publisher == "" {
			return DesktopOwner{}, true, wrongOwner
		}
		return owner, true, nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return DesktopOwner{}, false, err
	}
	for _, dir := range dirs {
		if entries, err := os.ReadDir(dir); len(entries) > 0 || err != nil && !errors.Is(err, fs.ErrNotExist) {
			return DesktopOwner{}, false, wrongOwner
		}
	}
	return DesktopOwner{SchemaVersion: RecordVersion, Binding: binding}, false, nil
}

// ClaimDesktop runs with the app lock held after approval. Record ownership
// before any package files can be placed or any saved data can be created.
func (s Store) ClaimDesktop(publisher string) error {
	owner, found, err := s.Ownership()
	if err != nil {
		return err
	}
	if !s.desktop || publisher == "" || found && owner.Publisher != publisher {
		return wrongOwner
	}
	if _, _, err := s.desktopPaths(true); err != nil {
		return err
	}
	if found {
		return nil
	}
	owner.Publisher = publisher
	raw, err := json.Marshal(owner)
	if err != nil {
		return err
	}
	return config.WritePrivateFileDurable(s.path(DesktopOwnerFile), raw, 0o600, config.PrivatePathPolicy{})
}

// AdmitDesktop serializes the space check through the end of the transfer.
// Per-app locks alone let two simultaneous adds spend the same free space.
func (s Store) AdmitDesktop(ctx context.Context) (func(), error) {
	if !s.desktop {
		return nil, wrongOwner
	}
	if _, _, err := s.Ownership(); err != nil {
		return nil, err
	}
	return config.AcquirePrivateFileLock(ctx, filepath.Join(s.appsRoot, ".locks", ".desktop-admission.lock"), config.PrivatePathPolicy{})
}

// MayStartDesktop verifies the publisher and release after the supervisor
// has authenticated the signed tree. Only a recorded trial can run ahead of
// the pointer. A normal open cannot race a half-finished data replacement.
func (s Store) MayStartDesktop(path, publisher string, trial bool) error {
	owner, found, err := s.Ownership()
	if err != nil {
		return err
	}
	if !s.desktop || !found || publisher != owner.Publisher {
		return wrongOwner
	}
	if _, moving, err := s.unfinished(); err != nil || moving {
		return errors.Join(ErrBusy, err)
	}
	transaction, changing, err := s.ReadTry()
	if err != nil {
		return err
	}
	if changing && !transaction.Settled {
		if trial && transaction.Started && !transaction.Removing && path == s.path(transaction.Release) {
			return nil
		}
		return ErrBusy
	}
	pointer, err := repocontract.ReadAppPointer(s.dir, s.app)
	if err != nil || path != s.path(pointer.Current) {
		return errors.Join(wrongOwner, err)
	}
	return nil
}

// DesktopDataDir resolves the same isolated class paths as backup and reset.
func (s Store) DesktopDataDir() (string, error) {
	if !s.desktop {
		return "", wrongOwner
	}
	paths, err := s.resolve()
	return paths.DataDir, err
}
