// Package browserclosure defines deterministic offline transfer for a staged
// Playwright browser closure. It transports files only; it never acquires or
// launches a browser.
package browserclosure

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/artifactlock"
)

const MaxArchiveBytes int64 = 2 << 30

type Closure struct {
	SchemaVersion           string          `json:"schema_version"`
	Platform                string          `json:"platform"`
	HostPlatform            string          `json:"playwright_host_platform"`
	Identity                RuntimeIdentity `json:"runtime_identity"`
	HeadlessRev             string          `json:"headless_shell_revision"`
	FFmpegRev               string          `json:"ffmpeg_revision"`
	Executable              string          `json:"executable_path"`
	ExecutableSHA           string          `json:"executable_sha256"`
	OnlineAcquisitionStatus string          `json:"online_acquisition_status"`
	OfflineTransferStatus   string          `json:"offline_transfer_status"`
	OfflineTransferScope    string          `json:"offline_transfer_scope"`
	OfflineArtifactStatus   string          `json:"offline_browser_artifact_status"`
	OfflineCleanHostStatus  string          `json:"offline_clean_host_status"`
}

type File struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	Mode   uint32 `json:"mode"`
	SHA256 string `json:"sha256"`
}

type Manifest struct {
	SchemaVersion           string          `json:"schema_version"`
	ArchiveSHA256           string          `json:"archive_sha256"`
	ArchiveSize             int64           `json:"archive_size"`
	Platform                string          `json:"platform"`
	HostPlatform            string          `json:"playwright_host_platform"`
	Identity                RuntimeIdentity `json:"runtime_identity"`
	HeadlessRev             string          `json:"headless_shell_revision"`
	FFmpegRev               string          `json:"ffmpeg_revision"`
	Executable              string          `json:"executable_path"`
	ExecutableSHA           string          `json:"executable_sha256"`
	OnlineAcquisitionStatus string          `json:"online_acquisition_status"`
	OfflineTransferStatus   string          `json:"offline_transfer_status"`
	OfflineTransferScope    string          `json:"offline_transfer_scope"`
	OfflineArtifactStatus   string          `json:"offline_browser_artifact_status"`
	OfflineCleanHostStatus  string          `json:"offline_clean_host_status"`
	Files                   []File          `json:"files"`
}

type Expected struct{ Platform, HostPlatform, Package, Version, ChromiumRev, HeadlessRev, FFmpegRev string }

func CurrentPlatform() string {
	arch := runtime.GOARCH
	if arch == "amd64" {
		arch = "x64"
	}
	return runtime.GOOS + "-" + arch
}

