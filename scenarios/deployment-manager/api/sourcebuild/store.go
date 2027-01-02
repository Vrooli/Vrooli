package sourcebuild

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	component "github.com/vrooli/vrooli/packages/desktop-component"
)

type buildBinding struct {
	SchemaVersion         string `json:"schema_version"`
	ExecutionReviewSHA256 string `json:"execution_review_sha256"`
	Scenario              string `json:"scenario"`
	Version               string `json:"version"`
	Target                string `json:"target"`
	Platform              string `json:"platform,omitempty"`
	Commit                string `json:"commit"`
	ContentManifestSHA256 string `json:"content_manifest_sha256"`
	ScenarioTreeSHA256    string `json:"scenario_tree_sha256"`
	ArchiveSHA256         string `json:"archive_sha256"`
	ArchiveSize           int64  `json:"archive_size"`
	TreeSHA256            string `json:"tree_sha256"`
	EntrySHA256           string `json:"entry_sha256"`
	StartupProof          bool   `json:"startup_proof"`
	CreatedAt             string `json:"created_at"`
}

func (s *Service) bindingPath(reviewSHA, archiveSHA string) string {
	return filepath.Join(s.stateDir, "bindings", reviewSHA+"-"+archiveSHA+".json")
}

func (s *Service) saveBinding(ctx context.Context, binding buildBinding) error {
	if ctx.Err() != nil {
		return newError(CodeBuildFailed, "source build was cancelled while recording its binding", ctx.Err())
	}
	dir := filepath.Join(s.stateDir, "bindings")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return newError(CodeBuildFailed, "create source build binding store failed", err)
	}
	binding.SchemaVersion = SchemaVersion
	if binding.CreatedAt == "" {
		binding.CreatedAt = time.Now().UTC().Truncate(time.Second).Format(time.RFC3339)
	}
	raw, err := json.MarshalIndent(binding, "", "  ")
	if err != nil {
		return newError(CodeBuildFailed, "encode source build binding failed", err)
	}
	path := s.bindingPath(binding.ExecutionReviewSHA256, binding.ArchiveSHA256)
	temp, err := os.CreateTemp(dir, ".binding-*")
	if err != nil {
		return newError(CodeBuildFailed, "create source build binding failed", err)
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if err := temp.Chmod(0600); err != nil {
		temp.Close()
		return newError(CodeBuildFailed, "secure source build binding failed", err)
	}
	if _, err := temp.Write(append(raw, '\n')); err != nil {
		temp.Close()
		return newError(CodeBuildFailed, "write source build binding failed", err)
	}
	if err := temp.Close(); err != nil {
		return newError(CodeBuildFailed, "close source build binding failed", err)
	}
	if existing, err := readRegularSmall(path, 64<<10); err == nil {
		var current buildBinding
		if err := decodeStrict(existing, &current); err == nil &&
			current.ExecutionReviewSHA256 == binding.ExecutionReviewSHA256 && current.ArchiveSHA256 == binding.ArchiveSHA256 &&
			current.EntrySHA256 == binding.EntrySHA256 && current.TreeSHA256 == binding.TreeSHA256 &&
			current.Commit == binding.Commit && current.Scenario == binding.Scenario && current.Version == binding.Version &&
			current.Target == binding.Target && current.Platform == binding.Platform {
			if current.StartupProof == binding.StartupProof {
				return nil
			}
			if current.StartupProof || !binding.StartupProof {
				return newError(CodeBuildFailed, "existing source build binding differs from the verified artifact", nil)
			}
			// A verified signed desktop release may attach the real qualified
			// startup proof to its exact existing stage once. Never downgrade.
		} else {
			return newError(CodeBuildFailed, "existing source build binding differs from the verified artifact", nil)
		}
	} else if !os.IsNotExist(err) {
		return newError(CodeBuildFailed, "inspect source build binding failed", err)
	}
	if err := os.Rename(tempPath, path); err != nil {
		return newError(CodeBuildFailed, "publish source build binding failed", err)
	}
	return nil
}

func (s *Service) loadBinding(reviewSHA, archiveSHA string) (buildBinding, error) {
	var binding buildBinding
	raw, err := readRegularSmall(s.bindingPath(reviewSHA, archiveSHA), 64<<10)
	if err != nil {
		if os.IsNotExist(err) {
			return binding, newError(CodeVerificationFailed, "no pinned source build stage exists for this signed release; build the pinned source first", nil)
		}
		return binding, newError(CodeVerificationFailed, "read pinned source build binding failed", err)
	}
	if err := decodeStrict(raw, &binding); err != nil {
		return binding, newError(CodeVerificationFailed, "decode pinned source build binding failed", err)
	}
	return binding, nil
}

