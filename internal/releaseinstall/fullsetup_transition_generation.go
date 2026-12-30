package releaseinstall

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	nodestate "github.com/vrooli/platform-go/nodestate"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/cliinstall"
	"github.com/vrooli/vrooli/internal/config"
	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
)

func fullSetupPublished(target publicbundle.Target, manifest Manifest) bool {
	published, err := companionPublished(manifest, target)
	return err == nil && published
}

func fullSetupProofExpectedFiles(home string, target publicbundle.Target, installDir, binaryPath string, proof *fullSetupProof) ([]FullSetupGenerationFile, error) {
	if proof == nil {
		return nil, errors.New("signed installation evidence is unavailable")
	}
	cliName, bridgeName, agentName := publicbundle.Paths(target, false)
	if strings.TrimSpace(binaryPath) == "" {
		binaryPath = filepath.Join(installDir, cliName)
	}
	watchdogName, loopName, loopManifestName := publicbundle.SupportPaths(target, false)
	specs := []struct {
		asset, path, kind string
		mode              os.FileMode
	}{
		{publicbundle.CLIAssetName(target), binaryPath, "install", 0o755},
		{publicbundle.CLIAssetName(target) + publicbundle.SidecarSuffix, binaryPath + publicbundle.SidecarSuffix, "install", 0o644},
		{publicbundle.BridgeCLIAssetName(target), filepath.Join(installDir, bridgeName), "install", 0o755},
		{publicbundle.BridgeCLIAssetName(target) + publicbundle.SidecarSuffix, filepath.Join(installDir, bridgeName+publicbundle.SidecarSuffix), "install", 0o644},
		{publicbundle.AgentAssetName(target), filepath.Join(installDir, agentName), "install", 0o755},
		{publicbundle.AgentAssetName(target) + publicbundle.SidecarSuffix, filepath.Join(installDir, agentName+publicbundle.SidecarSuffix), "install", 0o644},
		{publicbundle.WatchdogAssetName(target), filepath.Join(installDir, watchdogName), "install", 0o755},
		{publicbundle.AutohealLoopAssetName(target), filepath.Join(installDir, loopName), "install", 0o755},
		{publicbundle.AutohealLoopManifestAssetName(target), filepath.Join(installDir, loopManifestName), "install", 0o644},
	}
	if fullSetupPublished(target, proof.Manifest) {
		specs = append(specs,
			struct {
				asset, path, kind string
				mode              os.FileMode
			}{publicbundle.CompanionAssetName(target), filepath.Join(installDir, publicbundle.WindowsCompanion), "install", 0o755},
			struct {
				asset, path, kind string
				mode              os.FileMode
			}{publicbundle.CompanionAssetName(target) + publicbundle.SidecarSuffix, filepath.Join(installDir, publicbundle.WindowsCompanion+publicbundle.SidecarSuffix), "install", 0o644},
		)
	}
	if proof.Identity.ResourceArtifacts {
		artifacts, err := parseResourceArtifacts(proof.ResourceIndexRaw, proof.Manifest, target.OS, target.Arch)
		if err != nil {
			return nil, err
		}
		root := nodestate.RuntimeArtifactsDir(home)
		for _, artifact := range artifacts {
			specs = append(specs, struct {
				asset, path, kind string
				mode              os.FileMode
			}{artifact.Asset, filepath.Join(root, artifact.Name, artifact.Version, artifact.Asset), "resource", 0o755})
		}
	}
	seen := map[string]bool{}
	files := make([]FullSetupGenerationFile, 0, len(specs))
	for _, spec := range specs {
		expected, ok := proof.Manifest[spec.asset]
		if !ok || !isHexSHA256(expected) {
			return nil, fmt.Errorf("signed manifest has no valid digest for %s", spec.asset)
		}
		clean := filepath.Clean(spec.path)
		if seen[clean] {
			continue
		}
		seen[clean] = true
		files = append(files, FullSetupGenerationFile{
			Path: clean, Asset: spec.asset, Kind: spec.kind,
			SHA256: expected, Mode: uint32(spec.mode.Perm()),
		})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files, nil
}

func fullSetupTargetArtifactSpecs(ctx context.Context, home string, target publicbundle.Target, installDir, binaryPath string, proof *fullSetupProof) ([]FullSetupGenerationFile, error) {
	files, err := fullSetupProofExpectedFiles(home, target, installDir, binaryPath, proof)
	if err != nil {
		return nil, err
	}
	for i := range files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		info, err := os.Lstat(files[i].Path)
		if err != nil {
			return nil, fmt.Errorf("installed %s: %w", files[i].Asset, err)
		}
		if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("installed %s is not a regular non-symlink file", files[i].Asset)
		}
		if uint32(info.Mode().Perm()) != files[i].Mode {
			return nil, fmt.Errorf("installed %s has changed file permissions", files[i].Asset)
		}
		digest, err := hashRegularFileStreaming(ctx, files[i].Path, info, nil)
		if err != nil {
			return nil, err
		}
		if !strings.EqualFold(digest, files[i].SHA256) {
			return nil, fmt.Errorf("installed %s has changed bytes", files[i].Asset)
		}
		files[i].Size = info.Size()
	}
	return files, nil
}

