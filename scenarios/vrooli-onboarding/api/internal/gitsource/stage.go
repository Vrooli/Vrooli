package gitsource

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	component "github.com/vrooli/vrooli/packages/desktop-component"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
)

const (
	entryFile       = "entry.signed.json"
	archiveFile     = "component.tar.gz"
	startCheckFile  = "started.json"
	maxEntryBytes   = 4 << 20
	maxArchiveBytes = int64(512) << 20
)

// LocalPackageStore turns verified signed package content transferred from the
// deployment-manager source-build owner into a bounded, onboarding-owned stage.
// It never reads the producer's state directory or trusts a caller path: the
// only path it returns is the onboarding-owned directory it creates. The
// signed entry, publisher proof, exact digests/size and startup attestation are
// rechecked before any file is written.
type LocalPackageStore struct {
	StateDir     func(context.Context) (string, error)
	PublisherKey []byte
}

func (s *LocalPackageStore) Prepare(ctx context.Context, stage StagePackage) (string, error) {
	signed, err := validateStagePackage(stage, s.PublisherKey)
	if err != nil {
		return "", err
	}
	root, err := s.stateRoot(ctx)
	if err != nil {
		return "", refuse("unavailable", "The built package cannot be kept on this computer.")
	}
	dest := filepath.Join(root, "packages", stage.Digest)
	if info, err := os.Lstat(dest); err == nil && info.IsDir() && info.Mode()&os.ModeSymlink == 0 {
		if validStoredStage(dest, stage) {
			return dest, nil
		}
		return "", refuse("failed_precondition", "The stored package stage is damaged. Build the source again.")
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
		return "", refuse("unavailable", "The built package cannot be kept on this computer.")
	}
	temp, err := os.MkdirTemp(filepath.Dir(dest), ".stage-")
	if err != nil {
		return "", refuse("unavailable", "The built package cannot be kept on this computer.")
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.RemoveAll(temp)
		}
	}()
	if err := os.Chmod(temp, 0700); err != nil {
		return "", refuse("unavailable", "The built package cannot be kept on this computer.")
	}
	if err := writeVerifiedFile(filepath.Join(temp, entryFile), stage.EntrySigned); err != nil {
		return "", refuse("failed_precondition", "The built package entry could not be verified. Nothing was installed.")
	}
	if err := writeVerifiedFile(filepath.Join(temp, archiveFile), stage.Archive); err != nil {
		return "", refuse("failed_precondition", "The built package archive could not be verified. Nothing was installed.")
	}
	if len(stage.Startup) > 0 {
		if err := writeVerifiedFile(filepath.Join(temp, startCheckFile), stage.Startup); err != nil {
			return "", refuse("failed_precondition", "The built package startup proof could not be verified. Nothing was installed.")
		}
		if err := component.RequireStarted(temp, signed.Entry); err != nil {
			return "", refuse("failed_precondition", "The built package startup proof does not match its signed description. Nothing was installed.")
		}
	}
	if entry := signed.Entry; entry.Desktop != nil {
		if len(stage.Startup) == 0 {
			return "", refuse("failed_precondition", "The built desktop package is missing its signed startup proof. Nothing was installed.")
		}
	}
	if err := os.Rename(temp, dest); err != nil {
		if validStoredStage(dest, stage) {
			cleanup = true
			return dest, nil
		}
		return "", refuse("unavailable", "The built package could not be kept on this computer.")
	}
	cleanup = false
	return dest, nil
}

