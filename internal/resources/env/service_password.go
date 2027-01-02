package env

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/credentialauthority"
	manifestpkg "github.com/vrooli/vrooli/internal/resources/manifest"
	"github.com/vrooli/vrooli/internal/tuning"
)

// ServicePasswordCopy names the private copy of a generated data password that
// is kept in the service's credential directory, so that a restart while the
// credential store cannot be reached does not take the password away from the
// apps that use the data.
const ServicePasswordCopy = "data-password"

// The copy is in the credential class of the resource's folders, not in its data,
// so backups and moves of the data do not carry it.

// madePasswordMarker is kept inside the data, so it goes wherever the data
// goes. It says that Vrooli made this data's password, so a computer without
// that password does not take the data for old data. It holds no secret.
const madePasswordMarker = ".vrooli-made-password"

// ServicePaths are the two folders of a resource a data password concerns.
func ServicePaths(home, resource string) (dataDir, credentialDir string, err error) {
	paths, err := resolveResourceStoragePaths(home, resource)
	if err != nil {
		return "", "", err
	}
	return paths.DataDir, paths.CredentialDir, nil
}

// HasMadePassword reports that this service's data was given a password Vrooli made.
func HasMadePassword(resourceManifest manifestpkg.ResourceManifest, dataDir string) bool {
	_, err := os.Stat(madePasswordPath(resourceManifest, dataDir))
	return err == nil
}

// MarkMadePassword records inside existing data that Vrooli made its password.
func MarkMadePassword(resourceManifest manifestpkg.ResourceManifest, dataDir string) error {
	if HasMadePassword(resourceManifest, dataDir) {
		return nil
	}
	return config.WriteOwnedFileAtomic(madePasswordPath(resourceManifest, dataDir),
		[]byte("Vrooli made this data's password. It is in the credential store, not here.\n"), tuning.PermSecret)
}

func madePasswordPath(resourceManifest manifestpkg.ResourceManifest, dataDir string) string {
	marker := filepath.FromSlash(resourceManifest.ManagedService.Bootstrap.Marker)
	return filepath.Join(dataDir, filepath.Dir(marker), madePasswordMarker)
}

// StoreServicePassword records the password a service's data has been given: in
// the credential store, in the private copy and as a mark in the data. It fails,
// with nothing recorded, only when the store does not take the value.
func StoreServicePassword(home string, resourceManifest manifestpkg.ResourceManifest, value string) error {
	descriptor, ok := manifestpkg.GeneratedServicePassword(resourceManifest)
	if !ok {
		return fmt.Errorf("%s has no password of Vrooli's making", resourceManifest.Name)
	}
	identity, err := credentialauthority.ParseIdentity(descriptor.LogicalID)
	if err != nil {
		return err
	}
	authority, err := credentialauthority.DefaultAuthority()
	if err == nil {
		err = authority.Put(identity, descriptor.ResolvedField(), value)
	}
	if err != nil {
		return fmt.Errorf("the password cannot be saved; run `vrooli credentials doctor`: %w", err)
	}
	dataDir, credentialDir, err := ServicePaths(home, resourceManifest.Name)
	if err == nil {
		err = errors.Join(KeepServicePasswordCopy(credentialDir, value), MarkMadePassword(resourceManifest, dataDir))
	}
	if err != nil {
		log.Printf("%s: the new password is saved, but its copy or mark could not be written: %v", resourceManifest.Name, err)
	}
	return nil
}

// pendingFieldSuffix names the field that holds a password on its way into a
// database: saved before the database is told, gone once the store and the
// database are known to agree. A change that is cut off leaves it, so no password
// the database may have taken exists only in a process that ended.
const pendingFieldSuffix = "-next"

// PendingServicePassword answers the password an unfinished change left, or "".
func PendingServicePassword(resourceManifest manifestpkg.ResourceManifest) (string, error) {
	authority, identity, field, err := pendingAddress(resourceManifest)
	if err != nil {
		return "", err
	}
	value, err := authority.Resolve(identity, field)
	if errors.Is(err, credentialauthority.ErrUnconfigured) {
		return "", nil
	}
	return value, err
}