func (s *Service) storeStage(ctx context.Context, stageDir, archiveDigest string, files []string) error {
	artifactsDir := filepath.Join(s.stateDir, "artifacts")
	if err := os.MkdirAll(artifactsDir, 0700); err != nil {
		return newError(CodeBuildFailed, "create source package store failed", err)
	}
	finalDir := filepath.Join(artifactsDir, archiveDigest)
	tempDir, err := os.MkdirTemp(artifactsDir, ".stage-")
	if err != nil {
		return newError(CodeBuildFailed, "create source package store entry failed", err)
	}
	tempRemoved := false
	defer func() {
		if !tempRemoved {
			_ = os.RemoveAll(tempDir)
		}
	}()
	if err := os.Chmod(tempDir, 0700); err != nil {
		return newError(CodeBuildFailed, "secure source package store entry failed", err)
	}
	digests := map[string]string{}
	for _, name := range files {
		source := filepath.Join(stageDir, name)
		limit := int64(maxEntryBytes)
		if name == PackageFileName {
			limit = maxPackageBytes
		}
		digest, size, err := copyBoundedHash(ctx, source, filepath.Join(tempDir, name), limit)
		if err != nil {
			return newError(CodeBuildFailed, "store source build artifact failed", err)
		}
		if name == PackageFileName && (digest != archiveDigest || size <= 0) {
			return newError(CodeBuildFailed, "stored package archive digest does not match the isolated build output", nil)
		}
		digests[name] = digest
	}
	if _, ok := digests[PackageFileName]; !ok {
		return newError(CodeBuildFailed, "source build artifact store is missing the package archive", nil)
	}
	if _, err := os.Lstat(finalDir); err == nil {
		for _, name := range files {
			limit := int64(maxEntryBytes)
			if name == PackageFileName {
				limit = maxPackageBytes
			}
			target := filepath.Join(finalDir, name)
			existing, err := hashRegularFileLimit(target, limit)
			if os.IsNotExist(err) {
				if linkErr := os.Link(filepath.Join(tempDir, name), target); linkErr != nil {
					existing, err = hashRegularFileLimit(target, limit)
					if err != nil || existing != digests[name] {
						return newError(CodeBuildFailed, "stored package digest does not match the verified build output", linkErr)
					}
					continue
				}
				continue
			}
			if err != nil || existing != digests[name] {
				return newError(CodeBuildFailed, "stored package digest does not match the verified build output", err)
			}
		}
		tempRemoved = true
		_ = os.RemoveAll(tempDir)
		return nil
	} else if !os.IsNotExist(err) {
		return newError(CodeBuildFailed, "inspect source package store entry failed", err)
	}
	if err := os.Rename(tempDir, finalDir); err != nil {
		return newError(CodeBuildFailed, "publish source package store entry failed", err)
	}
	tempRemoved = true
	return nil
}

func copyBoundedHash(ctx context.Context, source, dest string, limit int64) (string, int64, error) {
	info, err := os.Lstat(source)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > limit {
		return "", 0, errors.New("artifact is not a bounded regular file")
	}
	in, err := os.Open(source)
	if err != nil {
		return "", 0, err
	}
	defer in.Close()
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", 0, err
	}
	hash := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(out, hash), io.LimitReader(in, limit+1))
	closeErr := out.Close()
	if copyErr != nil || closeErr != nil || n != info.Size() || ctx.Err() != nil {
		_ = os.Remove(dest)
		return "", 0, errors.Join(copyErr, closeErr, ctx.Err(), errors.New("bounded artifact copy failed"))
	}
	return hex.EncodeToString(hash.Sum(nil)), n, nil
}