func fullSetupEvidenceDigest(files map[string][]byte) string {
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	hasher := sha256.New()
	for _, name := range names {
		_, _ = io.WriteString(hasher, name+"\x00"+hashBytes(files[name])+"\x00")
	}
	return hex.EncodeToString(hasher.Sum(nil))
}

func readFullSetupEvidenceFiles(dir string, resourceArtifacts bool) (map[string][]byte, uint64, error) {
	names := []string{ManifestAsset, SignatureAsset, PublicKeyAsset, InfoAsset, fullSetupEvidenceIdentityName}
	if resourceArtifacts {
		names = append(names, ResourceIndexAsset)
	}
	files := make(map[string][]byte, len(names))
	var total uint64
	for _, name := range names {
		raw, err := readPrivateEvidenceFile(dir, name, fullSetupMaxAssetBytes)
		if err != nil {
			return nil, 0, err
		}
		files[name] = raw
		total += uint64(len(raw))
	}
	return files, total, nil
}

func fullSetupGenerationSnapshotDigest(record fullSetupGenerationRecord) (string, error) {
	record.SnapshotSHA256 = ""
	raw, err := json.Marshal(record)
	if err != nil {
		return "", err
	}
	return hashBytes(raw), nil
}

func fullSetupGenerationRefFromRecord(record fullSetupGenerationRecord) FullSetupGenerationRef {
	return FullSetupGenerationRef{
		ManifestSHA256: record.ManifestSHA256, Version: record.Version, Revision: record.Revision,
		Channel: record.Channel, SourceDigest: record.SourceDigest, Publisher: record.Publisher,
		Profile: record.Profile, Target: record.Target, SourceTreeDigest: record.SourceTreeDigest,
		Bytes: record.TotalBytes, SnapshotSHA256: record.SnapshotSHA256,
	}
}

