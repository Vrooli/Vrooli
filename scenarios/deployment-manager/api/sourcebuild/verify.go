package sourcebuild

import (
	"bytes"
	"context"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	component "github.com/vrooli/vrooli/packages/desktop-component"
)

type verifiedStage struct {
	unsigned       component.Entry
	expected       component.Entry
	unsignedBytes  []byte
	unsignedDigest string
	archivePath    string
	archiveDigest  string
	archiveSize    int64
	startupProof   bool
	startupFile    bool
}

func validateStage(ctx context.Context, stageDir string, req Request, plan BuildPlan) (verifiedStage, error) {
	var stage verifiedStage
	entries, err := os.ReadDir(stageDir)
	if err != nil {
		return stage, newError(CodeVerificationFailed, "read built stage failed", err)
	}
	allowed := map[string]bool{EntryFileName: true, PackageFileName: true}
	if plan.RequiresStartupProof {
		allowed[StartCheckFileName] = true
	}
	seen := map[string]bool{}
	for _, entry := range entries {
		name := entry.Name()
		if !allowed[name] {
			return stage, newError(CodeVerificationFailed, fmt.Sprintf("built stage contains an unexpected file %q", name), nil)
		}
		if seen[name] {
			return stage, newError(CodeVerificationFailed, "built stage contains a duplicate file", nil)
		}
		seen[name] = true
		info, err := os.Lstat(filepath.Join(stageDir, name))
		if err != nil || !info.Mode().IsRegular() {
			return stage, newError(CodeVerificationFailed, fmt.Sprintf("built stage file %q is not a regular file", name), err)
		}
	}
	if !seen[EntryFileName] || !seen[PackageFileName] {
		return stage, newError(CodeVerificationFailed, "built stage is missing entry.json or component.tar.gz", nil)
	}
	entryBytes, err := readRegularSmall(filepath.Join(stageDir, EntryFileName), maxEntryBytes)
	if err != nil {
		return stage, newError(CodeVerificationFailed, "read built entry failed", err)
	}
	var entry component.Entry
	if err := decodeStrict(entryBytes, &entry); err != nil {
		return stage, newError(CodeVerificationFailed, "decode built entry failed", err)
	}
	if entry.Kind != component.KindApp || entry.ID != req.Scenario || entry.Owner != req.Scenario ||
		entry.Version != req.Version || entry.OS != plan.OS || entry.Arch != plan.Arch {
		return stage, newError(CodeVerificationFailed, "built entry does not match the requested scenario, version and target", nil)
	}
	if plan.RequiresStartupProof {
		if entry.Desktop == nil {
			return stage, newError(CodeVerificationFailed, "desktop target did not produce a desktop app package", nil)
		}
	} else if entry.Desktop != nil {
		return stage, newError(CodeVerificationFailed, "package target produced a desktop app package", nil)
	}
	if err := entry.ValidateStagedApp(); err != nil {
		return stage, newError(CodeVerificationFailed, "built entry does not satisfy the existing package rules", err)
	}
	archivePath := filepath.Join(stageDir, PackageFileName)
	info, err := os.Lstat(archivePath)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxPackageBytes || info.Size() != entry.Size {
		return stage, newError(CodeVerificationFailed, "built package archive size does not match the entry", err)
	}
	digest, err := hashRegularFile(archivePath)
	if err != nil || digest != entry.SHA256 {
		return stage, newError(CodeVerificationFailed, "built package archive digest does not match the entry", err)
	}
	if err := verifyArchive(ctx, stageDir, entry); err != nil {
		return stage, err
	}
	stage.unsigned = entry
	stage.expected = entry
	stage.unsignedBytes = entryBytes
	stage.unsignedDigest = sha256Hex(entryBytes)
	stage.archivePath = archivePath
	stage.archiveDigest = digest
	stage.archiveSize = info.Size()
	if plan.RequiresStartupProof {
		if _, err := os.Lstat(filepath.Join(stageDir, StartCheckFileName)); err == nil {
			proved, proofErr := entry.WithStartProof(stageDir)
			if proofErr != nil || !proved.HasDesktopProof() {
				if proofErr == nil {
					proofErr = errors.New("desktop startup proof does not identify the exact package and target")
				}
				return stage, newError(CodeVerificationFailed, "built desktop startup proof is not valid for the exact package and target", proofErr)
			}
			stage.expected = proved
			stage.startupProof = true
			stage.startupFile = true
		} else if !os.IsNotExist(err) {
			return stage, newError(CodeVerificationFailed, "inspect built desktop startup proof failed", err)
		}
	}
	return stage, nil
}

