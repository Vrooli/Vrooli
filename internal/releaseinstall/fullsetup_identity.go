package releaseinstall

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	nodestate "github.com/vrooli/platform-go/nodestate"
	repocontract "github.com/vrooli/repo-contract-go"
	installtrust "github.com/vrooli/vrooli/install"
	"github.com/vrooli/vrooli/internal/cliinstall"
	"github.com/vrooli/vrooli/internal/config"
	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
	setupcontract "github.com/vrooli/vrooli/packages/setup-contract"
	"golang.org/x/mod/semver"
)

const (
	fullSetupEvidenceSchemaVersion = 1
	fullSetupEvidenceIdentityName  = "identity.json"
	fullSetupEvidenceStagePrefix   = ".evidence-"
	fullSetupEvidenceQuarantinePre = ".quarantine-evidence-"
)

var fullSetupEvidenceFileNames = map[string]bool{
	ManifestAsset:                 true,
	SignatureAsset:                true,
	PublicKeyAsset:                true,
	InfoAsset:                     true,
	ResourceIndexAsset:            true,
	fullSetupEvidenceIdentityName: true,
}

// FullSetupEvidence is the private, minimal public proof of one full setup.
// It contains hashes and release identity only: no home/install/source paths,
// no account principal and no source working tree.
type fullSetupEvidence struct {
	SchemaVersion     int                 `json:"schema_version"`
	AccountBinding    string              `json:"account_binding"`
	Version           string              `json:"version"`
	Revision          string              `json:"revision"`
	Channel           string              `json:"channel"`
	Dirty             bool                `json:"dirty,omitempty"`
	BuiltAt           string              `json:"built_at,omitempty"`
	SourceDigest      string              `json:"source_digest"`
	Publisher         string              `json:"publisher"`
	ManifestSHA256    string              `json:"manifest_sha256"`
	Target            publicbundle.Target `json:"target"`
	Profile           string              `json:"profile"`
	SourceTreeDigest  string              `json:"source_tree_digest"`
	ResourceArtifacts bool                `json:"resource_artifacts,omitempty"`
	SetupCompleted    bool                `json:"setup_completed"`
}

type fullSetupProof struct {
	Identity         fullSetupEvidence
	Manifest         Manifest
	Info             ReleaseInfo
	ResourceIndexRaw []byte
}

type fullSetupInspection struct {
	present      bool
	pending      bool
	conflict     bool
	proof        *fullSetupProof
	setupFailure *fullSetupPendingSetup
}

// FullSetupInstallationIdentity is the read-only, path-free identity the
// removal owner can use with the standard cliinstall uninstall planner.
type FullSetupInstallationIdentity struct {
	SchemaVersion     int                     `json:"schema_version"`
	State             string                  `json:"state"`
	Present           bool                    `json:"present"`
	Verified          bool                    `json:"verified"`
	Managed           bool                    `json:"managed"`
	Version           string                  `json:"version,omitempty"`
	Revision          string                  `json:"revision,omitempty"`
	Channel           string                  `json:"channel,omitempty"`
	SourceDigest      string                  `json:"source_digest,omitempty"`
	Publisher         string                  `json:"publisher,omitempty"`
	ManifestSHA256    string                  `json:"manifest_sha256,omitempty"`
	Profile           string                  `json:"profile,omitempty"`
	Target            publicbundle.Target     `json:"target"`
	RemovalOwner      string                  `json:"removal_owner"`
	RemovalCompatible bool                    `json:"removal_compatible"`
	RemovalScope      cliinstall.InstallScope `json:"removal_scope,omitempty"`
}

// IdentifyFullSetupInstallation is a read-only owner capability for removal
// planning. It verifies the installed receipt, actual source root, persisted
// signed release proof and ownership ledger with the compiled release anchor,
// then returns only path-free public facts. It never deletes or repairs files.
func IdentifyFullSetupInstallation(ctx context.Context, home string) (FullSetupInstallationIdentity, error) {
	return identifyFullSetupInstallationWithAnchor(ctx, home, installtrust.ReleasePublicKey())
}

func identifyFullSetupInstallationWithAnchor(ctx context.Context, home string, anchor []byte) (FullSetupInstallationIdentity, error) {
	readiness, inspection, err := inspectFullSetup(ctx, home, nil, anchor, false, currentTarget())
	if err != nil {
		return FullSetupInstallationIdentity{}, err
	}
	identity := FullSetupInstallationIdentity{
		SchemaVersion: FullSetupSchemaVersion, State: readiness.State,
		Present: inspection.present, RemovalOwner: readiness.Removal.Owner,
		RemovalCompatible: readiness.Removal.Compatible,
	}
	identity.Verified = inspection.present && fullSetupInstallIntact(readiness) &&
		(!inspection.pending || inspection.setupFailure != nil)
	if inspection.proof != nil {
		proof := inspection.proof.Identity
		identity.Version, identity.Revision, identity.Channel = proof.Version, proof.Revision, proof.Channel
		identity.SourceDigest, identity.Publisher, identity.ManifestSHA256 = proof.SourceDigest, proof.Publisher, proof.ManifestSHA256
		identity.Profile, identity.Target = proof.Profile, proof.Target
	} else if inspection.present {
		identity.Version, identity.Revision, identity.Channel = readiness.Version, readiness.Revision, readiness.Channel
		identity.SourceDigest, identity.Profile = readiness.SourceDigest, readiness.Profile
	}
	if inspection.present {
		identity.RemovalScope = cliinstall.ScopeAll
	}
	identity.Managed = identity.Present && identity.Verified && identity.RemovalCompatible &&
		(!inspection.pending || inspection.setupFailure != nil)
	return identity, nil
}

func fullSetupEvidenceDir(home string) string {
	return filepath.Join(filepath.Dir(ReceiptPath(home)), "state", "full-setup", "installed")
}

func fullSetupAccountBinding(home, principal string, target publicbundle.Target, installDir, sourceRoot, profile string) string {
	raw, _ := json.Marshal([]string{"full-setup-evidence-v1", principal, home, target.OS, target.Arch, installDir, sourceRoot, profile})
	return hashBytes(raw)
}

func fullSetupPendingMatchesReceipt(pending *fullSetupPending, receipt Receipt) bool {
	if pending == nil || pending.Setup == nil || receipt.Runtime != nil || receipt.CLIOnly {
		return false
	}
	if strings.TrimSpace(receipt.InstallDir) == "" || strings.TrimSpace(receipt.SourceRoot) == "" {
		return false
	}
	return pending.Version == receipt.Version &&
		strings.EqualFold(pending.SourceDigest, receipt.SourceDigest) &&
		pending.Profile == receipt.SetupProfile &&
		filepath.Clean(pending.InstallDir) == filepath.Clean(receipt.InstallDir) &&
		filepath.Clean(pending.SourceRoot) == filepath.Clean(receipt.SourceRoot)
}