func captureFullSetupGeneration(ctx context.Context, home string, anchor []byte, target publicbundle.Target, lookPath func(string) (string, error), allowPending bool) (fullSetupGenerationRecord, FullSetupReadiness, error) {
	readiness, inspection, err := inspectFullSetup(ctx, home, lookPath, anchor, allowPending, target)
	if err != nil {
		return fullSetupGenerationRecord{}, readiness, err
	}
	if !inspection.present || inspection.proof == nil || inspection.conflict || inspection.pending {
		return fullSetupGenerationRecord{}, readiness, errors.New("the current full installation is not verified and intact")
	}
	if !fullSetupInstallIntact(readiness) || !readiness.Removal.Compatible || len(readiness.Removal.MissingOwnership) > 0 {
		return fullSetupGenerationRecord{}, readiness, errors.New("the current full installation is missing files or removal ownership")
	}
	receipt, found, err := ReadReceipt(home)
	if err != nil {
		return fullSetupGenerationRecord{}, readiness, err
	}
	if !found {
		return fullSetupGenerationRecord{}, readiness, errors.New("the current full installation has no receipt")
	}
	proof := inspection.proof
	identity := proof.Identity
	if identity.Target != target || receipt.Version != identity.Version || receipt.Revision != identity.Revision ||
		receipt.Channel != identity.Channel || receipt.Dirty != identity.Dirty || receipt.BuiltAt != identity.BuiltAt ||
		receipt.SetupProfile != identity.Profile || !strings.EqualFold(receipt.SourceDigest, identity.SourceDigest) {
		return fullSetupGenerationRecord{}, readiness, errors.New("the installed receipt does not match its signed installation evidence")
	}
	principal, err := config.CurrentPrivatePrincipal()
	if err != nil {
		return fullSetupGenerationRecord{}, readiness, err
	}
	binding := fullSetupAccountBinding(home, principal, identity.Target, receipt.InstallDir, receipt.SourceRoot, receipt.SetupProfile)
	if binding != identity.AccountBinding {
		return fullSetupGenerationRecord{}, readiness, errors.New("the signed installation evidence belongs to a different account or location")
	}
	files, err := fullSetupTargetArtifactSpecs(ctx, home, target, receipt.InstallDir, receipt.BinaryPath, proof)
	if err != nil {
		return fullSetupGenerationRecord{}, readiness, err
	}
	evidenceFiles, evidenceBytes, err := readFullSetupEvidenceFiles(fullSetupEvidenceDir(home), identity.ResourceArtifacts)
	if err != nil {
		return fullSetupGenerationRecord{}, readiness, err
	}
	pointerRaw, err := os.ReadFile(repocontract.SourceRootPointerPath(home))
	if err != nil {
		return fullSetupGenerationRecord{}, readiness, err
	}
	if strings.TrimSpace(string(pointerRaw)) != receipt.SourceRoot {
		return fullSetupGenerationRecord{}, readiness, errors.New("the source root pointer does not match the verified receipt")
	}
	record := fullSetupGenerationRecord{
		SchemaVersion: fullSetupGenerationSchemaVersion, ManifestSHA256: identity.ManifestSHA256,
		AccountBinding: identity.AccountBinding, Version: identity.Version, Revision: identity.Revision,
		Channel: identity.Channel, Dirty: identity.Dirty, BuiltAt: identity.BuiltAt,
		SourceDigest: identity.SourceDigest, Publisher: identity.Publisher, SourceTreeDigest: identity.SourceTreeDigest,
		Target: identity.Target, Profile: identity.Profile, ResourceArtifacts: identity.ResourceArtifacts,
		InstallDir: receipt.InstallDir, SourceRoot: receipt.SourceRoot, Receipt: receipt,
		SourcePointer: strings.TrimSpace(string(pointerRaw)), EvidenceDigest: fullSetupEvidenceDigest(evidenceFiles),
		EvidenceBytes: evidenceBytes, Files: files,
	}
	record.Receipt.InstalledAt = ""
	var total uint64
	for i := range record.Files {
		record.Files[i].Stored = fmt.Sprintf("%s/%06d", fullSetupGenerationFilesName, i+1)
		total += uint64(record.Files[i].Size)
	}
	record.TotalBytes = total + evidenceBytes
	record.SnapshotSHA256, err = fullSetupGenerationSnapshotDigest(record)
	if err != nil {
		return fullSetupGenerationRecord{}, readiness, err
	}
	return record, readiness, nil
}

func writePrivateStagedFile(path string, raw []byte) error {
	if err := config.EnsurePrivateDirectory(filepath.Dir(path), config.PrivatePathPolicy{}); err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, writeErr := file.Write(raw)
	syncErr := file.Sync()
	closeErr := file.Close()
	if err := errors.Join(writeErr, syncErr, closeErr); err != nil {
		return err
	}
	return nil
}

type fullSetupContextReader struct {
	ctx context.Context
	r   io.Reader
}

func (r fullSetupContextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(p)
}

func copyFileWithExpectedDigest(ctx context.Context, source, destination, expected string) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	in, err := os.Open(source)
	if err != nil {
		return 0, err
	}
	defer in.Close()
	if err := config.EnsurePrivateDirectory(filepath.Dir(destination), config.PrivatePathPolicy{}); err != nil {
		return 0, err
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	out, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return 0, err
	}
	hasher := sha256.New()
	written, copyErr := io.CopyBuffer(io.MultiWriter(out, hasher), fullSetupContextReader{ctx: ctx, r: in}, make([]byte, 64<<10))
	syncErr := out.Sync()
	closeErr := out.Close()
	if err := errors.Join(copyErr, syncErr, closeErr); err != nil {
		return written, err
	}
	if actual := hex.EncodeToString(hasher.Sum(nil)); actual != expected {
		return written, fmt.Errorf("retained file %s changed while it was being copied", filepath.Base(source))
	}
	return written, nil
}