func verifyArchive(ctx context.Context, stageDir string, entry component.Entry) error {
	verifyRoot, err := os.MkdirTemp(filepath.Dir(stageDir), ".verify-")
	if err != nil {
		return newError(CodeVerificationFailed, "create package verification workspace failed", err)
	}
	defer os.RemoveAll(verifyRoot)
	tree := filepath.Join(verifyRoot, "tree")
	if err := entry.Unpack(ctx, filepath.Join(stageDir, PackageFileName), tree); err != nil {
		return newError(CodeVerificationFailed, "built package archive does not satisfy the existing package rules", err)
	}
	if err := entry.VerifyAppTree(tree); err != nil {
		return newError(CodeVerificationFailed, "built package tree differs from its entry", err)
	}
	return nil
}

func decodeAndVerifySigned(raw []byte, anchorPEM string, req Request, plan BuildPlan) (component.SignedEntry, error) {
	var signed component.SignedEntry
	if len(raw) == 0 || len(raw) > maxEntryBytes {
		return signed, newError(CodeVerificationFailed, "signed release entry is empty or exceeds the bounded size", nil)
	}
	if err := decodeStrict(raw, &signed); err != nil {
		return signed, newError(CodeVerificationFailed, "decode signed release entry failed", err)
	}
	if err := signed.Verify(anchorPEM); err != nil {
		return signed, newError(CodeVerificationFailed, "signed release entry does not verify against the configured publisher anchor", err)
	}
	entry := signed.Entry
	if entry.Kind != component.KindApp || entry.ID != req.Scenario || entry.Owner != req.Scenario ||
		entry.Version != req.Version || entry.OS != plan.OS || entry.Arch != plan.Arch {
		return signed, newError(CodeVerificationFailed, "signed release identity does not match the pinned scenario, version and target", nil)
	}
	if plan.RequiresStartupProof {
		if entry.Desktop == nil || !entry.HasDesktopProof() {
			return signed, newError(CodeVerificationFailed, "signed desktop release lacks a valid native startup proof", nil)
		}
	} else if entry.Desktop != nil {
		return signed, newError(CodeVerificationFailed, "signed desktop release cannot bind to a package target", nil)
	}
	return signed, nil
}

// validateSignedMedia validates a caller-supplied already-signed release
// against the configured publisher anchor and the exact stored unsigned stage.
func validateSignedMedia(ctx context.Context, mediaDir, storedStageDir string, expectedArchiveDigest string, req Request, plan BuildPlan, anchorPEM string) (component.SignedEntry, []byte, string, error) {
	raw, err := readRegularSmall(filepath.Join(mediaDir, SignedEntryFileName), maxEntryBytes)
	if err != nil {
		return component.SignedEntry{}, nil, "", newError(CodeVerificationFailed, "read signed release entry failed", err)
	}
	signed, err := decodeAndVerifySigned(raw, anchorPEM, req, plan)
	if err != nil {
		return signed, nil, "", err
	}
	entry := signed.Entry
	storedBytes, err := readRegularSmall(filepath.Join(storedStageDir, EntryFileName), maxEntryBytes)
	if err != nil {
		return signed, nil, "", newError(CodeVerificationFailed, "read pinned source stage entry failed", err)
	}
	var stored component.Entry
	if err := decodeStrict(storedBytes, &stored); err != nil {
		return signed, nil, "", newError(CodeVerificationFailed, "decode pinned source stage entry failed", err)
	}
	if err := stored.ValidateStagedApp(); err != nil {
		return signed, nil, "", newError(CodeVerificationFailed, "pinned source stage entry does not satisfy package rules", err)
	}
	if stored.SHA256 != expectedArchiveDigest || entry.SHA256 != expectedArchiveDigest ||
		entry.OS != stored.OS || entry.Arch != stored.Arch || entry.TreeSHA256 != stored.TreeSHA256 {
		return signed, nil, "", newError(CodeVerificationFailed, "signed release does not match the exact pinned source artifact", nil)
	}
	expected := stored
	if plan.RequiresStartupProof {
		if _, err := os.Lstat(filepath.Join(storedStageDir, StartCheckFileName)); err != nil {
			if os.IsNotExist(err) {
				return signed, nil, "", newError(CodeVerificationFailed, "pinned source stage has no desktop startup proof for the signed release", nil)
			}
			return signed, nil, "", newError(CodeVerificationFailed, "inspect pinned desktop startup proof failed", err)
		}
		proved, proofErr := stored.WithStartProof(storedStageDir)
		if proofErr != nil {
			return signed, nil, "", newError(CodeVerificationFailed, "pinned desktop startup proof is not valid", proofErr)
		}
		if proved.Startup == nil || entry.Startup == nil || *proved.Startup != *entry.Startup {
			return signed, nil, "", newError(CodeVerificationFailed, "signed desktop startup proof differs from the pinned source stage", nil)
		}
		expected = proved
	}
	if err := releaseEntryMatchesPinnedStage(expected, entry); err != nil {
		return signed, nil, "", newError(CodeVerificationFailed, "signed release entry does not match the exact pinned source artifact", err)
	}
	if err := verifyArchive(ctx, mediaDir, entry); err != nil {
		return signed, nil, "", err
	}
	return signed, raw, sha256Hex(raw), nil
}