// Create produces an uncompressed-content deterministic gzip/tar artifact and
// detached manifest. Both outputs are temp-file/rename committed.
func Create(sourceDir, archivePath, manifestPath string, expected Expected) (Manifest, error) {
	var result Manifest
	inputInfo, err := os.Lstat(sourceDir)
	if err != nil {
		return result, err
	}
	if inputInfo.Mode()&os.ModeSymlink != 0 || !inputInfo.IsDir() {
		return result, fmt.Errorf("offline closure input must be a real directory")
	}
	root, err := filepath.EvalSymlinks(sourceDir)
	if err != nil {
		return result, err
	}
	if home, homeErr := os.UserHomeDir(); homeErr == nil {
		cache, _ := filepath.Abs(filepath.Join(home, ".cache", "ms-playwright"))
		absRoot, _ := filepath.Abs(root)
		if absRoot == cache || strings.HasPrefix(absRoot, cache+string(filepath.Separator)) {
			return result, fmt.Errorf("developer Playwright cache is not an offline artifact source")
		}
	}
	closureBytes, err := os.ReadFile(filepath.Join(root, "browser-closure.json"))
	if err != nil {
		return result, fmt.Errorf("read staged browser closure: %w", err)
	}
	var c Closure
	if err = json.Unmarshal(closureBytes, &c); err != nil {
		return result, err
	}
	if err = validateClosure(c); err != nil {
		return result, err
	}
	if !identityMatchesExpected(c.Identity, expected) || c.Platform != expected.Platform || c.HostPlatform != expected.HostPlatform || c.HeadlessRev != c.Identity.BrowserVersion || c.FFmpegRev != expected.FFmpegRev {
		return result, fmt.Errorf("staged closure does not match installed Playwright package and revision")
	}
	result = Manifest{SchemaVersion: "v3", Platform: c.Platform, HostPlatform: c.HostPlatform, Identity: c.Identity, HeadlessRev: c.HeadlessRev, FFmpegRev: c.FFmpegRev, Executable: c.Executable, ExecutableSHA: c.ExecutableSHA, OnlineAcquisitionStatus: c.OnlineAcquisitionStatus, OfflineTransferStatus: c.OfflineTransferStatus, OfflineTransferScope: c.OfflineTransferScope, OfflineArtifactStatus: c.OfflineArtifactStatus, OfflineCleanHostStatus: c.OfflineCleanHostStatus}
	digest, err := ComputeRuntimeDigest(root)
	if err != nil {
		return Manifest{}, fmt.Errorf("compute staged browser runtime digest: %w", err)
	}
	if digest != c.Identity.SHA256 {
		return Manifest{}, fmt.Errorf("staged browser runtime digest mismatch")
	}
	var paths []string
	err = filepath.WalkDir(root, func(p string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if p == root {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("offline closure symlink rejected: %s", p)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("offline closure entry is not regular: %s", p)
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == ".offline-install-receipt.json" {
			return nil
		}
		if !safePath(rel) {
			return fmt.Errorf("unsafe offline closure path: %s", rel)
		}
		paths = append(paths, rel)
		return nil
	})
	if err != nil {
		return result, err
	}
	sort.Strings(paths)
	if len(paths) == 0 {
		return result, errors.New("offline closure is empty")
	}
	var archiveTmp *os.File
	if err = os.MkdirAll(filepath.Dir(archivePath), 0755); err != nil {
		return result, err
	}
	archiveTmp, err = os.CreateTemp(filepath.Dir(archivePath), ".browser-closure-*.tmp")
	if err != nil {
		return result, err
	}
	archiveTmpName := archiveTmp.Name()
	defer os.Remove(archiveTmpName)
	hash := sha256.New()
	counted := &countWriter{w: io.MultiWriter(archiveTmp, hash)}
	gz := gzip.NewWriter(counted)
	gz.Header.ModTime = time.Time{}
	gz.Header.OS = 255
	tw := tar.NewWriter(gz)
	for _, rel := range paths {
		full := filepath.Join(root, filepath.FromSlash(rel))
		info, e := os.Stat(full)
		if e != nil {
			err = e
			break
		}
		f, e := os.Open(full)
		if e != nil {
			err = e
			break
		}
		fileHash := sha256.New()
		size, e := io.Copy(fileHash, f)
		closeErr := f.Close()
		if e == nil {
			e = closeErr
		}
		if e != nil {
			err = e
			break
		}
		mode := uint32(info.Mode().Perm())
		result.Files = append(result.Files, File{Path: rel, Size: size, Mode: mode, SHA256: hex.EncodeToString(fileHash.Sum(nil))})
		hdr := &tar.Header{Name: rel, Mode: int64(mode), Size: size, Typeflag: tar.TypeReg, Format: tar.FormatUSTAR, ModTime: time.Time{}, Uid: 0, Gid: 0, Uname: "", Gname: ""}
		if err = tw.WriteHeader(hdr); err != nil {
			break
		}
		f, e = os.Open(full)
		if e != nil {
			err = e
			break
		}
		_, err = io.Copy(tw, f)
		closeErr = f.Close()
		if err == nil {
			err = closeErr
		}
		if err != nil {
			break
		}
	}
	if e := tw.Close(); err == nil {
		err = e
	}
	if e := gz.Close(); err == nil {
		err = e
	}
	if e := archiveTmp.Sync(); err == nil {
		err = e
	}
	if e := archiveTmp.Close(); err == nil {
		err = e
	}
	if err != nil {
		return Manifest{}, err
	}
	executableSeen := false
	for _, f := range result.Files {
		if f.Path == c.Executable {
			executableSeen = f.SHA256 == c.ExecutableSHA && (strings.HasPrefix(c.Platform, "windows-") || f.Mode&0111 != 0)
		}
	}
	if !executableSeen || !strings.HasPrefix(c.Executable, "chromium-"+c.Identity.BrowserVersion+"/") {
		return Manifest{}, fmt.Errorf("staged closure executable does not match its pinned manifest")
	}
	result.ArchiveSHA256 = hex.EncodeToString(hash.Sum(nil))
	result.ArchiveSize = counted.n
	if result.ArchiveSize <= 0 || result.ArchiveSize > MaxArchiveBytes {
		return Manifest{}, fmt.Errorf("offline closure archive exceeds size limit")
	}
	if err = verifyTar(archiveTmpName, result); err != nil {
		return Manifest{}, fmt.Errorf("verify generated offline archive: %w", err)
	}
	if err = validateArchiveClosure(archiveTmpName, result, expected); err != nil {
		return Manifest{}, fmt.Errorf("verify generated browser closure: %w", err)
	}
	if err = os.Rename(archiveTmpName, archivePath); err != nil {
		return Manifest{}, err
	}
	manifestBytes, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return Manifest{}, err
	}
	manifestBytes = append(manifestBytes, '\n')
	if err = atomicWrite(manifestPath, manifestBytes, 0644); err != nil {
		return Manifest{}, err
	}
	return result, nil
}