// persistFullSetupGeneration retains one verified signed generation privately
// and idempotently. An existing snapshot is verified, never overwritten.
func persistFullSetupGeneration(ctx context.Context, home string, anchor []byte, target publicbundle.Target, lookPath func(string) (string, error)) (FullSetupGenerationRef, error) {
	if err := ctx.Err(); err != nil {
		return FullSetupGenerationRef{}, err
	}
	record, _, err := captureFullSetupGeneration(ctx, home, anchor, target, lookPath, true)
	if err != nil {
		return FullSetupGenerationRef{}, err
	}
	if err := ctx.Err(); err != nil {
		return FullSetupGenerationRef{}, err
	}
	root := fullSetupGenerationRoot(home)
	if err := checkRuntimePath(filepath.Dir(root)); err != nil {
		return FullSetupGenerationRef{}, err
	}
	if err := config.EnsurePrivateDirectory(root, config.PrivatePathPolicy{}); err != nil {
		return FullSetupGenerationRef{}, err
	}
	final := fullSetupGenerationDir(home, record.ManifestSHA256)
	replaceExisting := false
	var existingRecord fullSetupGenerationRecord
	if _, err := os.Lstat(final); err == nil {
		stored, _, err := verifyStoredFullSetupGeneration(ctx, home, anchor, target, record.ManifestSHA256)
		if err != nil {
			return FullSetupGenerationRef{}, fmt.Errorf("verify existing retained generation: %w", err)
		}
		if stored.SnapshotSHA256 == record.SnapshotSHA256 {
			if err := (Options{Home: home}).recordInstall(cliinstall.InstallEntry{
				Scope: cliinstall.ScopeRuntime, Kind: cliinstall.EntryDirectory, Path: final, Prefix: root,
			}); err != nil {
				return FullSetupGenerationRef{}, err
			}
			return fullSetupGenerationRefFromRecord(stored), nil
		}
		if !fullSetupGenerationCoreEqual(stored, record) {
			return FullSetupGenerationRef{}, errors.New("the retained signed generation no longer matches the verified current installation")
		}
		// The same release and files are unchanged; only recorded local
		// evidence (for example setup completion after a files-only install)
		// changed. Replace the snapshot with the verified current evidence.
		replaceExisting = true
		existingRecord = stored
	} else if !errors.Is(err, os.ErrNotExist) {
		return FullSetupGenerationRef{}, err
	}
	stage := filepath.Join(root, fullSetupGenerationStagePrefix+rand.Text())
	if err := config.EnsurePrivateDirectory(stage, config.PrivatePathPolicy{}); err != nil {
		return FullSetupGenerationRef{}, err
	}
	published := false
	defer func() {
		if !published {
			_ = discardFullSetupPrivateStage(stage, false)
		}
	}()
	for _, file := range record.Files {
		destination := filepath.Join(stage, filepath.FromSlash(file.Stored))
		if _, err := copyFileWithExpectedDigest(ctx, file.Path, destination, file.SHA256); err != nil {
			return FullSetupGenerationRef{}, err
		}
	}
	evidenceFiles, _, err := readFullSetupEvidenceFiles(fullSetupEvidenceDir(home), record.ResourceArtifacts)
	if err != nil {
		return FullSetupGenerationRef{}, err
	}
	names := make([]string, 0, len(evidenceFiles))
	for name := range evidenceFiles {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if err := writePrivateStagedFile(filepath.Join(stage, fullSetupGenerationEvidenceName, name), evidenceFiles[name]); err != nil {
			return FullSetupGenerationRef{}, err
		}
	}
	raw, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return FullSetupGenerationRef{}, err
	}
	if err := writePrivateStagedFile(filepath.Join(stage, fullSetupGenerationMetaName), append(raw, '\n')); err != nil {
		return FullSetupGenerationRef{}, err
	}
	if err := config.SyncOwnedDirectoryChain(stage); err != nil {
		return FullSetupGenerationRef{}, err
	}
	var quarantine string
	if replaceExisting {
		quarantine = filepath.Join(root, fullSetupGenerationStagePrefix+"replace-"+rand.Text())
		if err := os.Rename(final, quarantine); err != nil {
			return FullSetupGenerationRef{}, fmt.Errorf("prepare retained generation replacement: %w", err)
		}
	}
	if err := config.PublishOwnedDirectory(stage, final); err != nil {
		if quarantine != "" {
			_ = os.Rename(quarantine, final)
			return FullSetupGenerationRef{}, err
		}
		if errors.Is(err, os.ErrExist) {
			stored, _, verifyErr := verifyStoredFullSetupGeneration(ctx, home, anchor, target, record.ManifestSHA256)
			if verifyErr != nil {
				return FullSetupGenerationRef{}, verifyErr
			}
			if stored.SnapshotSHA256 != record.SnapshotSHA256 {
				return FullSetupGenerationRef{}, errors.New("a concurrent retained generation does not match the verified current installation")
			}
			if err := (Options{Home: home}).recordInstall(cliinstall.InstallEntry{
				Scope: cliinstall.ScopeRuntime, Kind: cliinstall.EntryDirectory, Path: final, Prefix: root,
			}); err != nil {
				return FullSetupGenerationRef{}, err
			}
			return fullSetupGenerationRefFromRecord(stored), nil
		}
		return FullSetupGenerationRef{}, err
	}
	published = true
	if err := (Options{Home: home}).recordInstall(cliinstall.InstallEntry{
		Scope: cliinstall.ScopeRuntime, Kind: cliinstall.EntryDirectory, Path: final, Prefix: root,
	}); err != nil {
		_ = removeVerifiedFullSetupGenerationTree(final, record)
		if quarantine != "" {
			_ = os.Rename(quarantine, final)
		}
		return FullSetupGenerationRef{}, errors.Join(err, errors.New("retained generation was not recorded and was safely removed"))
	}
	if quarantine != "" {
		if err := removeVerifiedFullSetupGenerationTree(quarantine, existingRecord); err != nil {
			return FullSetupGenerationRef{}, fmt.Errorf("remove replaced retained generation snapshot: %w", err)
		}
	}
	return fullSetupGenerationRefFromRecord(record), nil
}