// SetPendingServicePassword saves a password before the database is given it;
// an empty value forgets it.
func SetPendingServicePassword(resourceManifest manifestpkg.ResourceManifest, value string) error {
	authority, identity, field, err := pendingAddress(resourceManifest)
	switch {
	case err != nil:
		return err
	case value == "":
		return authority.Delete(identity, field)
	}
	return authority.Put(identity, field, value)
}

// PendingServicePasswordEntry is where an unfinished change keeps its password.
// It is no key of the person's: nothing lists it, and a recovery bundle carries
// it for as long as it is there.
func PendingServicePasswordEntry(resourceManifest manifestpkg.ResourceManifest) (credentialauthority.RecoveryEntry, error) {
	descriptor, ok := manifestpkg.GeneratedServicePassword(resourceManifest)
	if !ok {
		return credentialauthority.RecoveryEntry{}, fmt.Errorf("%s has no password of Vrooli's making", resourceManifest.Name)
	}
	identity, err := credentialauthority.ParseIdentity(descriptor.LogicalID)
	return credentialauthority.RecoveryEntry{Identity: identity, Field: descriptor.ResolvedField() + pendingFieldSuffix}, err
}

func pendingAddress(resourceManifest manifestpkg.ResourceManifest) (*credentialauthority.Authority, credentialauthority.Identity, string, error) {
	entry, err := PendingServicePasswordEntry(resourceManifest)
	if err != nil {
		return nil, "", "", err
	}
	authority, err := credentialauthority.DefaultAuthority()
	return authority, entry.Identity, entry.Field, err
}

// KeepServicePasswordCopy writes the private copy of a data password.
func KeepServicePasswordCopy(credentialDir, value string) error {
	path := filepath.Join(credentialDir, ServicePasswordCopy)
	if raw, err := os.ReadFile(path); err == nil && strings.TrimSpace(string(raw)) == value {
		return nil
	}
	if err := os.MkdirAll(credentialDir, tuning.PermPrivateDir); err != nil {
		return err
	}
	return config.WriteOwnedFileAtomic(path, []byte(value+"\n"), tuning.PermSecret)
}

// ApplyServicePassword completes a resolution with the password of a service's
// data when the credential store gave none. The answer is the same for the
// service's start, its CLI and the apps that use it:
//
//  1. the value in the credential store (already in the resolution);
//  2. else the private copy of it on this computer;
//  3. else, for data that exists and was not given a made password, the
//     password data had before Vrooli made one.
//
// Data that does not exist yet gets none here; its start makes one. Data with a
// made password that this computer does not have gets none either.
func ApplyServicePassword(resourceManifest manifestpkg.ResourceManifest, dataDir, credentialDir string, resolution *CredentialResolution) {
	descriptor, ok := manifestpkg.GeneratedServicePassword(resourceManifest)
	if !ok {
		return
	}
	name := strings.TrimSpace(descriptor.Env)
	if resolution.Values[name] != "" {
		return
	}
	value := ""
	if credentialDir != "" {
		if raw, err := os.ReadFile(filepath.Join(credentialDir, ServicePasswordCopy)); err == nil {
			value = strings.TrimSpace(string(raw))
		}
	}
	bootstrap := resourceManifest.ManagedService.Bootstrap
	if value == "" && dataDir != "" {
		// Data this account may not look into is still data.
		_, err := os.Stat(filepath.Join(dataDir, filepath.FromSlash(bootstrap.Marker)))
		if !errors.Is(err, os.ErrNotExist) && !HasMadePassword(resourceManifest, dataDir) {
			value = manifestpkg.PasswordBeforeGeneration(resourceManifest)
		}
	}
	if value == "" {
		return
	}
	resolution.Values[name] = value
	resolution.Missing = slices.DeleteFunc(resolution.Missing, func(gap MissingCredential) bool { return gap.Env == name })
}