func validateStagePackage(stage StagePackage, publisherKey []byte) (component.SignedEntry, error) {
	if !stage.Signed || stage.EntryName != entryFile || strings.TrimSpace(stage.Scenario) == "" || strings.TrimSpace(stage.Version) == "" {
		return component.SignedEntry{}, refuse("failed_precondition", "Only a verified signed package can be reviewed for installation.")
	}
	if !isDigest(stage.Digest) || !isDigest(stage.EntrySHA256) || stage.SizeBytes <= 0 || stage.SizeBytes > maxArchiveBytes {
		return component.SignedEntry{}, refuse("failed_precondition", "The source build did not return a verifiable package identity.")
	}
	if int64(len(stage.Archive)) != stage.SizeBytes || hashBytes(stage.Archive) != stage.Digest {
		return component.SignedEntry{}, refuse("failed_precondition", "The transferred package archive does not match its verified digest or size. Nothing was installed.")
	}
	if len(stage.EntrySigned) == 0 || len(stage.EntrySigned) > maxEntryBytes || hashBytes(stage.EntrySigned) != stage.EntrySHA256 {
		return component.SignedEntry{}, refuse("failed_precondition", "The transferred package entry does not match its verified digest. Nothing was installed.")
	}
	if len(stage.Startup) > maxEntryBytes {
		return component.SignedEntry{}, refuse("failed_precondition", "The transferred package startup proof is too large. Nothing was installed.")
	}
	if len(publisherKey) == 0 {
		return component.SignedEntry{}, refuse("failed_precondition", "This computer has no trusted publisher key for the built package. Nothing was installed.")
	}
	var signed component.SignedEntry
	if err := json.Unmarshal(stage.EntrySigned, &signed); err != nil {
		return component.SignedEntry{}, refuse("failed_precondition", "The transferred signed entry is damaged. Nothing was installed.")
	}
	if err := signed.Verify(string(publisherKey)); err != nil {
		return component.SignedEntry{}, refuse("failed_precondition", "The built package is not signed by the trusted publisher. Nothing was installed.")
	}
	entry := signed.Entry
	if entry.Kind != component.KindApp || entry.ID != stage.Scenario || entry.Owner != stage.Scenario ||
		entry.Version != stage.Version || entry.OS != stage.App.OS || entry.Arch != stage.App.Arch ||
		entry.SHA256 != stage.Digest || entry.Size != stage.SizeBytes || entry.TreeSHA256 != stage.App.TreeSHA256 ||
		stage.App.ID != entry.ID || stage.App.Version != entry.Version || stage.App.SHA256 != stage.Digest ||
		stage.App.TreeSHA256 != entry.TreeSHA256 || stage.App.SizeBytes != stage.SizeBytes || !stage.App.Signed {
		return component.SignedEntry{}, refuse("failed_precondition", "The built package identity does not match the reviewed source. Nothing was installed.")
	}
	if stage.Target == TargetDesktop {
		if entry.Desktop == nil || !entry.HasDesktopProof() {
			return component.SignedEntry{}, refuse("failed_precondition", "The built desktop package lacks its signed startup proof. Nothing was installed.")
		}
	} else if entry.Desktop != nil {
		return component.SignedEntry{}, refuse("failed_precondition", "The built package target does not match its signed description. Nothing was installed.")
	}
	if stage.StartupProof != entry.HasDesktopProof() {
		return component.SignedEntry{}, refuse("failed_precondition", "The built package startup proof state does not match its signed description. Nothing was installed.")
	}
	if stage.StartupProof && len(stage.Startup) == 0 {
		return component.SignedEntry{}, refuse("failed_precondition", "The built desktop package is missing its startup proof. Nothing was installed.")
	}
	if !stage.StartupProof && len(stage.Startup) != 0 {
		return component.SignedEntry{}, refuse("failed_precondition", "The built package contains an unexpected startup proof. Nothing was installed.")
	}
	return signed, nil
}

func (s *LocalPackageStore) stateRoot(ctx context.Context) (string, error) {
	var (
		root string
		err  error
	)
	if s.StateDir != nil {
		root, err = s.StateDir(ctx)
	} else {
		root, err = installation.StateDir(ctx)
	}
	if err != nil || strings.TrimSpace(root) == "" {
		return "", errors.New("source state directory is unavailable")
	}
	return filepath.Join(filepath.Clean(root), "gitsource"), nil
}

func validStoredStage(dir string, stage StagePackage) bool {
	return storedStageMatches(dir, stage.Digest, stage.SizeBytes, stage.EntrySHA256, len(stage.Startup) > 0, hashBytes(stage.Startup))
}

func storedStageMatches(dir, digest string, size int64, entrySHA string, startup bool, startupSHA string) bool {
	expected := map[string]int64{
		entryFile:   maxEntryBytes,
		archiveFile: maxArchiveBytes,
	}
	if startup {
		expected[startCheckFile] = maxEntryBytes
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != len(expected) {
		return false
	}
	seen := map[string]bool{}
	for _, item := range entries {
		name := item.Name()
		if _, ok := expected[name]; !ok || seen[name] {
			return false
		}
		seen[name] = true
	}
	if len(seen) != len(expected) {
		return false
	}
	entry, err := fileHash(filepath.Join(dir, entryFile), maxEntryBytes)
	if err != nil || entry != entrySHA {
		return false
	}
	info, err := os.Lstat(filepath.Join(dir, archiveFile))
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() != size {
		return false
	}
	archive, err := fileHash(filepath.Join(dir, archiveFile), maxArchiveBytes)
	if err != nil || archive != digest {
		return false
	}
	if startup {
		if _, err := os.Lstat(filepath.Join(dir, startCheckFile)); err != nil {
			return false
		}
		if startupSHA != "" {
			start, err := fileHash(filepath.Join(dir, startCheckFile), maxEntryBytes)
			if err != nil || start != startupSHA {
				return false
			}
		}
	}
	return true
}

func writeVerifiedFile(dest string, data []byte) error {
	if len(data) == 0 || int64(len(data)) > maxArchiveBytes {
		return errors.New("source content is not bounded")
	}
	return os.WriteFile(dest, data, 0600)
}

func hashBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func fileHash(path string, limit int64) (string, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() <= 0 || info.Size() > limit {
		return "", errors.New("not a bounded regular file")
	}
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	n, err := io.Copy(hash, io.LimitReader(file, limit+1))
	if err != nil || n != info.Size() {
		return "", errors.New("read failed")
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func isDigest(value string) bool {
	value = strings.TrimSpace(value)
	return len(value) == 64 && value == strings.ToLower(value) && strings.Trim(value, "0123456789abcdef") == ""
}