func fullSetupGenerationCoreEqual(a, b fullSetupGenerationRecord) bool {
	normalize := func(record fullSetupGenerationRecord) string {
		record.EvidenceDigest = ""
		record.EvidenceBytes = 0
		record.SnapshotSHA256 = ""
		record.TotalBytes = 0
		raw, _ := json.Marshal(record)
		return string(raw)
	}
	return normalize(a) == normalize(b)
}

func verifyStoredFullSetupGeneration(ctx context.Context, home string, anchor []byte, target publicbundle.Target, manifestSHA string) (fullSetupGenerationRecord, *fullSetupProof, error) {
	if err := ctx.Err(); err != nil {
		return fullSetupGenerationRecord{}, nil, err
	}
	if !isHexSHA256(manifestSHA) {
		return fullSetupGenerationRecord{}, nil, errors.New("a retained generation digest is required")
	}
	dir := fullSetupGenerationDir(home, manifestSHA)
	parent := filepath.Dir(dir)
	if err := checkRuntimePath(parent); err != nil {
		return fullSetupGenerationRecord{}, nil, fmt.Errorf("retained generation location: %w", err)
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return fullSetupGenerationRecord{}, nil, fmt.Errorf("retained generation is missing: %w", err)
	}
	if err := config.VerifyPrivatePath(dir, info, config.PrivatePathPolicy{}); err != nil {
		return fullSetupGenerationRecord{}, nil, fmt.Errorf("retained generation is not private or is redirected: %w", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fullSetupGenerationRecord{}, nil, err
	}
	allowedTop := map[string]bool{fullSetupGenerationMetaName: true, fullSetupGenerationEvidenceName: true, fullSetupGenerationFilesName: true}
	for _, entry := range entries {
		if !allowedTop[entry.Name()] {
			return fullSetupGenerationRecord{}, nil, fmt.Errorf("retained generation has foreign file %q", entry.Name())
		}
	}
	raw, err := readPrivateEvidenceFile(dir, fullSetupGenerationMetaName, fullSetupTransitionMaxRecordBytes)
	if err != nil {
		return fullSetupGenerationRecord{}, nil, err
	}
	var record fullSetupGenerationRecord
	if err := json.Unmarshal(raw, &record); err != nil {
		return fullSetupGenerationRecord{}, nil, fmt.Errorf("decode retained generation: %w", err)
	}
	if record.SchemaVersion != fullSetupGenerationSchemaVersion || record.ManifestSHA256 != manifestSHA ||
		!isHexSHA256(record.AccountBinding) || !isHexSHA256(record.SourceDigest) ||
		!isHexSHA256(record.SourceTreeDigest) || !isHexSHA256(record.EvidenceDigest) ||
		!isHexSHA256(record.SnapshotSHA256) || record.Target != target {
		return fullSetupGenerationRecord{}, nil, errors.New("retained generation record is invalid")
	}
	proof, _, err := readFullSetupProofFromDir(filepath.Join(dir, fullSetupGenerationEvidenceName), anchor)
	if err != nil {
		return fullSetupGenerationRecord{}, nil, fmt.Errorf("authenticate retained generation evidence: %w", err)
	}
	identity := proof.Identity
	if identity.ManifestSHA256 != record.ManifestSHA256 || identity.Version != record.Version ||
		identity.Revision != record.Revision || identity.Channel != record.Channel || identity.Dirty != record.Dirty ||
		identity.BuiltAt != record.BuiltAt || !strings.EqualFold(identity.SourceDigest, record.SourceDigest) ||
		identity.Publisher != record.Publisher || identity.SourceTreeDigest != record.SourceTreeDigest ||
		identity.Target != record.Target || identity.Profile != record.Profile ||
		identity.ResourceArtifacts != record.ResourceArtifacts || identity.AccountBinding != record.AccountBinding {
		return fullSetupGenerationRecord{}, nil, errors.New("retained generation record does not match its signed evidence")
	}
	evidenceFiles, evidenceBytes, err := readFullSetupEvidenceFiles(filepath.Join(dir, fullSetupGenerationEvidenceName), record.ResourceArtifacts)
	if err != nil {
		return fullSetupGenerationRecord{}, nil, err
	}
	if fullSetupEvidenceDigest(evidenceFiles) != record.EvidenceDigest || evidenceBytes != record.EvidenceBytes {
		return fullSetupGenerationRecord{}, nil, errors.New("retained generation evidence bytes do not match the record")
	}
	if record.Receipt.Version != record.Version || record.Receipt.Revision != record.Revision ||
		record.Receipt.Channel != record.Channel || record.Receipt.Dirty != record.Dirty ||
		record.Receipt.BuiltAt != record.BuiltAt || !strings.EqualFold(record.Receipt.SourceDigest, record.SourceDigest) ||
		record.Receipt.InstallDir != record.InstallDir || record.Receipt.SourceRoot != record.SourceRoot ||
		record.Receipt.SetupProfile != record.Profile || record.Receipt.Runtime != nil || record.Receipt.CLIOnly ||
		record.SourcePointer != record.SourceRoot {
		return fullSetupGenerationRecord{}, nil, errors.New("retained generation receipt does not match the signed evidence")
	}
	principal, err := config.CurrentPrivatePrincipal()
	if err != nil {
		return fullSetupGenerationRecord{}, nil, err
	}
	if fullSetupAccountBinding(home, principal, record.Target, record.InstallDir, record.SourceRoot, record.Profile) != record.AccountBinding {
		return fullSetupGenerationRecord{}, nil, errors.New("the retained generation belongs to a different account or location")
	}
	storedDir := filepath.Join(dir, fullSetupGenerationFilesName)
	storedEntries, err := os.ReadDir(storedDir)
	if err != nil {
		return fullSetupGenerationRecord{}, nil, err
	}
	expectedStored := map[string]bool{}
	for _, file := range record.Files {
		if err := ctx.Err(); err != nil {
			return fullSetupGenerationRecord{}, nil, err
		}
		if !strings.HasPrefix(file.Stored, fullSetupGenerationFilesName+"/") ||
			!filepath.IsLocal(filepath.FromSlash(file.Stored)) || file.Asset == "" ||
			!isHexSHA256(file.SHA256) || file.Mode&^uint32(fullSetupGenerationModeMask) != 0 {
			return fullSetupGenerationRecord{}, nil, errors.New("retained generation file record is invalid")
		}
		if _, ok := proof.Manifest[file.Asset]; !ok || !strings.EqualFold(proof.Manifest[file.Asset], file.SHA256) {
			return fullSetupGenerationRecord{}, nil, errors.New("retained generation file digests do not match the signed manifest")
		}
		expectedStored[filepath.Base(file.Stored)] = true
		path := filepath.Join(dir, filepath.FromSlash(file.Stored))
		info, err := os.Lstat(path)
		if err != nil {
			return fullSetupGenerationRecord{}, nil, err
		}
		if err := config.VerifyPrivatePath(path, info, config.PrivatePathPolicy{}); err != nil {
			return fullSetupGenerationRecord{}, nil, err
		}
		digest, err := hashRegularFileStreaming(ctx, path, info, nil)
		if err != nil {
			return fullSetupGenerationRecord{}, nil, err
		}
		if !strings.EqualFold(digest, file.SHA256) || info.Size() != file.Size {
			return fullSetupGenerationRecord{}, nil, errors.New("retained generation stored file bytes are damaged")
		}
	}
	for _, entry := range storedEntries {
		if !expectedStored[entry.Name()] {
			return fullSetupGenerationRecord{}, nil, fmt.Errorf("retained generation has foreign stored file %q", entry.Name())
		}
	}
	digest, err := fullSetupGenerationSnapshotDigest(record)
	if err != nil {
		return fullSetupGenerationRecord{}, nil, err
	}
	if digest != record.SnapshotSHA256 {
		return fullSetupGenerationRecord{}, nil, errors.New("retained generation record digest does not match its contents")
	}
	return record, proof, nil
}

func readSignedProofForTarget(dir string, anchor []byte, target publicbundle.Target) (*fullSetupProof, map[string][]byte, error) {
	info, err := os.Lstat(dir)
	if err != nil {
		return nil, nil, err
	}
	if err := config.VerifyPrivatePath(dir, info, config.PrivatePathPolicy{}); err != nil {
		return nil, nil, err
	}
	allowed := map[string]bool{ManifestAsset: true, SignatureAsset: true, PublicKeyAsset: true, InfoAsset: true, ResourceIndexAsset: true}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, err
	}
	names := map[string]bool{}
	for _, entry := range entries {
		if !allowed[entry.Name()] {
			return nil, nil, fmt.Errorf("transition target proof has foreign file %q", entry.Name())
		}
		names[entry.Name()] = true
	}
	for _, required := range []string{ManifestAsset, SignatureAsset, PublicKeyAsset, InfoAsset} {
		if !names[required] {
			return nil, nil, fmt.Errorf("transition target proof is missing %s", required)
		}
	}
	raw := make(map[string][]byte, len(names))
	for name := range names {
		fileRaw, err := readPrivateEvidenceFile(dir, name, fullSetupMaxAssetBytes)
		if err != nil {
			return nil, nil, err
		}
		raw[name] = fileRaw
	}
	effectiveAnchor := raw[PublicKeyAsset]
	if len(anchor) > 0 {
		if !stringsEqualTrimmed(raw[PublicKeyAsset], anchor) {
			return nil, nil, errors.New("transition target proof uses a different release publisher key")
		}
		effectiveAnchor = anchor
	}
	if err := verifySignature(raw[ManifestAsset], raw[SignatureAsset], effectiveAnchor); err != nil {
		return nil, nil, err
	}
	manifest, err := parseManifest(raw[ManifestAsset])
	if err != nil {
		return nil, nil, err
	}
	releaseInfo, err := loadReleaseInfo(raw[InfoAsset])
	if err != nil {
		return nil, nil, err
	}
	if hashBytes(raw[InfoAsset]) != manifest[InfoAsset] {
		return nil, nil, errors.New("transition target descriptor does not match the signed manifest")
	}
	if err := validateReleaseInfo(releaseInfo, manifest, target); err != nil {
		return nil, nil, err
	}
	if err := validateNodeBundleManifest(manifest, target); err != nil {
		return nil, nil, err
	}
	sourceDigest, ok := manifest[SourceAsset]
	if !ok || !isHexSHA256(sourceDigest) || !strings.EqualFold(sourceDigest, releaseInfo.SourceSHA256) {
		return nil, nil, errors.New("transition target proof has no valid source digest")
	}
	identity := fullSetupEvidence{
		SchemaVersion: fullSetupEvidenceSchemaVersion, Version: releaseInfo.Version, Revision: releaseInfo.Revision,
		Channel: releaseInfo.Channel, Dirty: releaseInfo.Dirty, BuiltAt: releaseInfo.BuiltAt,
		SourceDigest: sourceDigest, Publisher: publisherFingerprint(effectiveAnchor),
		ManifestSHA256: hashBytes(raw[ManifestAsset]), Target: target, Profile: "transition",
		ResourceArtifacts: names[ResourceIndexAsset],
	}
	var resourceRaw []byte
	if names[ResourceIndexAsset] {
		indexDigest, ok := manifest[ResourceIndexAsset]
		if !ok || !isHexSHA256(indexDigest) || hashBytes(raw[ResourceIndexAsset]) != indexDigest {
			return nil, nil, errors.New("transition target resource index does not match the signed manifest")
		}
		if _, err := parseResourceArtifacts(raw[ResourceIndexAsset], manifest, target.OS, target.Arch); err != nil {
			return nil, nil, err
		}
		resourceRaw = raw[ResourceIndexAsset]
	}
	return &fullSetupProof{Identity: identity, Manifest: manifest, Info: releaseInfo, ResourceIndexRaw: resourceRaw}, raw, nil
}