// Install verifies the detached digest, complete tar listing, every file hash,
// and target lock metadata before extracting into a private sibling. The
// existing directory is moved to a rollback slot only after all verification.
func Install(archivePath, manifestPath, destination string, expected Expected) error {
	return installWithReplacement(archivePath, manifestPath, destination, expected, replaceDirectory)
}

func installWithReplacement(archivePath, manifestPath, destination string, expected Expected, replace func(stage, destination, backup string) error) error {
	manifestBytes, err := os.ReadFile(manifestPath)
	if err != nil {
		return err
	}
	var m Manifest
	if err = json.Unmarshal(manifestBytes, &m); err != nil {
		return err
	}
	if err = validateManifest(m, expected); err != nil {
		return err
	}
	parent := filepath.Dir(destination)
	if err = os.MkdirAll(parent, 0755); err != nil {
		return err
	}
	lockDigest := sha256.Sum256([]byte(filepath.Clean(destination)))
	key := "browser-closure-" + hex.EncodeToString(lockDigest[:])
	release, err := artifactlock.AcquireWithPathContext(context.Background(), key, func(string) (string, error) {
		return filepath.Join(parent, ".browser-closure-install.lock"), nil
	})
	if err != nil {
		return err
	}
	defer release()
	archiveInfo, err := os.Stat(archivePath)
	if err != nil {
		return err
	}
	if archiveInfo.Size() != m.ArchiveSize || archiveInfo.Size() <= 0 || archiveInfo.Size() > MaxArchiveBytes {
		return fmt.Errorf("offline archive size mismatch or limit exceeded")
	}
	verified, err := os.CreateTemp(parent, ".verified-browser-closure-*.tar.gz")
	if err != nil {
		return err
	}
	verifiedPath := verified.Name()
	defer os.Remove(verifiedPath)
	source, err := os.Open(archivePath)
	if err != nil {
		_ = verified.Close()
		return err
	}
	h := sha256.New()
	size, copyErr := io.Copy(io.MultiWriter(verified, h), io.LimitReader(source, MaxArchiveBytes+1))
	closeSourceErr := source.Close()
	if copyErr == nil {
		copyErr = closeSourceErr
	}
	if copyErr == nil && size != m.ArchiveSize {
		copyErr = fmt.Errorf("offline archive changed while staging")
	}
	if copyErr == nil && hex.EncodeToString(h.Sum(nil)) != m.ArchiveSHA256 {
		copyErr = fmt.Errorf("offline archive checksum mismatch")
	}
	if copyErr == nil {
		copyErr = verified.Sync()
	}
	closeVerifiedErr := verified.Close()
	if copyErr == nil {
		copyErr = closeVerifiedErr
	}
	if copyErr != nil {
		return copyErr
	}
	if err = verifyTar(verifiedPath, m); err != nil {
		return err
	}
	if err = validateArchiveClosure(verifiedPath, m, expected); err != nil {
		return err
	}
	backup := destination + ".offline-rollback"
	priorRollback := backup + ".install-prior"
	destinationExists, backupExists, err := inspectInstallGenerations(destination, backup, expected)
	if err != nil {
		return err
	}
	if err = recoverPriorRollback(backup, priorRollback, expected, backupExists); err != nil {
		return err
	}
	destinationExists, backupExists, err = inspectInstallGenerations(destination, backup, expected)
	if err != nil {
		return err
	}
	if prior, err := os.ReadFile(filepath.Join(destination, ".offline-install-receipt.json")); err == nil {
		var receipt struct {
			ArchiveSHA256 string `json:"archive_sha256"`
		}
		_ = json.Unmarshal(prior, &receipt)
		if receipt.ArchiveSHA256 == m.ArchiveSHA256 {
			return fmt.Errorf("offline closure replay rejected")
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	stage, err := os.MkdirTemp(parent, ".playwright-closure-install-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	if err = extractTar(verifiedPath, stage); err != nil {
		return err
	}
	digest, err := ComputeRuntimeDigest(stage)
	if err != nil {
		return fmt.Errorf("compute installed browser runtime digest: %w", err)
	}
	if digest != m.Identity.SHA256 {
		return fmt.Errorf("installed browser runtime digest mismatch")
	}
	receipt, _ := json.Marshal(struct {
		SchemaVersion           string          `json:"schema_version"`
		ArchiveSHA256           string          `json:"archive_sha256"`
		Identity                RuntimeIdentity `json:"runtime_identity"`
		OnlineAcquisitionStatus string          `json:"online_acquisition_status"`
		OfflineTransferStatus   string          `json:"offline_transfer_status"`
		OfflineTransferScope    string          `json:"offline_transfer_scope"`
		OfflineArtifactStatus   string          `json:"offline_browser_artifact_status"`
		OfflineCleanHostStatus  string          `json:"offline_clean_host_status"`
	}{"v3", m.ArchiveSHA256, m.Identity, m.OnlineAcquisitionStatus, m.OfflineTransferStatus, m.OfflineTransferScope, m.OfflineArtifactStatus, m.OfflineCleanHostStatus})
	if err = writeFileSync(filepath.Join(stage, ".offline-install-receipt.json"), append(receipt, '\n'), 0644); err != nil {
		return err
	}
	destinationExists, backupExists, err = inspectInstallGenerations(destination, backup, expected)
	if err != nil {
		return err
	}
	priorRollbackMoved := false
	if backupExists {
		if !destinationExists {
			if err = os.Rename(backup, destination); err != nil {
				return err
			}
		} else {
			if _, err = os.Lstat(priorRollback); err == nil {
				return fmt.Errorf("refusing to overwrite a pending browser closure rollback generation")
			} else if !os.IsNotExist(err) {
				return err
			}
			if err = os.Rename(backup, priorRollback); err != nil {
				return fmt.Errorf("preserve previous rollback generation before update: %w", err)
			}
			priorRollbackMoved = true
		}
	}
	if err = replace(stage, destination, backup); err != nil {
		if priorRollbackMoved {
			if restoreErr := os.Rename(priorRollback, backup); restoreErr != nil {
				return errors.Join(err, fmt.Errorf("restore previous rollback generation: %w", restoreErr))
			}
		}
		return err
	}
	if priorRollbackMoved {
		if err = os.RemoveAll(priorRollback); err != nil {
			return fmt.Errorf("new browser closure installed, but prior rollback generation cleanup failed at %s: %w", priorRollback, err)
		}
	}
	return nil
}

// recoverPriorRollback reconciles the package-owned temporary slot left if an
// install process stopped after preserving the older rollback generation but
// before completing the new replacement. It only moves or removes a tree
// after validating its receipt, pinned identity, and payload digest.
func recoverPriorRollback(backup, priorRollback string, expected Expected, backupExists bool) error {
	if _, err := os.Lstat(priorRollback); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if err := validateInstalledGeneration(priorRollback, expected); err != nil {
		return fmt.Errorf("refusing to recover unverified pending rollback generation: %w", err)
	}
	if backupExists {
		// The current rollback slot is the most recently displaced generation.
		// Preserve it and discard only the verified older transactional copy.
		if err := os.RemoveAll(priorRollback); err != nil {
			return fmt.Errorf("remove verified stale rollback staging generation: %w", err)
		}
		return nil
	}
	if err := os.Rename(priorRollback, backup); err != nil {
		return fmt.Errorf("restore verified pending rollback generation: %w", err)
	}
	return nil
}

// inspectInstallGenerations prevents update from replacing an arbitrary path
// or deleting an unverified rollback slot. Only generations owned by this
// package and matching the requested runtime contract may be rotated.
func inspectInstallGenerations(destination, backup string, expected Expected) (bool, bool, error) {
	destinationExists, backupExists := true, true
	if _, err := os.Lstat(destination); err != nil {
		if !os.IsNotExist(err) {
			return false, false, err
		}
		destinationExists = false
	} else if err := validateInstalledGeneration(destination, expected); err != nil {
		return false, false, fmt.Errorf("refusing to replace unverified installed closure: %w", err)
	}
	if _, err := os.Lstat(backup); err != nil {
		if !os.IsNotExist(err) {
			return false, false, err
		}
		backupExists = false
	} else if err := validateInstalledGeneration(backup, expected); err != nil {
		return false, false, fmt.Errorf("refusing to replace unverified rollback closure: %w", err)
	}
	return destinationExists, backupExists, nil
}

// Rollback atomically swaps the installed closure with the one retained by the
// last successful update. Both generations must carry valid install receipts
// and match the requested driver/browser contract before either is exposed.
func Rollback(destination string, expected Expected) error {
	return withDestinationLock(destination, func() error {
		backup := destination + ".offline-rollback"
		if err := validateInstalledGeneration(destination, expected); err != nil {
			return fmt.Errorf("current browser closure is not rollback-safe: %w", err)
		}
		if err := validateInstalledGeneration(backup, expected); err != nil {
			return fmt.Errorf("previous browser closure is not rollback-safe: %w", err)
		}
		return swapDirectories(destination, backup)
	})
}

// Remove removes only a verified closure installed by this package. A stale,
// foreign, or locally modified closure is left untouched for operator review.
func Remove(destination string, expected Expected) error {
	return withDestinationLock(destination, func() error {
		if err := validateInstalledGeneration(destination, expected); err != nil {
			return fmt.Errorf("refusing to remove unverified browser closure: %w", err)
		}
		backup := destination + ".offline-rollback"
		if _, err := os.Lstat(backup); err == nil {
			if err = validateInstalledGeneration(backup, expected); err != nil {
				return fmt.Errorf("refusing to remove unverified rollback closure: %w", err)
			}
			if err = os.RemoveAll(backup); err != nil {
				return err
			}
		} else if !os.IsNotExist(err) {
			return err
		}
		return os.RemoveAll(destination)
	})
}

func withDestinationLock(destination string, fn func() error) error {
	parent := filepath.Dir(destination)
	if err := os.MkdirAll(parent, 0755); err != nil {
		return err
	}
	lockDigest := sha256.Sum256([]byte(filepath.Clean(destination)))
	key := "browser-closure-" + hex.EncodeToString(lockDigest[:])
	release, err := artifactlock.AcquireWithPathContext(context.Background(), key, func(string) (string, error) {
		return filepath.Join(parent, ".browser-closure-install.lock"), nil
	})
	if err != nil {
		return err
	}
	defer release()
	return fn()
}

func validateInstalledGeneration(root string, expected Expected) error {
	info, err := os.Lstat(root)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return fmt.Errorf("generation must be a real directory")
	}
	var receipt struct {
		SchemaVersion string          `json:"schema_version"`
		ArchiveSHA256 string          `json:"archive_sha256"`
		Identity      RuntimeIdentity `json:"runtime_identity"`
	}
	b, err := os.ReadFile(filepath.Join(root, ".offline-install-receipt.json"))
	if err != nil {
		return err
	}
	if err = json.Unmarshal(b, &receipt); err != nil {
		return err
	}
	if receipt.SchemaVersion != "v3" || !validDigest(receipt.ArchiveSHA256) || !identityMatchesExpected(receipt.Identity, expected) {
		return fmt.Errorf("install receipt does not match expected pinned identity")
	}
	closureBytes, err := os.ReadFile(filepath.Join(root, "browser-closure.json"))
	if err != nil {
		return err
	}
	var closure Closure
	if err = json.Unmarshal(closureBytes, &closure); err != nil {
		return err
	}
	if err = validateClosure(closure); err != nil {
		return err
	}
	if closure.Identity != receipt.Identity {
		return fmt.Errorf("receipt and closure identities differ")
	}
	digest, err := ComputeRuntimeDigest(root)
	if err != nil {
		return err
	}
	if digest != receipt.Identity.SHA256 {
		return fmt.Errorf("installed closure payload digest mismatch")
	}
	return nil
}

func validateClosure(c Closure) error {
	if c.SchemaVersion != "v3" || c.Platform == "" || c.HostPlatform == "" || c.Identity.Validate() != nil || c.Identity.Engine != "chromium" || c.Identity.Driver != "rebrowser-playwright-core" || c.HeadlessRev != c.Identity.BrowserVersion || c.FFmpegRev == "" || c.Executable == "" || !validDigest(c.ExecutableSHA) || !safePath(c.Executable) || !validDeliveryStatus(c.OnlineAcquisitionStatus, c.OfflineTransferStatus, c.OfflineTransferScope, c.OfflineArtifactStatus, c.OfflineCleanHostStatus) {
		return fmt.Errorf("invalid staged browser closure manifest")
	}
	return nil
}
func validateManifest(m Manifest, e Expected) error {
	if m.SchemaVersion != "v3" || !identityMatchesExpected(m.Identity, e) || m.Platform != e.Platform || m.HostPlatform != e.HostPlatform || m.HeadlessRev != m.Identity.BrowserVersion || m.FFmpegRev != e.FFmpegRev || !validDigest(m.ArchiveSHA256) || !validDigest(m.ExecutableSHA) || !validDeliveryStatus(m.OnlineAcquisitionStatus, m.OfflineTransferStatus, m.OfflineTransferScope, m.OfflineArtifactStatus, m.OfflineCleanHostStatus) {
		return fmt.Errorf("offline closure metadata mismatch")
	}
	if !safePath(m.Executable) || len(m.Files) == 0 {
		return fmt.Errorf("invalid offline closure file manifest")
	}
	seen := map[string]bool{}
	executableFound := false
	for _, f := range m.Files {
		if !safePath(f.Path) || seen[f.Path] || f.Size < 0 || !validDigest(f.SHA256) || f.Mode&^0777 != 0 {
			return fmt.Errorf("invalid offline closure file entry")
		}
		seen[f.Path] = true
		if f.Path == m.Executable {
			executableFound = f.SHA256 == m.ExecutableSHA && (strings.HasPrefix(m.Platform, "windows-") || f.Mode&0111 != 0)
		}
	}
	if !executableFound || !strings.HasPrefix(m.Executable, "chromium-"+m.Identity.BrowserVersion+"/") {
		return fmt.Errorf("offline executable is absent from the complete file manifest")
	}
	return nil
}

func identityMatchesExpected(identity RuntimeIdentity, expected Expected) bool {
	return identity.Validate() == nil && identity.Engine == "chromium" && identity.Driver == expected.Package && identity.DriverVersion == expected.Version && identity.BrowserVersion == expected.ChromiumRev
}

func validDeliveryStatus(online, offline, scope, artifact, cleanHost string) bool {
	return online == "unsupported-no-governed-browser-source" &&
		offline == "source-fixture-tested-linux-x64" &&
		scope == "Deterministic archive and install fixtures run on linux-x64 only." &&
		artifact == "unqualified-no-provisioned-artifact" &&
		cleanHost == "unqualified-no-receipt"
}

func validateArchiveClosure(archivePath string, m Manifest, e Expected) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	tr := tar.NewReader(gz)
	for {
		h, er := tr.Next()
		if er == io.EOF {
			break
		}
		if er != nil {
			return er
		}
		if h.Name != "browser-closure.json" {
			continue
		}
		b, er := io.ReadAll(io.LimitReader(tr, 1<<20))
		if er != nil {
			return er
		}
		var c Closure
		if er = json.Unmarshal(b, &c); er != nil {
			return er
		}
		if er = validateClosure(c); er != nil {
			return er
		}
		if c.Platform != e.Platform || c.HostPlatform != e.HostPlatform || c.Identity != m.Identity || c.HeadlessRev != m.HeadlessRev || c.FFmpegRev != m.FFmpegRev || c.Executable != m.Executable || c.ExecutableSHA != m.ExecutableSHA || c.OnlineAcquisitionStatus != m.OnlineAcquisitionStatus || c.OfflineTransferStatus != m.OfflineTransferStatus || c.OfflineTransferScope != m.OfflineTransferScope || c.OfflineArtifactStatus != m.OfflineArtifactStatus || c.OfflineCleanHostStatus != m.OfflineCleanHostStatus {
			return fmt.Errorf("offline closure manifest does not match expected package or artifact")
		}
		return nil
	}
	return fmt.Errorf("offline closure manifest missing")
}
func verifyTar(archivePath string, m Manifest) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	tr := tar.NewReader(gz)
	expected := map[string]File{}
	for _, row := range m.Files {
		expected[row.Path] = row
	}
	seen := map[string]bool{}
	for {
		h, er := tr.Next()
		if er == io.EOF {
			break
		}
		if er != nil {
			return er
		}
		if h.Typeflag != tar.TypeReg && h.Typeflag != tar.TypeRegA {
			return fmt.Errorf("offline archive links and non-regular entries are forbidden")
		}
		if !safePath(h.Name) || seen[h.Name] {
			return fmt.Errorf("unsafe or duplicate offline archive path")
		}
		seen[h.Name] = true
		row, ok := expected[h.Name]
		if !ok || h.Size != row.Size || uint32(h.Mode&0777) != row.Mode {
			return fmt.Errorf("offline archive entry does not match manifest: %s", h.Name)
		}
		hash := sha256.New()
		n, er := io.Copy(hash, tr)
		if er != nil {
			return er
		}
		if n != row.Size || hex.EncodeToString(hash.Sum(nil)) != row.SHA256 {
			return fmt.Errorf("offline file checksum mismatch: %s", h.Name)
		}
	}
	if len(seen) != len(expected) {
		return fmt.Errorf("offline archive is missing manifested files")
	}
	return nil
}
func extractTar(archivePath, destination string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	tr := tar.NewReader(gz)
	for {
		h, er := tr.Next()
		if er == io.EOF {
			return nil
		}
		if er != nil {
			return er
		}
		if !safePath(h.Name) || h.Typeflag != tar.TypeReg && h.Typeflag != tar.TypeRegA {
			return fmt.Errorf("unsafe archive entry")
		}
		target := filepath.Join(destination, filepath.FromSlash(h.Name))
		if err = os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			return err
		}
		out, er := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, os.FileMode(h.Mode&0777))
		if er != nil {
			return er
		}
		_, copyErr := io.CopyN(out, tr, h.Size)
		closeErr := out.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
	}
}
func safePath(p string) bool {
	if p == "" || strings.Contains(p, "\\") || strings.HasPrefix(p, "/") || path.Clean(p) != p || p == "." || p == ".." || strings.HasPrefix(p, "../") {
		return false
	}
	return true
}
func validDigest(d string) bool {
	if len(d) != 64 {
		return false
	}
	_, err := hex.DecodeString(d)
	return err == nil && strings.ToLower(d) == d
}
func atomicWrite(path string, b []byte, mode os.FileMode) error {
	if e := os.MkdirAll(filepath.Dir(path), 0755); e != nil {
		return e
	}
	f, e := os.CreateTemp(filepath.Dir(path), ".offline-manifest-*")
	if e != nil {
		return e
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if e = f.Chmod(mode); e != nil {
		_ = f.Close()
		return e
	}
	if _, e = f.Write(b); e != nil {
		_ = f.Close()
		return e
	}
	if e = f.Sync(); e != nil {
		_ = f.Close()
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	return os.Rename(tmp, path)
}
func writeFileSync(path string, b []byte, mode os.FileMode) error {
	f, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if e != nil {
		return e
	}
	if _, e = f.Write(b); e != nil {
		_ = f.Close()
		return e
	}
	return f.Close()
}

type countWriter struct {
	w io.Writer
	n int64
}

func (c *countWriter) Write(b []byte) (int, error) {
	n, e := c.w.Write(b)
	c.n += int64(n)
	return n, e
}