func writeFullSetupEvidence(ctx context.Context, home string, prepared *preparedFullSetup, plan FullSetupPlan, anchor []byte, setupCompleted bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if prepared == nil || len(strings.TrimSpace(string(anchor))) == 0 {
		return errors.New("authenticated full setup evidence requires a prepared release and trust anchor")
	}
	receipt, found, err := ReadReceipt(home)
	if err != nil {
		return err
	}
	cli, _, _ := publicbundle.Paths(plan.Target, false)
	if !found || receipt.Runtime != nil || receipt.CLIOnly || receipt.SetupProfile != plan.Profile.Name ||
		receipt.InstallDir != plan.Location.InstallDir || receipt.SourceRoot != plan.Location.SourceDir ||
		receipt.BinaryPath != filepath.Join(plan.Location.InstallDir, cli) ||
		receipt.Version != plan.Release.Version || receipt.Revision != plan.Release.Revision ||
		receipt.Channel != plan.Release.Channel || receipt.Dirty != plan.Release.Dirty ||
		receipt.BuiltAt != plan.Release.BuiltAt || !strings.EqualFold(receipt.SourceDigest, plan.Release.SourceDigest) {
		return errors.New("the installed receipt does not match the reviewed full setup")
	}
	manifestRaw, err := readRegular(prepared.files[ManifestAsset], manifestLimit)
	if err != nil {
		return fmt.Errorf("read authenticated release manifest: %w", err)
	}
	signatureRaw, err := readRegular(prepared.files[SignatureAsset], signatureLimit)
	if err != nil {
		return fmt.Errorf("read authenticated release signature: %w", err)
	}
	publicKeyRaw, err := readRegular(prepared.files[PublicKeyAsset], signatureLimit)
	if err != nil {
		return fmt.Errorf("read release public key: %w", err)
	}
	if !stringsEqualTrimmed(publicKeyRaw, anchor) {
		return errors.New("full setup evidence refuses a different release publisher key")
	}
	if err := verifySignature(manifestRaw, signatureRaw, anchor); err != nil {
		return fmt.Errorf("authenticate release manifest for installation evidence: %w", err)
	}
	if hashBytes(manifestRaw) != plan.Release.ManifestSHA256 || publisherFingerprint(anchor) != plan.Release.Publisher {
		return errors.New("the prepared release changed after review")
	}
	manifest, err := parseManifest(manifestRaw)
	if err != nil {
		return err
	}
	infoRaw, err := readRegular(prepared.files[InfoAsset], provenanceLimit)
	if err != nil {
		return fmt.Errorf("read authenticated release descriptor: %w", err)
	}
	if hashBytes(infoRaw) != manifest[InfoAsset] {
		return errors.New("release descriptor does not match the signed manifest")
	}
	info, err := loadReleaseInfo(infoRaw)
	if err != nil {
		return err
	}
	if err := validateReleaseInfo(info, manifest, plan.Target); err != nil {
		return fmt.Errorf("release provenance: %w", err)
	}
	if err := validateNodeBundleManifest(manifest, plan.Target); err != nil {
		return err
	}
	if info.Version != plan.Release.Version || info.Revision != plan.Release.Revision || info.Channel != plan.Release.Channel ||
		info.Dirty != plan.Release.Dirty || info.BuiltAt != plan.Release.BuiltAt || !strings.EqualFold(info.SourceSHA256, plan.Release.SourceDigest) {
		return errors.New("the signed release identity does not match the reviewed release")
	}
	files := map[string][]byte{
		ManifestAsset: manifestRaw, SignatureAsset: signatureRaw, PublicKeyAsset: publicKeyRaw, InfoAsset: infoRaw,
	}
	resourceArtifacts := false
	if plan.Selection.ResourceArtifacts {
		if _, ok := manifest[ResourceIndexAsset]; ok {
			indexRaw, readErr := readRegular(prepared.files[ResourceIndexAsset], 16<<20)
			if readErr != nil {
				return fmt.Errorf("read signed resource artifact index: %w", readErr)
			}
			if hashBytes(indexRaw) != manifest[ResourceIndexAsset] {
				return errors.New("resource artifact index does not match the signed manifest")
			}
			if _, parseErr := parseResourceArtifacts(indexRaw, manifest, plan.Target.OS, plan.Target.Arch); parseErr != nil {
				return parseErr
			}
			files[ResourceIndexAsset] = indexRaw
			resourceArtifacts = true
		}
	}
	sourceTreeDigest, err := fullSetupSourceTreeDigest(ctx, receipt.SourceRoot)
	if err != nil {
		return fmt.Errorf("verify installed source material before recording evidence: %w", err)
	}
	principal, err := config.CurrentPrivatePrincipal()
	if err != nil {
		return fmt.Errorf("resolve account for full setup evidence: %w", err)
	}
	identity := fullSetupEvidence{
		SchemaVersion:  fullSetupEvidenceSchemaVersion,
		AccountBinding: fullSetupAccountBinding(home, principal, plan.Target, receipt.InstallDir, receipt.SourceRoot, receipt.SetupProfile),
		Version:        info.Version, Revision: info.Revision, Channel: info.Channel, Dirty: info.Dirty, BuiltAt: info.BuiltAt,
		SourceDigest: manifest[SourceAsset], Publisher: plan.Release.Publisher, ManifestSHA256: hashBytes(manifestRaw),
		Target: plan.Target, Profile: plan.Profile.Name, SourceTreeDigest: sourceTreeDigest,
		ResourceArtifacts: resourceArtifacts, SetupCompleted: setupCompleted,
	}
	encoded, err := json.MarshalIndent(identity, "", "  ")
	if err != nil {
		return err
	}
	files[fullSetupEvidenceIdentityName] = append(encoded, '\n')
	return publishFullSetupEvidence(ctx, home, files)
}

// existingFullSetupCompleted reports whether the current signed evidence for
// this exact planned installation already records a successful setup. It is
// used only to avoid downgrading completed evidence during same-release repair.
// Legacy evidence without the explicit field is treated as incomplete.
func existingFullSetupCompleted(home string, anchor []byte, plan FullSetupPlan, receipt Receipt) bool {
	proof, _, err := readFullSetupProof(home, anchor)
	if err != nil || proof == nil {
		return false
	}
	identity := proof.Identity
	if !identity.SetupCompleted {
		return false
	}
	if identity.Target != plan.Target || identity.Version != plan.Release.Version ||
		identity.Revision != plan.Release.Revision || identity.Channel != plan.Release.Channel ||
		identity.Dirty != plan.Release.Dirty || identity.BuiltAt != plan.Release.BuiltAt ||
		!strings.EqualFold(identity.SourceDigest, plan.Release.SourceDigest) ||
		identity.Publisher != plan.Release.Publisher || identity.ManifestSHA256 != plan.Release.ManifestSHA256 ||
		identity.Profile != plan.Profile.Name {
		return false
	}
	principal, err := config.CurrentPrivatePrincipal()
	if err != nil {
		return false
	}
	expected := fullSetupAccountBinding(home, principal, plan.Target, receipt.InstallDir, receipt.SourceRoot, receipt.SetupProfile)
	return expected == identity.AccountBinding
}

