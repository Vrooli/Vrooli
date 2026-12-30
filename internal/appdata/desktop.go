package appdata

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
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
	wrongOwner   = Refusal("This app or its saved work may belong to a different installation. Use the original Vrooli version and account to open or back up your work.")
	unsafeFolder = Refusal("Vrooli could not verify private access to this app’s folders. Check the account and folder permissions, then try again.")
)

// OwnerClass names a bounded ownership refusal without exposing a path,
// account, hash or release key. DifferentPublisher is only reported when a
// valid owner record for this exact identity names another publisher.
type OwnerClass string

const (
	OwnerOtherInstallation  OwnerClass = "other_installation"
	OwnerDifferentPublisher OwnerClass = "different_publisher"
	OwnerUnknown            OwnerClass = "unknown_owner"
)

type OwnerError struct {
	Class  OwnerClass
	Reason Refusal
}

func (e *OwnerError) Error() string { return string(e.Reason) }
func (e *OwnerError) Unwrap() error { return e.Reason }
func ownerError(class OwnerClass) error {
	return &OwnerError{Class: class, Reason: wrongOwner}
}

// OwnerClassOf returns the bounded ownership class when err is a desktop
// ownership refusal. Safe folder access failures keep their own distinct type.
func OwnerClassOf(err error) (OwnerClass, bool) {
	var owner *OwnerError
	if errors.As(err, &owner) {
		return owner.Class, true
	}
	return "", false
}

// DesktopCheck names the bounded reason a desktop folder check refused.
type DesktopCheck string

const (
	DesktopCheckInvalidHome      DesktopCheck = "invalid_home"
	DesktopCheckInvalidApp       DesktopCheck = "invalid_app"
	DesktopCheckInvalidPrincipal DesktopCheck = "invalid_principal"
	DesktopCheckOutside          DesktopCheck = "outside"
	DesktopCheckMissing          DesktopCheck = "missing"
	DesktopCheckProfileOwner     DesktopCheck = "profile_owner"
	DesktopCheckAlias            DesktopCheck = "alias"
	DesktopCheckAppOwner         DesktopCheck = "app_owner"
	DesktopCheckPrivacy          DesktopCheck = "privacy"
	DesktopCheckUnreadable       DesktopCheck = "unreadable"
)

// DesktopRole names the logical place a desktop folder check examined.
type DesktopRole string

const (
	DesktopRoleHome  DesktopRole = "home"
	DesktopRoleApps  DesktopRole = "apps"
	DesktopRoleLocks DesktopRole = "locks"
	DesktopRoleData  DesktopRole = "data_class"
	DesktopRoleApp   DesktopRole = "app"
)

// DesktopStage names the desktop check that refused.
type DesktopStage string

const (
	DesktopStagePaths     DesktopStage = "paths"
	DesktopStageDirectory DesktopStage = "directory"
)

// DesktopPathError keeps the customer refusal and its OS cause while exposing
// bounded check, role and stage codes to local diagnostics. Its text is the
// unchanged refusal only: paths and identities stay in the unwrapped cause.
type DesktopPathError struct {
	Stage DesktopStage
	Role  DesktopRole
	Check DesktopCheck
	Err   error
}

func (e *DesktopPathError) Error() string { return string(unsafeFolder) }

func (e *DesktopPathError) Unwrap() []error {
	if e.Err == nil {
		return []error{unsafeFolder}
	}
	return []error{unsafeFolder, e.Err}
}

func (s Store) desktopRefusal(stage DesktopStage, role DesktopRole, check DesktopCheck, cause error) error {
	slog.Warn("desktop folder check refused",
		"stage", string(stage),
		"role", string(role),
		"category", string(check))
	return &DesktopPathError{Stage: stage, Role: role, Check: check, Err: cause}
}

// OpenDesktop selects private storage for a user running the installed shell.
// The release public key comes from its verified catalog. A change of authority
// needs a separate transfer, even if the app and publisher names match.
func OpenDesktop(home, appsRoot, app string, key []byte) Store {
	s := Open(home, appsRoot, app)
	s.desktop = true
	s.disk = realDisk{privateHome: home}
	s.authority = sha256.Sum256(key)
	return s
}

func (s Store) desktopRole(path string) DesktopRole {
	switch path {
	case s.home:
		return DesktopRoleHome
	case s.appsRoot:
		return DesktopRoleApps
	case filepath.Join(s.appsRoot, ".locks"):
		return DesktopRoleLocks
	case s.dir:
		return DesktopRoleApp
	default:
		return DesktopRoleData
	}
}