func publishFullSetupTransitionEvidence(home string, files map[string][]byte) (string, error) {
	root := fullSetupTransitionRoot(home)
	if err := checkRuntimePath(filepath.Dir(root)); err != nil {
		return "", err
	}
	if err := config.EnsurePrivateDirectory(root, config.PrivatePathPolicy{}); err != nil {
		return "", err
	}
	dir := fullSetupTransitionEvidenceDir(home)
	if info, err := os.Lstat(dir); err == nil {
		if err := config.VerifyPrivatePath(dir, info, config.PrivatePathPolicy{}); err != nil {
			return "", err
		}
		existing, err := readDirFileNames(dir)
		if err != nil {
			return "", err
		}
		expected := make([]string, 0, len(files))
		for name := range files {
			expected = append(expected, name)
		}
		sort.Strings(expected)
		if strings.Join(existing, "\x00") != strings.Join(expected, "\x00") {
			return "", errors.New("an unrelated transition target proof already exists")
		}
		for name, raw := range files {
			got, err := readPrivateEvidenceFile(dir, name, fullSetupMaxAssetBytes)
			if err != nil || !bytesEqual(got, raw) {
				return "", errors.New("an unrelated transition target proof already exists")
			}
		}
		return fullSetupEvidenceDigest(files), nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	stage := filepath.Join(root, fullSetupTransitionStagePrefix+rand.Text())
	if err := config.EnsurePrivateDirectory(stage, config.PrivatePathPolicy{}); err != nil {
		return "", err
	}
	published := false
	defer func() {
		if !published {
			_ = discardFullSetupPrivateStage(stage, true)
		}
	}()
	for name, raw := range files {
		if !fullSetupEvidenceFileNames[name] || name == fullSetupEvidenceIdentityName {
			return "", fmt.Errorf("unknown transition target proof file %q", name)
		}
		if err := writePrivateStagedFile(filepath.Join(stage, name), raw); err != nil {
			return "", err
		}
	}
	if err := config.SyncOwnedDirectoryChain(stage); err != nil {
		return "", err
	}
	if err := config.PublishOwnedDirectory(stage, dir); err != nil {
		return "", err
	}
	published = true
	return fullSetupEvidenceDigest(files), nil
}

func readDirFileNames(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	sort.Strings(names)
	return names, nil
}

func bytesEqual(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