func stringsEqualTrimmed(a, b []byte) bool {
	return bytes.Equal(bytes.TrimSpace(a), bytes.TrimSpace(b))
}

func publishFullSetupEvidence(ctx context.Context, home string, files map[string][]byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	parent := filepath.Dir(fullSetupEvidenceDir(home))
	if err := checkRuntimePath(parent); err != nil {
		return err
	}
	if err := config.EnsurePrivateDirectory(parent, config.PrivatePathPolicy{}); err != nil {
		return err
	}
	stage := filepath.Join(parent, fullSetupEvidenceStagePrefix+rand.Text())
	if err := config.EnsurePrivateDirectory(stage, config.PrivatePathPolicy{}); err != nil {
		return err
	}
	published := false
	defer func() {
		if !published {
			_ = os.RemoveAll(stage)
		}
	}()
	names := make([]string, 0, len(files))
	for name := range files {
		if !fullSetupEvidenceFileNames[name] {
			return fmt.Errorf("unknown full setup evidence file %q", name)
		}
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if err := ctx.Err(); err != nil {
			return err
		}
		path := filepath.Join(stage, name)
		if err := writeEvidenceStageFile(path, files[name]); err != nil {
			return err
		}
	}
	if err := config.SyncOwnedDirectoryChain(stage); err != nil {
		return err
	}
	final := fullSetupEvidenceDir(home)
	var quarantine string
	if _, err := os.Lstat(final); err == nil {
		if err := inspectFullSetupEvidenceForReplace(final); err != nil {
			return err
		}
		quarantine = filepath.Join(parent, fullSetupEvidenceQuarantinePre+rand.Text())
		if err := os.Rename(final, quarantine); err != nil {
			return fmt.Errorf("quarantine previous full setup evidence: %w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := config.PublishOwnedDirectory(stage, final); err != nil {
		if quarantine != "" {
			if restoreErr := os.Rename(quarantine, final); restoreErr != nil {
				return errors.Join(err, fmt.Errorf("restore previous full setup evidence: %w", restoreErr))
			}
		}
		return err
	}
	published = true
	if quarantine != "" {
		_ = os.RemoveAll(quarantine)
	}
	if err := (Options{Home: home}).recordInstall(cliinstall.InstallEntry{
		Scope: cliinstall.ScopeRuntime, Kind: cliinstall.EntryDirectory, Path: final, Prefix: parent,
	}); err != nil {
		return err
	}
	return nil
}

func writeEvidenceStageFile(path string, raw []byte) error {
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
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if err := config.VerifyPrivatePath(path, info, config.PrivatePathPolicy{}); err != nil {
		return fmt.Errorf("check staged full setup evidence: %w", err)
	}
	return nil
}

func inspectFullSetupEvidenceForReplace(dir string) error {
	if err := checkRuntimePath(dir); err != nil {
		return err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if err := config.VerifyPrivatePath(dir, info, config.PrivatePathPolicy{}); err != nil {
		return fmt.Errorf("check previous full setup evidence: %w", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !fullSetupEvidenceFileNames[entry.Name()] {
			return fmt.Errorf("refusing to replace full setup evidence containing foreign file %q", entry.Name())
		}
		path := filepath.Join(dir, entry.Name())
		fileInfo, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if !fileInfo.Mode().IsRegular() || fileInfo.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to replace redirected full setup evidence %q", entry.Name())
		}
		if err := config.VerifyPrivatePath(path, fileInfo, config.PrivatePathPolicy{}); err != nil {
			return fmt.Errorf("check previous full setup evidence %q: %w", entry.Name(), err)
		}
	}
	return nil
}

func readFullSetupProof(home string, anchor []byte) (*fullSetupProof, string, error) {
	return readFullSetupProofFromDir(fullSetupEvidenceDir(home), anchor)
}

func readFullSetupProofFromDir(dir string, anchor []byte) (*fullSetupProof, string, error) {
	parent := filepath.Dir(dir)
	if err := checkRuntimePath(parent); err != nil {
		info, statErr := os.Lstat(dir)
		if errors.Is(statErr, os.ErrNotExist) {
			return nil, "missing", errors.New("no offline signed installation evidence is recorded")
		}
		_ = info
		return nil, "damaged", fmt.Errorf("full setup evidence location is redirected: %w", err)
	}
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, "missing", errors.New("no offline signed installation evidence is recorded")
	}
	if err != nil {
		return nil, "damaged", err
	}
	if err := config.VerifyPrivatePath(dir, info, config.PrivatePathPolicy{}); err != nil {
		return nil, "damaged", fmt.Errorf("full setup installation evidence is not private or is redirected: %w", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, "damaged", err
	}
	names := map[string]bool{}
	for _, entry := range entries {
		if !fullSetupEvidenceFileNames[entry.Name()] {
			return nil, "damaged", fmt.Errorf("unexpected foreign file %q in full setup installation evidence", entry.Name())
		}
		names[entry.Name()] = true
	}
	if !names[fullSetupEvidenceIdentityName] {
		return nil, "damaged", errors.New("full setup installation evidence has no identity record")
	}
	for _, name := range []string{ManifestAsset, SignatureAsset, PublicKeyAsset, InfoAsset} {
		if !names[name] {
			return nil, "damaged", fmt.Errorf("full setup installation evidence is missing %s", name)
		}
	}
	identityRaw, err := readPrivateEvidenceFile(dir, fullSetupEvidenceIdentityName, 1<<20)
	if err != nil {
		return nil, "damaged", err
	}
	var identity fullSetupEvidence
	if err := json.Unmarshal(identityRaw, &identity); err != nil {
		return nil, "damaged", fmt.Errorf("decode full setup installation evidence: %w", err)
	}
	if err := validateFullSetupEvidence(identity); err != nil {
		return nil, "damaged", err
	}
	if identity.ResourceArtifacts {
		if !names[ResourceIndexAsset] {
			return nil, "damaged", errors.New("full setup installation evidence is missing the selected resource index")
		}
	} else if names[ResourceIndexAsset] {
		return nil, "damaged", errors.New("full setup installation evidence has an unexpected resource index")
	}
	manifestRaw, err := readPrivateEvidenceFile(dir, ManifestAsset, manifestLimit)
	if err != nil {
		return nil, "damaged", err
	}
	signatureRaw, err := readPrivateEvidenceFile(dir, SignatureAsset, signatureLimit)
	if err != nil {
		return nil, "damaged", err
	}
	publicKeyRaw, err := readPrivateEvidenceFile(dir, PublicKeyAsset, signatureLimit)
	if err != nil {
		return nil, "damaged", err
	}
	infoRaw, err := readPrivateEvidenceFile(dir, InfoAsset, provenanceLimit)
	if err != nil {
		return nil, "damaged", err
	}
	effectiveAnchor := publicKeyRaw
	if len(anchor) > 0 {
		if !stringsEqualTrimmed(publicKeyRaw, anchor) {
			return nil, "publisher", errors.New("the recorded release publisher key does not match the compiled release owner key")
		}
		effectiveAnchor = anchor
	}
	if hashBytes(manifestRaw) != identity.ManifestSHA256 {
		return nil, "damaged", errors.New("the signed release manifest does not match the installation evidence digest")
	}
	if err := verifySignature(manifestRaw, signatureRaw, effectiveAnchor); err != nil {
		return nil, "damaged", fmt.Errorf("the recorded signed release manifest is no longer authentic: %w", err)
	}
	if publisherFingerprint(effectiveAnchor) != identity.Publisher {
		return nil, "publisher", errors.New("the installation evidence publisher does not match the authenticated release publisher")
	}
	manifest, err := parseManifest(manifestRaw)
	if err != nil {
		return nil, "damaged", err
	}
	releaseInfo, err := loadReleaseInfo(infoRaw)
	if err != nil {
		return nil, "damaged", err
	}
	if err := validateReleaseInfo(releaseInfo, manifest, identity.Target); err != nil {
		return nil, "damaged", fmt.Errorf("recorded release descriptor: %w", err)
	}
	if err := validateNodeBundleManifest(manifest, identity.Target); err != nil {
		return nil, "damaged", err
	}
	if releaseInfo.Version != identity.Version || releaseInfo.Revision != identity.Revision || releaseInfo.Channel != identity.Channel ||
		releaseInfo.Dirty != identity.Dirty || releaseInfo.BuiltAt != identity.BuiltAt || !strings.EqualFold(releaseInfo.SourceSHA256, identity.SourceDigest) {
		return nil, "damaged", errors.New("the installation evidence does not match the signed release descriptor")
	}
	sourceDigest, ok := manifest[SourceAsset]
	if !ok || !isHexSHA256(sourceDigest) || !strings.EqualFold(sourceDigest, identity.SourceDigest) {
		return nil, "damaged", errors.New("the installation evidence source digest does not match the signed source archive")
	}
	var resourceRaw []byte
	if identity.ResourceArtifacts {
		indexDigest, ok := manifest[ResourceIndexAsset]
		if !ok || !isHexSHA256(indexDigest) {
			return nil, "damaged", errors.New("the signed manifest has no selected resource artifact index")
		}
		resourceRaw, err = readPrivateEvidenceFile(dir, ResourceIndexAsset, 16<<20)
		if err != nil {
			return nil, "damaged", err
		}
		if hashBytes(resourceRaw) != indexDigest {
			return nil, "damaged", errors.New("the recorded resource artifact index does not match the signed manifest")
		}
		if _, err := parseResourceArtifacts(resourceRaw, manifest, identity.Target.OS, identity.Target.Arch); err != nil {
			return nil, "damaged", err
		}
	}
	return &fullSetupProof{Identity: identity, Manifest: manifest, Info: releaseInfo, ResourceIndexRaw: resourceRaw}, "", nil
}

func validateFullSetupEvidence(identity fullSetupEvidence) error {
	if identity.SchemaVersion != fullSetupEvidenceSchemaVersion {
		return fmt.Errorf("unsupported full setup evidence schema %d", identity.SchemaVersion)
	}
	if !isHexSHA256(identity.AccountBinding) || !isHexSHA256(identity.ManifestSHA256) ||
		!isHexSHA256(identity.SourceDigest) || !isHexSHA256(identity.SourceTreeDigest) {
		return errors.New("full setup installation evidence has an invalid digest")
	}
	if !semver.IsValid(identity.Version) || semver.Canonical(identity.Version) != identity.Version || identity.Dirty {
		return errors.New("full setup installation evidence has an invalid release version")
	}
	if !isHexRevision(identity.Revision) || (identity.Channel != ChannelRelease && identity.Channel != ChannelEdge) {
		return errors.New("full setup installation evidence has an invalid release identity")
	}
	profile, err := setupcontract.ResolveAccount(identity.Profile)
	if err != nil || profile.Name != identity.Profile {
		return errors.New("full setup installation evidence has no supported full profile")
	}
	if !publicbundle.Supported(identity.Target) {
		return errors.New("full setup installation evidence has an unsupported target")
	}
	if !strings.HasPrefix(identity.Publisher, "sha256:") || !isHexSHA256(strings.TrimPrefix(identity.Publisher, "sha256:")) {
		return errors.New("full setup installation evidence has an invalid publisher")
	}
	return nil
}

func readPrivateEvidenceFile(dir, name string, limit int64) ([]byte, error) {
	path := filepath.Join(dir, name)
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if err := config.VerifyPrivatePath(path, info, config.PrivatePathPolicy{}); err != nil {
		return nil, fmt.Errorf("check full setup evidence %s: %w", name, err)
	}
	raw, err := readRegular(path, limit)
	if err != nil {
		return nil, fmt.Errorf("read full setup evidence %s: %w", name, err)
	}
	return raw, nil
}

func fullSetupSourceTreeDigest(ctx context.Context, root string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if strings.TrimSpace(root) == "" || !filepath.IsAbs(root) || filepath.Clean(root) != root {
		return "", errors.New("source root is not a canonical absolute path")
	}
	if err := checkRuntimePath(root); err != nil {
		return "", err
	}
	info, err := os.Lstat(root)
	if err != nil {
		return "", err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("source root is not a plain directory")
	}
	hasher := sha256.New()
	writeField := func(value string) { _, _ = io.WriteString(hasher, value); _, _ = io.WriteString(hasher, "\x00") }
	scratch := make([]byte, 64<<10)
	err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		current, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if current.Mode().Type() != entry.Type() {
			return errors.New("source file type changed during verification")
		}
		relSlash := filepath.ToSlash(rel)
		switch {
		case current.Mode()&os.ModeSymlink != 0:
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			writeField("l")
			writeField(relSlash)
			writeField(target)
		case current.IsDir():
			writeField("d")
			writeField(relSlash)
		case current.Mode().IsRegular():
			digest, err := hashRegularFileStreaming(ctx, path, current, scratch)
			if err != nil {
				return fmt.Errorf("hash source file %s: %w", relSlash, err)
			}
			writeField("f")
			writeField(relSlash)
			writeField(fmt.Sprintf("%d", current.Size()))
			writeField(digest)
		default:
			writeField("o")
			writeField(relSlash)
			writeField(current.Mode().Type().String())
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}

func hashRegularFileStreaming(ctx context.Context, path string, before os.FileInfo, scratch []byte) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(before, opened) || !opened.Mode().IsRegular() || opened.Size() != before.Size() {
		return "", errors.New("file identity changed before verification")
	}
	hasher := sha256.New()
	buffer := scratch
	if buffer == nil {
		buffer = make([]byte, 64<<10)
	}
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		n, readErr := file.Read(buffer)
		if n > 0 {
			_, _ = hasher.Write(buffer[:n])
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return "", readErr
		}
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	after, err := file.Stat()
	if err != nil || !os.SameFile(before, after) || after.Size() != before.Size() {
		return "", errors.New("installed file changed during verification")
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}

func verifyFullSetupWithAnchor(ctx context.Context, home string, lookPath func(string) (string, error), anchor []byte, allowPending bool) (FullSetupReadiness, error) {
	return verifyFullSetupForTargetWithAnchor(ctx, home, lookPath, anchor, allowPending, currentTarget())
}

func verifyFullSetupForTargetWithAnchor(ctx context.Context, home string, lookPath func(string) (string, error), anchor []byte, allowPending bool, target publicbundle.Target) (FullSetupReadiness, error) {
	readiness, _, err := inspectFullSetup(ctx, home, lookPath, anchor, allowPending, target)
	return readiness, err
}

func inspectFullSetup(ctx context.Context, home string, lookPath func(string) (string, error), anchor []byte, allowPending bool, target publicbundle.Target) (FullSetupReadiness, fullSetupInspection, error) {
	var inspection fullSetupInspection
	if err := ctx.Err(); err != nil {
		return FullSetupReadiness{}, inspection, err
	}
	home = strings.TrimSpace(home)
	if home == "" {
		var err error
		home, err = os.UserHomeDir()
		if err != nil {
			return FullSetupReadiness{}, inspection, err
		}
	}
	readiness := FullSetupReadiness{
		SchemaVersion: FullSetupSchemaVersion, ReceiptPath: ReceiptPath(home),
		ApprovalBoundaries: fullSetupApprovalBoundaries(target),
	}
	if account, err := config.CurrentPrivatePrincipal(); err == nil {
		readiness.Account = account
	}
	readiness.Removal.Owner = "cliinstall ownership ledger and CLI uninstall"
	receipt, found, err := ReadReceipt(home)
	if err != nil {
		return FullSetupReadiness{}, inspection, err
	}
	if !found {
		pointerExists := false
		if _, err := os.Lstat(repocontract.SourceRootPointerPath(home)); err == nil {
			pointerExists = true
		}
		cliExists := false
		if cli, _, _ := publicbundle.Paths(target, false); cli != "" {
			if _, err := os.Lstat(filepath.Join(publicbundle.RuntimeBinDir(home), cli)); err == nil {
				cliExists = true
			}
		}
		cacheExists := false
		if entries, err := os.ReadDir(repocontract.SourceCacheRoot(home)); err == nil && len(entries) > 0 {
			cacheExists = true
		}
		evidenceExists := false
		if _, err := os.Lstat(fullSetupEvidenceDir(home)); err == nil {
			evidenceExists = true
		}
		switch {
		case pointerExists || cacheExists:
			readiness.State = "partial"
			readiness.Message = "Extracted sources exist without a full installation record; this is not a full host."
			readiness.Blockers = append(readiness.Blockers, FullSetupBlocker{Code: "extracted-sources-only", Owner: "releaseinstall", Detail: readiness.Message})
		case evidenceExists:
			readiness.State = "partial"
			readiness.Message = "Full setup installation evidence exists without a complete installation record; this is not a full host."
			readiness.Blockers = append(readiness.Blockers, FullSetupBlocker{Code: "incomplete-full-setup", Owner: "releaseinstall", Detail: readiness.Message})
		case cliExists:
			readiness.State = "partial"
			readiness.Message = "A CLI exists without a full installation record or source; this is not a full host."
			readiness.Blockers = append(readiness.Blockers, FullSetupBlocker{Code: "cli-only-installation", Owner: "releaseinstall", Detail: readiness.Message})
		default:
			readiness.State = "absent"
			readiness.Message = "No full local Vrooli installation is recorded on this account."
		}
		readiness.Removal.Detail = "No full setup ownership is recorded."
		return readiness, inspection, nil
	}
	readiness.Version, readiness.Revision, readiness.Channel = receipt.Version, receipt.Revision, receipt.Channel
	readiness.SourceDigest, readiness.Profile = receipt.SourceDigest, receipt.SetupProfile
	readiness.InstallDir, readiness.BinaryPath, readiness.SourceRoot = receipt.InstallDir, receipt.BinaryPath, receipt.SourceRoot
	profileOK := false
	var profile setupcontract.Profile
	if resolved, resolveErr := setupcontract.ResolveAccount(receipt.SetupProfile); resolveErr == nil {
		profile, profileOK = resolved, true
	}
	checks := make([]FullSetupCheck, 0, 20)
	addCheck := func(id, label string, ok bool, detail string) {
		checks = append(checks, FullSetupCheck{ID: id, Label: label, Required: true, OK: ok, Detail: detail})
	}
	addCheck("receipt", "Installation receipt", true, fmt.Sprintf("release %s, revision %s, profile %q", receipt.Version, receipt.Revision, receipt.SetupProfile))
	if receipt.Runtime != nil {
		readiness.State = "managed-minimal"
		readiness.Message = "This account has the signed minimal managed runtime; it is preserved and is not a full host."
		readiness.Blockers = append(readiness.Blockers, FullSetupBlocker{Code: "managed-runtime-preserved", Owner: "releaseinstall", Detail: readiness.Message})
		readiness.Checks = checks
		readiness.Removal.Detail = "The minimal managed runtime has its own removal owner and is kept separate from source installations."
		return readiness, inspection, nil
	}
	inspection.present = profileOK && !receipt.CLIOnly
	addCheck("full-profile", "Full profile recorded", profileOK, func() string {
		if profileOK {
			return "profile " + profile.Name
		}
		return "the receipt does not record a supported development or production profile"
	}())
	proof, category, proofErr := readFullSetupProof(home, anchor)
	if proofErr != nil {
		switch category {
		case "publisher":
			inspection.conflict = true
			addCheck("installation-evidence", "Signed installation evidence", false, proofErr.Error())
			addCheck("release-publisher", "Release publisher", false, proofErr.Error())
		case "identity":
			inspection.conflict = true
			addCheck("installation-evidence", "Signed installation evidence", false, proofErr.Error())
			addCheck("release-identity", "Signed release identity", false, proofErr.Error())
		default:
			addCheck("installation-evidence", "Signed installation evidence", false, "no offline signed installation evidence is recorded for this receipt (legacy or interrupted full setup): "+proofErr.Error())
		}
	} else {
		inspection.proof = proof
		addCheck("installation-evidence", "Signed installation evidence", true, "offline signed release manifest, descriptor and publisher verified")
		identity := proof.Identity
		if identity.Target != target {
			inspection.conflict = true
			addCheck("release-identity", "Signed release identity", false, fmt.Sprintf("installed release target %s/%s does not match this host %s/%s", identity.Target.OS, identity.Target.Arch, target.OS, target.Arch))
		} else if receipt.Version != identity.Version || receipt.Revision != identity.Revision || receipt.Channel != identity.Channel ||
			receipt.Dirty != identity.Dirty || receipt.BuiltAt != identity.BuiltAt || receipt.SourceDigest != identity.SourceDigest || receipt.SetupProfile != identity.Profile {
			inspection.conflict = true
			addCheck("release-identity", "Signed release identity", false, "the installation receipt does not match the signed release evidence")
		} else {
			addCheck("release-identity", "Signed release identity", true, fmt.Sprintf("release %s revision %s matches the receipt", identity.Version, identity.Revision))
		}
		addCheck("release-publisher", "Release publisher", true, identity.Publisher)
		if principal, principalErr := config.CurrentPrivatePrincipal(); principalErr != nil {
			addCheck("account-binding", "Account binding", false, fmt.Sprintf("could not resolve current account: %v", principalErr))
		} else if expected := fullSetupAccountBinding(home, principal, identity.Target, receipt.InstallDir, receipt.SourceRoot, receipt.SetupProfile); expected != identity.AccountBinding {
			inspection.conflict = true
			addCheck("account-binding", "Account binding", false, "the installation evidence belongs to a different account, location, target or profile")
		} else {
			addCheck("account-binding", "Account binding", true, "installation evidence is bound to this account, location and profile")
		}
	}
	if !allowPending {
		pending, pendingErr := readFullSetupPending(home)
		transition, transitionErr := readFullSetupTransitionMarker(home)
		switch {
		case pendingErr != nil:
			inspection.pending = true
			addCheck(fullSetupOperationCheckID, "Full setup operation state", false, fmt.Sprintf("the interrupted full setup record is unreadable: %v", pendingErr))
		case pending != nil:
			inspection.pending = true
			switch {
			case pending.Setup != nil && fullSetupPendingMatchesReceipt(pending, receipt):
				inspection.setupFailure = pending.Setup
				addCheck(fullSetupOperationCheckID, "Full setup operation state", false, fullSetupSetupFailureMessage(*pending.Setup))
			case pending.Setup != nil:
				addCheck(fullSetupOperationCheckID, "Full setup operation state", false, "the recorded setup failure does not match the installed receipt; preserve the files and review the installation")
			default:
				addCheck(fullSetupOperationCheckID, "Full setup operation state", false, "an interrupted full setup is pending; repeat the same reviewed plan to recover")
			}
		case transitionErr != nil:
			inspection.pending = true
			addCheck(fullSetupOperationCheckID, "Full setup operation state", false, fmt.Sprintf("the interrupted full setup transition record is unreadable: %v", transitionErr))
		case transition != nil:
			inspection.pending = true
			addCheck(fullSetupOperationCheckID, "Full setup operation state", false, "an interrupted full setup upgrade or rollback is pending; review rollback to the retained signed generation")
		default:
			addCheck(fullSetupOperationCheckID, "Full setup operation state", true, "no interrupted full setup is pending")
		}
	}
	cliName, bridgeName, agentName := publicbundle.Paths(target, false)
	watchdogName, loopName, loopManifestName := publicbundle.SupportPaths(target, false)
	if receipt.BinaryPath != "" && receipt.InstallDir != "" && receipt.BinaryPath != filepath.Join(receipt.InstallDir, cliName) {
		addCheck("cli-binary", "Vrooli CLI", false, "receipt binary path does not match the recorded install directory")
	} else {
		cliOK, cliDetail := verifyInstalledAsset(ctx, receipt.BinaryPath, publicbundle.CLIAssetName(target), proof)
		addCheck("cli-binary", "Vrooli CLI", cliOK && receipt.BinaryPath != "", cliDetail)
	}
	cliOK := len(checks) > 0 && checks[len(checks)-1].OK
	freshOK, freshDetail := verifyInstalledAsset(ctx, receipt.BinaryPath+publicbundle.SidecarSuffix, publicbundle.CLIAssetName(target)+publicbundle.SidecarSuffix, proof)
	addCheck("cli-freshness", "CLI freshness sidecar", cliOK && freshOK, freshDetail)
	sourceOK, sourceDetail := sourceTreeCheck(ctx, receipt.SourceRoot, proof)
	addCheck("source-tree", "Authenticated source tree", sourceOK, sourceDetail)
	pointerOK, pointerDetail := sourcePointerCheck(home, receipt.SourceRoot)
	addCheck("source-pointer", "Source root pointer", pointerOK, pointerDetail)
	digestOK, digestDetail := sourceDigestCheck(home, receipt, proof)
	addCheck("source-digest", "Source digest binding", sourceOK && digestOK, digestDetail)
	installDir := receipt.InstallDir
	bridgeOK, bridgeDetail := verifyInstalledAsset(ctx, filepath.Join(installDir, bridgeName), publicbundle.BridgeCLIAssetName(target), proof)
	addCheck("bridge-cli", "Bridge CLI", bridgeOK, bridgeDetail)
	agentOK, agentDetail := verifyInstalledAsset(ctx, filepath.Join(installDir, agentName), publicbundle.AgentAssetName(target), proof)
	addCheck("agent-binary", "Bridge agent", agentOK, agentDetail)
	sidecarsOK := true
	var sidecarDetail []string
	for _, spec := range []struct{ name, asset string }{
		{bridgeName, publicbundle.BridgeCLIAssetName(target)},
		{agentName, publicbundle.AgentAssetName(target)},
	} {
		ok, detail := verifyInstalledAsset(ctx, filepath.Join(installDir, spec.name+publicbundle.SidecarSuffix), spec.asset+publicbundle.SidecarSuffix, proof)
		if !ok {
			sidecarsOK = false
			sidecarDetail = append(sidecarDetail, detail)
		}
	}
	addCheck("bridge-sidecars", "Bridge freshness sidecars", sidecarsOK, strings.Join(sidecarDetail, "; "))
	if proof != nil {
		published, companionErr := companionPublished(proof.Manifest, target)
		if companionErr != nil {
			addCheck("companion-binary", "Desktop companion", false, companionErr.Error())
		} else if published {
			companionAsset := publicbundle.CompanionAssetName(target)
			companionOK, companionDetail := verifyInstalledAsset(ctx, filepath.Join(installDir, publicbundle.WindowsCompanion), companionAsset, proof)
			addCheck("companion-binary", "Desktop companion", companionOK, companionDetail)
			sidecarOK, sidecarDetail := verifyInstalledAsset(ctx, filepath.Join(installDir, publicbundle.WindowsCompanion+publicbundle.SidecarSuffix), companionAsset+publicbundle.SidecarSuffix, proof)
			addCheck("companion-sidecar", "Desktop companion freshness sidecar", companionOK && sidecarOK, sidecarDetail)
		}
	}
	supportOK := true
	var supportDetail []string
	for _, spec := range []struct{ name, asset string }{
		{watchdogName, publicbundle.WatchdogAssetName(target)},
		{loopName, publicbundle.AutohealLoopAssetName(target)},
		{loopManifestName, publicbundle.AutohealLoopManifestAssetName(target)},
	} {
		ok, detail := verifyInstalledAsset(ctx, filepath.Join(installDir, spec.name), spec.asset, proof)
		if !ok {
			supportOK = false
			supportDetail = append(supportDetail, detail)
		}
	}
	addCheck("support-artifacts", "Support artifacts", supportOK, strings.Join(supportDetail, "; "))
	resourcesOK, resourcesDetail := resourceArtifactsCheck(ctx, home, target, proof)
	addCheck("resource-artifacts", "Managed-service artifacts", resourcesOK, resourcesDetail)
	if err := ctx.Err(); err != nil {
		readiness.Checks = checks
		return readiness, inspection, err
	}
	ownershipOK, missingOwnership, ownershipDetail := ownershipCheck(home, receipt, target, proof)
	addCheck("ownership-ledger", "Removal ownership record", ownershipOK, ownershipDetail)
	readiness.Checks = checks
	readiness.Removal.Compatible = ownershipOK
	readiness.Removal.MissingOwnership = missingOwnership
	if ownershipOK {
		readiness.Removal.Detail = "All installed paths are recorded in the existing ownership ledger for separate CLI uninstall review; app data is retained and minimal runtime removal stays separate."
	} else {
		readiness.Removal.Detail = "Some installed paths are missing from the ownership ledger; removal through the existing owner would be incomplete."
	}
	if profileOK {
		readiness.Dependencies = fullSetupDependencies(profile, lookPath, nil)
		for _, dep := range readiness.Dependencies {
			if !dep.Present {
				readiness.MissingDependencies = append(readiness.MissingDependencies, dep.Name)
			}
		}
	}
	if receipt.CLIOnly {
		readiness.State = "partial"
		readiness.Message = "Only a CLI installation is recorded; this is not a full host."
		readiness.Blockers = append(readiness.Blockers, FullSetupBlocker{Code: "cli-only-installation", Owner: "releaseinstall", Detail: readiness.Message})
		return readiness, inspection, nil
	}
	if !profileOK {
		readiness.State = "partial"
		readiness.Message = "The recorded installation does not have a supported full profile; this is not a full host."
		readiness.Blockers = append(readiness.Blockers, FullSetupBlocker{Code: "full-profile-required", Owner: "releaseinstall", Detail: readiness.Message})
		return readiness, inspection, nil
	}
	if inspection.conflict {
		readiness.State = "conflict"
		readiness.Message = "The recorded full installation conflicts with its signed installation evidence or current account; preserve the files and review the installation."
		for _, check := range checks {
			if check.Required && !check.OK {
				readiness.Blockers = append(readiness.Blockers, FullSetupBlocker{Code: "check-failed:" + check.ID, Owner: "releaseinstall", Recoverable: false, Detail: check.Detail})
			}
		}
		return readiness, inspection, nil
	}
	intact := fullSetupInstallIntact(readiness)
	if !intact {
		readiness.State = "damaged"
		readiness.Message = "The recorded full installation is missing or damaged files; review the same setup to repair it."
		for _, check := range checks {
			if check.Required && !check.OK {
				readiness.Blockers = append(readiness.Blockers, FullSetupBlocker{Code: "check-failed:" + check.ID, Owner: "releaseinstall", Recoverable: true, Detail: check.Detail})
			}
		}
		return readiness, inspection, nil
	}
	if inspection.setupFailure != nil {
		readiness.State = "setup-failed"
		readiness.Message = fullSetupSetupFailureMessage(*inspection.setupFailure)
		readiness.Blockers = append(readiness.Blockers, FullSetupBlocker{
			Code: "setup-failed", Owner: "releaseinstall", Recoverable: true, Detail: readiness.Message,
		})
		for _, check := range checks {
			if check.Required && !check.OK {
				readiness.Blockers = append(readiness.Blockers, FullSetupBlocker{Code: "check-failed:" + check.ID, Owner: "releaseinstall", Recoverable: true, Detail: check.Detail})
			}
		}
		return readiness, inspection, nil
	}
	if inspection.pending {
		readiness.State = "damaged"
		readiness.Message = "A full setup operation is pending or its state record is unreadable; repeat the same reviewed plan to recover."
		for _, check := range checks {
			if check.Required && !check.OK {
				readiness.Blockers = append(readiness.Blockers, FullSetupBlocker{Code: "check-failed:" + check.ID, Owner: "releaseinstall", Recoverable: true, Detail: check.Detail})
			}
		}
		return readiness, inspection, nil
	}
	if proof == nil || !proof.Identity.SetupCompleted {
		readiness.State = "installed"
		readiness.Message = "The full local files are intact, but the reviewed setup has not completed for this installation. Review and run the same full setup with setup enabled to complete this host."
		readiness.Blockers = append(readiness.Blockers, FullSetupBlocker{Code: "setup-not-completed", Owner: "releaseinstall", Recoverable: true, Detail: readiness.Message})
		for _, dep := range readiness.Dependencies {
			if !dep.Present {
				readiness.Blockers = append(readiness.Blockers, FullSetupBlocker{Code: "missing-dependency:" + dep.Name, Owner: "full-setup-profile", Recoverable: true, Detail: dep.Detail})
			}
		}
		return readiness, inspection, nil
	}
	if len(readiness.MissingDependencies) > 0 {
		readiness.State = "installed"
		readiness.Message = "The full local files are intact, but required tools are missing: " + strings.Join(readiness.MissingDependencies, ", ") + "."
		for _, dep := range readiness.Dependencies {
			if !dep.Present {
				readiness.Blockers = append(readiness.Blockers, FullSetupBlocker{Code: "missing-dependency:" + dep.Name, Owner: "full-setup-profile", Recoverable: true, Detail: dep.Detail})
			}
		}
		return readiness, inspection, nil
	}
	readiness.State = "ready"
	readiness.FullHost = true
	readiness.Ready = true
	readiness.Message = "The local Vrooli source and required tools are ready for this account. Services and apps are configured separately."
	return readiness, inspection, nil
}

func verifyInstalledAsset(ctx context.Context, path, asset string, proof *fullSetupProof) (bool, string) {
	if err := ctx.Err(); err != nil {
		return false, fmt.Sprintf("verification stopped: %v", err)
	}
	if strings.TrimSpace(path) == "" {
		return false, "path is not recorded"
	}
	if proof == nil {
		return regularNonEmptyFile(path)
	}
	expected, ok := proof.Manifest[asset]
	if !ok || !isHexSHA256(expected) {
		return false, fmt.Sprintf("signed release manifest has no digest for %s", asset)
	}
	if err := checkRuntimePath(filepath.Dir(path)); err != nil {
		return false, fmt.Sprintf("installed path is redirected: %s", path)
	}
	info, err := os.Lstat(path)
	if err != nil {
		return false, fmt.Sprintf("missing or inaccessible file %s: %v", path, err)
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() <= 0 {
		return false, fmt.Sprintf("not a non-empty regular file: %s", path)
	}
	actual, err := hashRegularFileStreaming(ctx, path, info, nil)
	if err != nil {
		return false, fmt.Sprintf("could not verify %s: %v", path, err)
	}
	if actual != strings.ToLower(expected) {
		return false, fmt.Sprintf("installed file does not match the signed release: %s", path)
	}
	return true, path
}

func regularNonEmptyFile(path string) (bool, string) {
	if strings.TrimSpace(path) == "" {
		return false, "path is not recorded"
	}
	info, err := os.Lstat(path)
	if err != nil {
		return false, fmt.Sprintf("missing or inaccessible file %s: %v", path, err)
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() <= 0 {
		return false, fmt.Sprintf("not a non-empty regular file: %s", path)
	}
	return true, path
}

func sourceTreeCheck(ctx context.Context, root string, proof *fullSetupProof) (bool, string) {
	if strings.TrimSpace(root) == "" {
		return false, "no source root is recorded"
	}
	if !filepath.IsAbs(root) || filepath.Clean(root) != root {
		return false, "source root is not a local absolute path"
	}
	if err := checkRuntimePath(root); err != nil {
		return false, "source root is redirected or unsupported"
	}
	info, err := os.Lstat(root)
	if err != nil {
		return false, fmt.Sprintf("source root is missing: %v", err)
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return false, "source root is not a plain directory"
	}
	moduleInfo, err := os.Lstat(filepath.Join(root, "go.mod"))
	if err != nil || !moduleInfo.Mode().IsRegular() || moduleInfo.Mode()&os.ModeSymlink != 0 {
		return false, "source root has no plain module root"
	}
	if proof == nil {
		return false, "source tree bytes cannot be verified without signed installation evidence"
	}
	digest, err := fullSetupSourceTreeDigest(ctx, root)
	if err != nil {
		return false, fmt.Sprintf("could not verify source tree bytes: %v", err)
	}
	if digest != proof.Identity.SourceTreeDigest {
		return false, "source tree bytes do not match the recorded signed installation"
	}
	return true, root
}

func sourcePointerCheck(home, sourceRoot string) (bool, string) {
	path := repocontract.SourceRootPointerPath(home)
	info, err := os.Lstat(path)
	if err != nil {
		return false, fmt.Sprintf("source root pointer is missing: %v", err)
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return false, fmt.Sprintf("source root pointer is not a regular file: %s", path)
	}
	raw, err := readRegular(path, 1<<20)
	if err != nil {
		return false, fmt.Sprintf("source root pointer is unreadable: %v", err)
	}
	if strings.TrimSpace(string(raw)) != sourceRoot {
		return false, "source root pointer does not name the recorded source tree"
	}
	return true, path
}

func sourceDigestCheck(home string, receipt Receipt, proof *fullSetupProof) (bool, string) {
	if !isHexSHA256(receipt.SourceDigest) {
		return false, "receipt has no valid source digest"
	}
	if proof == nil {
		return false, "signed installation evidence is unavailable for the source digest"
	}
	if !strings.EqualFold(receipt.SourceDigest, proof.Identity.SourceDigest) || !strings.EqualFold(receipt.SourceDigest, proof.Manifest[SourceAsset]) {
		return false, "receipt source digest does not match the signed source archive"
	}
	derived := repocontract.SourceDigestFromRoot(home, receipt.SourceRoot)
	if derived != "" && !strings.EqualFold(derived, receipt.SourceDigest) {
		return false, "source tree location does not match the recorded release source digest"
	}
	if derived == "" {
		return true, "custom source location is bound by the signed installation evidence, receipt and pointer"
	}
	return true, "source tree is bound to the recorded release source digest"
}

func resourceArtifactsCheck(ctx context.Context, home string, target publicbundle.Target, proof *fullSetupProof) (bool, string) {
	if proof == nil {
		return false, "resource artifacts cannot be verified without signed installation evidence"
	}
	if !proof.Identity.ResourceArtifacts {
		return true, "resource artifacts were not selected for this installation"
	}
	artifacts, err := parseResourceArtifacts(proof.ResourceIndexRaw, proof.Manifest, target.OS, target.Arch)
	if err != nil {
		return false, err.Error()
	}
	var failures []string
	root := nodestate.RuntimeArtifactsDir(home)
	for _, artifact := range artifacts {
		destination := filepath.Join(root, artifact.Name, artifact.Version, artifact.Asset)
		ok, detail := verifyInstalledAsset(ctx, destination, artifact.Asset, proof)
		if !ok {
			failures = append(failures, detail)
		}
	}
	if len(failures) > 0 {
		return false, strings.Join(failures, "; ")
	}
	return true, "resource artifacts match the signed release"
}

func ownershipCheck(home string, receipt Receipt, target publicbundle.Target, proof *fullSetupProof) (bool, []string, string) {
	record, err := cliinstall.LoadInstallRecord(home)
	if err != nil {
		return false, []string{"install record unavailable"}, fmt.Sprintf("could not read ownership ledger: %v", err)
	}
	owned := make(map[string]bool, len(record.Entries))
	for _, entry := range record.Entries {
		owned[filepath.Clean(entry.Path)] = true
	}
	_, bridgeName, agentName := publicbundle.Paths(target, false)
	watchdogName, loopName, loopManifestName := publicbundle.SupportPaths(target, false)
	required := []string{
		ReceiptPath(home),
		repocontract.SourceRootPointerPath(home),
		fullSetupEvidenceDir(home),
		filepath.Join(receipt.InstallDir, bridgeName), filepath.Join(receipt.InstallDir, bridgeName+publicbundle.SidecarSuffix),
		filepath.Join(receipt.InstallDir, agentName), filepath.Join(receipt.InstallDir, agentName+publicbundle.SidecarSuffix),
		filepath.Join(receipt.InstallDir, watchdogName), filepath.Join(receipt.InstallDir, loopName),
		filepath.Join(receipt.InstallDir, loopManifestName),
	}
	if strings.TrimSpace(receipt.BinaryPath) != "" {
		required = append(required, receipt.BinaryPath, receipt.BinaryPath+publicbundle.SidecarSuffix)
	}
	if proof != nil {
		published, err := companionPublished(proof.Manifest, target)
		if err == nil && published {
			required = append(required,
				filepath.Join(receipt.InstallDir, publicbundle.WindowsCompanion),
				filepath.Join(receipt.InstallDir, publicbundle.WindowsCompanion+publicbundle.SidecarSuffix),
			)
		}
	}
	var missing []string
	for _, path := range required {
		if strings.TrimSpace(path) == "" {
			continue
		}
		if !owned[filepath.Clean(path)] {
			missing = append(missing, path)
		}
	}
	if strings.TrimSpace(receipt.SourceRoot) != "" {
		sourceOwned := owned[filepath.Clean(receipt.SourceRoot)] || owned[filepath.Clean(filepath.Dir(receipt.SourceRoot))]
		if !sourceOwned {
			missing = append(missing, receipt.SourceRoot)
		}
	}
	if len(missing) > 0 {
		return false, missing, fmt.Sprintf("%d installed paths are not recorded for removal", len(missing))
	}
	return true, nil, "all installed paths are recorded"
}