// desktopDirectory checks the path before looking inside it. Existing
// permissions are never widened or repaired. An alias in any ancestor would
// let a different directory stand in for the one the user confirmed.
func (s Store) desktopDirectory(path, principal string, create bool) error {
	role := s.desktopRole(path)
	rel, err := filepath.Rel(s.home, path)
	if err != nil || !filepath.IsLocal(rel) || rel == "." || !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return s.desktopRefusal(DesktopStageDirectory, role, DesktopCheckOutside, nil)
	}
	for dir := path; dir != s.home; dir = filepath.Dir(dir) {
		if filepath.Dir(dir) == dir {
			return s.desktopRefusal(DesktopStageDirectory, role, DesktopCheckOutside, nil)
		}
		info, err := os.Lstat(dir)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return s.desktopRefusal(DesktopStageDirectory, role, DesktopCheckUnreadable, err)
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return s.desktopRefusal(DesktopStageDirectory, role, DesktopCheckAlias, nil)
		}
		if dir == path {
			owner, err := config.PrivatePathOwner(dir, info)
			if err != nil || owner != principal {
				return s.desktopRefusal(DesktopStageDirectory, role, DesktopCheckAppOwner, err)
			}
			if err := config.VerifyPrivatePath(dir, info, config.PrivatePathPolicy{}); err != nil {
				return s.desktopRefusal(DesktopStageDirectory, role, DesktopCheckPrivacy, err)
			}
		}
	}
	if create {
		if err := config.EnsurePrivateDirectory(path, config.PrivatePathPolicy{}); err != nil {
			return s.desktopRefusal(DesktopStageDirectory, role, DesktopCheckPrivacy, err)
		}
	}
	return nil
}

func (s Store) desktopPaths(create bool) (string, []string, error) {
	principal, err := config.CurrentPrivatePrincipal()
	if err != nil {
		return "", nil, s.desktopRefusal(DesktopStagePaths, DesktopRoleHome, DesktopCheckInvalidPrincipal, err)
	}
	if !repocontract.IsScenarioSlug(s.app) {
		return "", nil, s.desktopRefusal(DesktopStagePaths, DesktopRoleApp, DesktopCheckInvalidApp, nil)
	}
	if !filepath.IsAbs(s.home) || filepath.Clean(s.home) != s.home {
		return "", nil, s.desktopRefusal(DesktopStagePaths, DesktopRoleHome, DesktopCheckInvalidHome, nil)
	}
	// Check the profile itself once, before inspecting any children. A
	// system-provisioned profile still gets strictly account-owned app paths.
	home, err := os.Lstat(s.home)
	if err != nil {
		check := DesktopCheckUnreadable
		if errors.Is(err, fs.ErrNotExist) {
			check = DesktopCheckMissing
		}
		return "", nil, s.desktopRefusal(DesktopStageDirectory, DesktopRoleHome, check, err)
	}
	if !home.IsDir() || home.Mode()&os.ModeSymlink != 0 {
		return "", nil, s.desktopRefusal(DesktopStageDirectory, DesktopRoleHome, DesktopCheckAlias, nil)
	}
	if err := config.VerifyAccountHome(s.home, home, principal); err != nil {
		return "", nil, s.desktopRefusal(DesktopStageDirectory, DesktopRoleHome, DesktopCheckProfileOwner, err)
	}
	stored, err := s.stored()
	if err != nil {
		return "", nil, err
	}
	dirs := append(stored, s.dir)
	for _, path := range append([]string{s.appsRoot, filepath.Join(s.appsRoot, ".locks")}, dirs...) {
		if err := s.desktopDirectory(path, principal, create); err != nil {
			return "", nil, err
		}
	}
	if current, err := os.Lstat(s.home); err != nil || !os.SameFile(home, current) {
		return "", nil, s.desktopRefusal(DesktopStageDirectory, DesktopRoleHome, DesktopCheckProfileOwner, err)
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
			return DesktopOwner{}, true, ownerError(OwnerOtherInstallation)
		}
		return DesktopOwner{}, false, nil
	}
	binding, dirs, err := s.desktopPaths(false)
	if err != nil {
		return DesktopOwner{}, false, err
	}
	var owner DesktopOwner
	if err := readRecord(path, &owner); err == nil {
		if owner.SchemaVersion != RecordVersion || owner.Publisher == "" || owner.Binding == "" {
			return DesktopOwner{}, true, ownerError(OwnerUnknown)
		}
		if owner.Binding != binding {
			return DesktopOwner{}, true, ownerError(OwnerOtherInstallation)
		}
		return owner, true, nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return DesktopOwner{}, false, err
	}
	for _, dir := range dirs {
		if entries, err := os.ReadDir(dir); len(entries) > 0 || err != nil && !errors.Is(err, fs.ErrNotExist) {
			return DesktopOwner{}, false, ownerError(OwnerUnknown)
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
	if !s.desktop || publisher == "" {
		return ownerError(OwnerUnknown)
	}
	if found && owner.Publisher != publisher {
		return ownerError(OwnerDifferentPublisher)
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
		return nil, ownerError(OwnerUnknown)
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
	if !s.desktop || !found {
		return ownerError(OwnerUnknown)
	}
	if publisher != owner.Publisher {
		return ownerError(OwnerDifferentPublisher)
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
		return errors.Join(ownerError(OwnerOtherInstallation), err)
	}
	return nil
}

// DesktopDataDir resolves the same isolated class paths as backup and reset.
func (s Store) DesktopDataDir() (string, error) {
	if !s.desktop {
		return "", ownerError(OwnerUnknown)
	}
	paths, err := s.resolve()
	return paths.DataDir, err
}