func hashRegularFileLimit(path string, limit int64) (string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > limit {
		return "", errors.New("artifact is not a bounded regular file")
	}
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	n, err := io.Copy(hash, io.LimitReader(file, limit+1))
	if err != nil || n != info.Size() {
		return "", errors.New("artifact read failed")
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// OpenStage resolves one stored, verified app package stage by its archive
// digest. EntryPath is entry.signed.json when the stage is signed.
func (s *Service) OpenStage(digest string) (Stage, error) {
	digest = strings.TrimSpace(digest)
	if len(digest) != 64 || strings.Trim(digest, "0123456789abcdef") != "" {
		return Stage{}, newError(CodeInvalidRequest, "artifact digest must be a bare lowercase SHA256", nil)
	}
	if s == nil || s.stateDir == "" {
		return Stage{}, newPrerequisite("deployment-manager source-build state storage is unavailable")
	}
	stage, err := openStageAt(filepath.Join(s.stateDir, "artifacts", digest), digest)
	if err != nil {
		return Stage{}, err
	}
	if err := s.verifyOpenStage(stage, digest); err != nil {
		return Stage{}, err
	}
	return stage, nil
}

// verifyOpenStage rechecks the on-disk proof after a restart. A stored signed
// entry must still verify against the configured publisher anchor and match
// the exact unsigned stage entry and archive digest; tampering is refused
// instead of handing an unverified stage to a caller.
func (s *Service) verifyOpenStage(stage Stage, digest string) error {
	unsignedRaw, err := readRegularSmall(filepath.Join(stage.Dir, EntryFileName), maxEntryBytes)
	if err != nil {
		return newError(CodeVerificationFailed, "stored source stage entry is missing or unreadable", err)
	}
	var stored component.Entry
	if err := decodeStrict(unsignedRaw, &stored); err != nil {
		return newError(CodeVerificationFailed, "stored source stage entry is damaged", err)
	}
	if err := stored.ValidateStagedApp(); err != nil {
		return newError(CodeVerificationFailed, "stored source stage entry does not satisfy package rules", err)
	}
	if stored.SHA256 != digest {
		return newError(CodeVerificationFailed, "stored source stage entry does not match the archive digest", nil)
	}
	if !stage.Signed {
		return nil
	}
	anchorPEM, err := readPublisherAnchor(s.publisherAnchorPath)
	if err != nil {
		return newError(CodeVerificationFailed, "stored signed entry cannot be verified without a readable publisher anchor", err)
	}
	signedRaw, err := readRegularSmall(stage.EntryPath, maxEntryBytes)
	if err != nil {
		return newError(CodeVerificationFailed, "stored signed entry is missing or unreadable", err)
	}
	var signed component.SignedEntry
	if err := decodeStrict(signedRaw, &signed); err != nil {
		return newError(CodeVerificationFailed, "stored signed entry is damaged", err)
	}
	if err := signed.Verify(anchorPEM); err != nil {
		return newError(CodeVerificationFailed, "stored signed entry does not verify against the configured publisher anchor", err)
	}
	expected := stored
	if _, err := os.Lstat(filepath.Join(stage.Dir, StartCheckFileName)); err == nil {
		proved, proofErr := stored.WithStartProof(stage.Dir)
		if proofErr != nil {
			return newError(CodeVerificationFailed, "stored startup proof is not valid for the exact package", proofErr)
		}
		expected = proved
	} else if !os.IsNotExist(err) {
		return newError(CodeVerificationFailed, "stored startup proof cannot be inspected", err)
	}
	if err := releaseEntryMatchesPinnedStage(expected, signed.Entry); err != nil {
		return newError(CodeVerificationFailed, "stored signed entry does not match the pinned source artifact", err)
	}
	return nil
}

func openStageAt(dir, digest string) (Stage, error) {
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return Stage{}, newError(CodeInvalidRequest, fmt.Sprintf("source package %s is not stored", digest), err)
	}
	archivePath := filepath.Join(dir, PackageFileName)
	actual, err := hashRegularFileLimit(archivePath, maxPackageBytes)
	if err != nil || actual != digest {
		return Stage{}, newError(CodeInvalidRequest, fmt.Sprintf("source package %s is not stored with its verified digest", digest), err)
	}
	entryPath := filepath.Join(dir, EntryFileName)
	signed := false
	if info, err := os.Lstat(filepath.Join(dir, SignedEntryFileName)); err == nil {
		if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxEntryBytes {
			return Stage{}, newError(CodeInvalidRequest, "stored signed entry is not a bounded regular file", nil)
		}
		entryPath = filepath.Join(dir, SignedEntryFileName)
		signed = true
	}
	if info, err := os.Lstat(entryPath); err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxEntryBytes {
		return Stage{}, newError(CodeInvalidRequest, "stored entry is not a bounded regular file", err)
	}
	return Stage{Dir: dir, EntryPath: entryPath, ArchivePath: archivePath, Signed: signed}, nil
}