// releaseEntryMatchesPinnedStage compares immutable release facts while
// allowing the separate release owner to supply the package delivery address
// that the unsigned stage does not carry. A builder-supplied stage address is
// inert metadata and must still match when present.
func releaseEntryMatchesPinnedStage(stored, signed component.Entry) error {
	if stored.ArtifactURL != "" && stored.ArtifactURL != signed.ArtifactURL {
		return fmt.Errorf("release entry artifact address differs from the reviewed source stage")
	}
	expected := stored
	expected.ArtifactURL = signed.ArtifactURL
	left, leftErr := expected.CanonicalBytes()
	right, rightErr := signed.CanonicalBytes()
	if rightErr != nil {
		return rightErr
	}
	if leftErr != nil {
		return leftErr
	}
	if !bytes.Equal(left, right) {
		return fmt.Errorf("release entry does not match the exact pinned source artifact")
	}
	return nil
}

func readRegularSmall(path string, limit int64) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > limit {
		return nil, fmt.Errorf("file is not a bounded regular file")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) != info.Size() {
		return nil, fmt.Errorf("file changed while reading")
	}
	return raw, nil
}

func decodeStrict[T any](raw []byte, target *T) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return errors.New("expected exactly one JSON value")
	}
	return nil
}

func sha256Hex(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func readPublisherAnchor(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", errors.New("publisher anchor is not configured")
	}
	raw, err := readRegularSmall(path, 64<<10)
	if err != nil {
		return "", errors.New("publisher anchor is not a readable bounded regular file")
	}
	block, _ := pem.Decode(raw)
	if block == nil || block.Type != "PUBLIC KEY" {
		return "", errors.New("publisher anchor must be a PEM PUBLIC KEY")
	}
	parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return "", errors.New("publisher anchor public key cannot be parsed")
	}
	if _, ok := parsed.(*rsa.PublicKey); !ok {
		return "", errors.New("publisher anchor must be an RSA public key")
	}
	return string(raw), nil
}

func requireBuilderIsolation(outcome IsolationOutcome) error {
	if outcome.Backend == "" || outcome.Backend == "none" || len(outcome.Enforcements) == 0 {
		return newPrerequisite("managed execution did not report protected isolation provenance")
	}
	deniedNetwork := false
	containedFilesystem := false
	for _, item := range outcome.Enforcements {
		switch item {
		case "network-deny":
			deniedNetwork = true
		case "filesystem-write-containment", "workspace-write-policy":
			containedFilesystem = true
		}
	}
	if !deniedNetwork || !containedFilesystem {
		return newPrerequisite("workspace-sandbox must enforce network-deny and filesystem containment for source builds")
	}
	return nil
}
