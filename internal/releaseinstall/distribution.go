package releaseinstall

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vrooli/binaryfetch"
	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
)

// DistributionTrustMode selects whether a staged release directory must carry
// a production signature or is an explicitly non-promotable local dry-run.
type DistributionTrustMode string

const (
	DistributionTrustProduction       DistributionTrustMode = "production"
	DistributionTrustDevelopmentLocal DistributionTrustMode = "development-local"
)

func (m DistributionTrustMode) Validate() error {
	if m != DistributionTrustProduction && m != DistributionTrustDevelopmentLocal {
		return errors.New("distribution trust mode must be production or development-local")
	}
	return nil
}

// DistributionExpectation binds a staged release directory to the identity the
// caller intends to publish. It is checked against the signed release-info.json.
type DistributionExpectation struct {
	Version  string
	Channel  string
	Revision string
}

// VerifiedDistribution is the authenticated identity and checksum inventory of
// one complete staged CLI/node release directory.
type VerifiedDistribution struct {
	Info           ReleaseInfo
	Manifest       Manifest
	ManifestSHA256 string
}

const (
	distributionReleaseManifestAsset   = "release-manifest.json"
	distributionArtifactMetadataAsset  = "release-artifact-metadata-v1.json"
	distributionDeferredTargetsAsset   = "deferred-resource-targets-v1.json"
	distributionToolIndexAsset         = "tool-artifacts-v1.txt"
	distributionDocParseAsset          = "doc-parse.wasm"
	distributionDocParseChecksumAsset  = distributionDocParseAsset + ".sha256"
	distributionResourceControllerRole = "resource-controller"
	distributionManagedServiceRole     = "managed-service"
	distributionResourceDataRole       = "resource-data"
	distributionDefaultProvenance      = "verified-by-vrooli-stager"
)

// VerifyReleaseDistribution validates the exact on-disk release distribution
// before publication. It refuses missing, partial, extra or unsigned assets and
// verifies the signed checksum manifest, trust anchor, release provenance, node
// bundle matrix, runtime metadata, source archive and resource sidecar pairing.
// development-local verifies the same inventory and identity without requiring
// the production signature or a clean working tree; its result is never
// promotable.
func VerifyReleaseDistribution(stageDir, publicKeyPath string, expected DistributionExpectation, mode DistributionTrustMode) (VerifiedDistribution, error) {
	var verified VerifiedDistribution
	if err := mode.Validate(); err != nil {
		return verified, err
	}
	stageDir = strings.TrimSpace(stageDir)
	if stageDir == "" {
		return verified, errors.New("release distribution directory is required")
	}
	info, err := os.Stat(stageDir)
	if err != nil {
		return verified, fmt.Errorf("inspect release distribution directory: %w", err)
	}
	if !info.IsDir() {
		return verified, errors.New("release distribution path is not a directory")
	}
	if strings.TrimSpace(publicKeyPath) == "" {
		return verified, errors.New("release public key anchor is required")
	}
	expected.Version = strings.TrimSpace(expected.Version)
	expected.Channel = strings.TrimSpace(expected.Channel)
	expected.Revision = strings.TrimSpace(expected.Revision)
	if expected.Version == "" || expected.Revision == "" {
		return verified, errors.New("expected release version and revision are required")
	}
	if expected.Channel != ChannelRelease && expected.Channel != ChannelEdge {
		return verified, fmt.Errorf("expected release channel must be %s or %s", ChannelRelease, ChannelEdge)
	}
	if !isHexRevision(expected.Revision) {
		return verified, fmt.Errorf("expected release revision is not a git revision: %q", expected.Revision)
	}

	manifestRaw, err := readRegular(filepath.Join(stageDir, ManifestAsset), manifestLimit)
	if err != nil {
		return verified, fmt.Errorf("read release distribution checksum manifest: %w", err)
	}
	manifest, err := parseManifest(manifestRaw)
	if err != nil {
		return verified, err
	}
	for _, reserved := range []string{ManifestAsset, SignatureAsset} {
		if _, ok := manifest[reserved]; ok {
			return verified, fmt.Errorf("release checksum manifest must not list %s", reserved)
		}
	}

	entries, err := os.ReadDir(stageDir)
	if err != nil {
		return verified, fmt.Errorf("list release distribution directory: %w", err)
	}
	onDisk := make(map[string]bool, len(entries))
	assetDirs := make(map[string]bool)
	for _, entry := range entries {
		name := entry.Name()
		onDisk[name] = true
		if name == ManifestAsset || name == SignatureAsset {
			continue
		}
		entryInfo, statErr := entry.Info()
		if statErr != nil {
			return verified, fmt.Errorf("inspect release distribution asset %s: %w", name, statErr)
		}
		if entryInfo.Mode()&os.ModeSymlink != 0 || (!entryInfo.Mode().IsRegular() && !entryInfo.IsDir()) {
			return verified, fmt.Errorf("release distribution asset %s must be a regular file", name)
		}
		if entryInfo.IsDir() {
			assetDirs[name] = true
		} else if entryInfo.Size() <= 0 {
			return verified, fmt.Errorf("release distribution asset %s is empty", name)
		}
		if _, ok := manifest[name]; !ok {
			return verified, fmt.Errorf("release distribution contains an unsigned asset %s", name)
		}
	}
	for name := range manifest {
		if !onDisk[name] {
			return verified, fmt.Errorf("release checksum manifest lists a missing asset %s", name)
		}
		if assetDirs[name] {
			actual, digestErr := binaryfetch.TreeDigest(filepath.Join(stageDir, name))
			if digestErr != nil {
				return verified, fmt.Errorf("checksum %s: %w", name, digestErr)
			}
			if actual != manifest[name] {
				return verified, fmt.Errorf("checksum mismatch for %s\nexpected: %s\nactual:   %s", name, manifest[name], actual)
			}
		} else if err := manifest.VerifyFile(name, filepath.Join(stageDir, name)); err != nil {
			return verified, err
		}
	}

	anchorRaw, err := readRegular(publicKeyPath, signatureLimit)
	if err != nil {
		return verified, fmt.Errorf("read release trust anchor: %w", err)
	}
	if _, ok := manifest[PublicKeyAsset]; !ok {
		return verified, fmt.Errorf("release distribution is missing required asset %s", PublicKeyAsset)
	}
	packagedKeyRaw, err := readRegular(filepath.Join(stageDir, PublicKeyAsset), signatureLimit)
	if err != nil {
		return verified, fmt.Errorf("read packaged release public key: %w", err)
	}
	if !bytes.Equal(bytes.TrimSpace(anchorRaw), bytes.TrimSpace(packagedKeyRaw)) {
		return verified, errors.New("release distribution public key does not match the compiled release trust anchor")
	}

	signaturePath := filepath.Join(stageDir, SignatureAsset)
	if mode == DistributionTrustProduction {
		if !onDisk[SignatureAsset] {
			return verified, errors.New("production release distribution is missing SHA256SUMS.sig")
		}
		signatureRaw, err := readRegular(signaturePath, signatureLimit)
		if err != nil {
			return verified, fmt.Errorf("read release distribution signature: %w", err)
		}
		if err := verifySignature(manifestRaw, signatureRaw, anchorRaw); err != nil {
			return verified, fmt.Errorf("release distribution signature: %w", err)
		}
	} else if onDisk[SignatureAsset] {
		signatureRaw, err := readRegular(signaturePath, signatureLimit)
		if err != nil {
			return verified, fmt.Errorf("read release distribution signature: %w", err)
		}
		if err := verifySignature(manifestRaw, signatureRaw, anchorRaw); err != nil {
			return verified, fmt.Errorf("release distribution signature: %w", err)
		}
	}

	for _, name := range []string{
		InfoAsset, SourceAsset, PublicKeyAsset,
		"install.sh", "install.ps1",
		"vrooli-install-lib.sh", "vrooli-install-lib.ps1",
		"bridge-node.sh", "bridge-node.ps1",
		ResourceIndexAsset, distributionDeferredTargetsAsset,
		distributionReleaseManifestAsset,
	} {
		if _, ok := manifest[name]; !ok {
			return verified, fmt.Errorf("release distribution is missing required asset %s", name)
		}
	}

	for _, target := range publicbundle.Targets() {
		fingerprint := ""
		for _, file := range publicbundle.RuntimeFiles(target) {
			if _, ok := manifest[file.Asset]; !ok {
				return verified, fmt.Errorf("release distribution is missing required node bundle asset %s", file.Asset)
			}
			if strings.HasSuffix(file.Asset, publicbundle.SidecarSuffix) {
				digest := manifest[file.Asset]
				if fingerprint == "" {
					fingerprint = digest
				} else if digest != fingerprint {
					return verified, fmt.Errorf("release distribution node bundle sidecars for %s/%s have different build fingerprints", target.OS, target.Arch)
				}
			}
		}
		if err := verifyNodeBundleHelpers(stageDir, manifest, target); err != nil {
			return verified, err
		}
		if !publicbundle.RuntimeTarget(target) {
			continue
		}
		runtimeAsset := publicbundle.RuntimeAssetName(target)
		if _, ok := manifest[runtimeAsset]; !ok {
			return verified, fmt.Errorf("release distribution is missing required runtime metadata %s", runtimeAsset)
		}
		runtimeRaw, err := readRegular(filepath.Join(stageDir, runtimeAsset), publicbundle.MaxRuntimeInfoBytes)
		if err != nil {
			return verified, fmt.Errorf("read runtime metadata %s: %w", runtimeAsset, err)
		}
		metadata, err := publicbundle.ReadRuntimeInfo(runtimeRaw, target, expected.Version, manifest)
		if err != nil {
			return verified, fmt.Errorf("runtime metadata %s: %w", runtimeAsset, err)
		}
		if metadata.SchemaVersion != publicbundle.RuntimeSchema {
			return verified, fmt.Errorf("runtime metadata %s does not publish the current schema", runtimeAsset)
		}
	}

	resourceAssets, treeAssets, err := validateDistributionResources(stageDir, manifest)
	if err != nil {
		return verified, err
	}
	for name := range assetDirs {
		if !treeAssets[name] {
			return verified, fmt.Errorf("release distribution asset %s must be a regular file", name)
		}
	}

	for name := range manifest {
		if !allowedDistributionAsset(name, mode, resourceAssets) {
			return verified, fmt.Errorf("release distribution contains unexpected asset %s", name)
		}
	}

	infoRaw, err := readRegular(filepath.Join(stageDir, InfoAsset), provenanceLimit)
	if err != nil {
		return verified, fmt.Errorf("read release provenance: %w", err)
	}
	releaseInfo, err := loadReleaseInfo(infoRaw)
	if err != nil {
		return verified, err
	}
	expectedTargets := make([]string, 0, len(publicbundle.Targets()))
	for _, target := range publicbundle.Targets() {
		expectedTargets = append(expectedTargets, target.OS+"/"+target.Arch)
	}
	if !slices.Equal(releaseInfo.Targets, expectedTargets) {
		return verified, fmt.Errorf("release provenance target matrix %v does not match supported matrix %v", releaseInfo.Targets, expectedTargets)
	}
	for _, target := range publicbundle.Targets() {
		if err := validateReleaseInfo(releaseInfo, manifest, target); err != nil {
			return verified, fmt.Errorf("release provenance: %w", err)
		}
	}
	if releaseInfo.Version != expected.Version {
		return verified, fmt.Errorf("release provenance version %q does not match expected %q", releaseInfo.Version, expected.Version)
	}
	if releaseInfo.Channel != expected.Channel {
		return verified, fmt.Errorf("release provenance channel %q does not match expected %q", releaseInfo.Channel, expected.Channel)
	}
	if releaseInfo.Revision != expected.Revision {
		return verified, fmt.Errorf("release provenance revision %q does not match expected %q", releaseInfo.Revision, expected.Revision)
	}
	if mode == DistributionTrustProduction && releaseInfo.Dirty {
		return verified, errors.New("production release provenance records a dirty working tree")
	}
	if err := verifyReleaseSourceArchive(filepath.Join(stageDir, SourceAsset)); err != nil {
		return verified, err
	}

	return VerifiedDistribution{Info: releaseInfo, Manifest: manifest, ManifestSHA256: hashBytes(manifestRaw)}, nil
}

type distributionTarget struct {
	fileOS   string
	arch     string
	platform resourcedeployment.Platform
}

func parseDistributionTarget(name string) (distributionTarget, bool) {
	stem := name
	extension := ""
	if strings.HasSuffix(stem, ".exe") {
		extension = ".exe"
		stem = strings.TrimSuffix(stem, ".exe")
	}
	parts := strings.Split(stem, "_")
	if len(parts) < 3 {
		return distributionTarget{}, false
	}
	fileOS, arch := parts[len(parts)-2], parts[len(parts)-1]
	switch fileOS {
	case "linux", "darwin":
		if extension != "" {
			return distributionTarget{}, false
		}
	case "windows":
		if extension != ".exe" {
			return distributionTarget{}, false
		}
	default:
		return distributionTarget{}, false
	}
	if arch != "amd64" && arch != "arm64" {
		return distributionTarget{}, false
	}
	platform, err := resourcedeployment.ParsePlatform(fileOS + "-" + arch)
	if err != nil {
		return distributionTarget{}, false
	}
	return distributionTarget{fileOS: fileOS, arch: arch, platform: platform}, true
}

func verifyNodeBundleHelpers(stageDir string, manifest Manifest, target publicbundle.Target) error {
	fingerprint := ""
	for _, file := range publicbundle.RuntimeFiles(target) {
		if !strings.HasSuffix(file.Asset, publicbundle.SidecarSuffix) {
			continue
		}
		raw, err := readRegular(filepath.Join(stageDir, file.Asset), 1<<20)
		if err != nil {
			return fmt.Errorf("read node bundle sidecar %s: %w", file.Asset, err)
		}
		value := strings.TrimSpace(string(raw))
		if !isHexSHA256(value) {
			return fmt.Errorf("release distribution node bundle sidecar %s is not a build fingerprint", file.Asset)
		}
		if fingerprint == "" {
			fingerprint = value
		} else if value != fingerprint {
			return fmt.Errorf("release distribution node bundle sidecars for %s/%s have different build fingerprints", target.OS, target.Arch)
		}
	}
	loopManifest := publicbundle.AutohealLoopManifestAssetName(target)
	if _, ok := manifest[loopManifest]; !ok {
		return fmt.Errorf("release distribution is missing required node bundle asset %s", loopManifest)
	}
	raw, err := readRegular(filepath.Join(stageDir, loopManifest), 1<<20)
	if err != nil {
		return fmt.Errorf("read node bundle freshness manifest %s: %w", loopManifest, err)
	}
	var freshness struct {
		Version   int             `json:"version"`
		CheckType string          `json:"check_type"`
		Digest    string          `json:"digest"`
		Files     json.RawMessage `json:"files"`
	}
	if err := json.Unmarshal(raw, &freshness); err != nil || freshness.Version != 1 ||
		strings.TrimSpace(freshness.CheckType) == "" || !isHexSHA256(freshness.Digest) ||
		len(bytes.TrimSpace(freshness.Files)) == 0 || bytes.TrimSpace(freshness.Files)[0] != '[' {
		return fmt.Errorf("release distribution node bundle freshness manifest %s is malformed", loopManifest)
	}
	return nil
}

type distributionResourceDefinition struct {
	Name   string `json:"name"`
	Driver string `json:"driver"`
	CLI    struct {
		Adapter struct {
			ModuleDir string `json:"module_dir"`
		} `json:"adapter"`
		Distribution struct {
			Kind         string `json:"kind"`
			ArtifactName string `json:"artifact_name"`
		} `json:"distribution"`
	} `json:"cli"`
	Deployment     resourcedeployment.Deployment `json:"deployment"`
	ManagedService *distributionManagedService   `json:"managed_service"`
}

type distributionManagedService struct {
	ArtifactRole    string `json:"artifact_role"`
	ProvenanceClass string `json:"provenance_class"`
	Artifact        struct {
		Version        string `json:"version"`
		BundleArtifact string `json:"bundle_artifact"`
	} `json:"artifact"`
}

type distributionArtifactMetadata struct {
	Role       string `json:"role"`
	Provenance string `json:"provenance"`
}

type distributionBuildMetadata struct {
	SchemaVersion string `json:"schema_version"`
	Resource      string `json:"resource"`
	Artifact      string `json:"artifact"`
	OS            string `json:"os"`
	Arch          string `json:"arch"`
}

type distributionResourceIndexRow struct {
	Resource string
	Version  string
	OS       string
	Arch     string
	Asset    string
}

type distributionDeferredTarget struct {
	Resource     string            `json:"resource"`
	OS           string            `json:"os"`
	Architecture string            `json:"architecture"`
	TargetIndex  int               `json:"target_index"`
	When         map[string]string `json:"when"`
	AbsentFacts  []string          `json:"absent_facts"`
}

type distributionControllerAsset struct {
	base       string
	target     distributionTarget
	definition distributionResourceDefinition
}

func distributionResourceTargets(definition distributionResourceDefinition) ([]distributionTarget, error) {
	if definition.CLI.Distribution.Kind != "prebuilt_artifact" ||
		strings.TrimSpace(definition.CLI.Distribution.ArtifactName) == "" ||
		strings.TrimSpace(definition.CLI.Adapter.ModuleDir) == "" {
		return nil, errors.New("bundled resource artifacts require prebuilt distribution and Go module adapter")
	}
	var targets []distributionTarget
	for _, platformName := range []string{"linux", "macos", "windows"} {
		declared, ok := definition.Deployment.Target("desktop", platformName, "")
		if !ok || declared.Support == resourcedeployment.TargetUnsupported || !strings.HasPrefix(declared.Mode, "bundled-") {
			continue
		}
		for _, arch := range declared.Architectures {
			platform, err := resourcedeployment.ParsePlatform(platformName + "-" + arch)
			if err != nil {
				return nil, err
			}
			artifact, err := resourcedeployment.ArtifactName(definition.CLI.Distribution.ArtifactName, platform.OS, platform.Arch)
			if err != nil {
				return nil, err
			}
			target, ok := parseDistributionTarget(artifact)
			if !ok || target.platform != platform {
				return nil, fmt.Errorf("declared resource artifact %q does not identify its target", artifact)
			}
			targets = append(targets, target)
		}
	}
	return targets, nil
}

func validateDistributionResources(stageDir string, signed Manifest) (map[string]bool, map[string]bool, error) {
	resourceAssets := map[string]bool{}
	treeAssets := map[string]bool{}

	releaseRaw, err := readRegular(filepath.Join(stageDir, distributionReleaseManifestAsset), manifestLimit)
	if err != nil {
		return nil, nil, fmt.Errorf("read release artifact manifest: %w", err)
	}
	var releaseManifest resourcedeployment.ReleaseManifest
	if err := json.Unmarshal(releaseRaw, &releaseManifest); err != nil {
		return nil, nil, fmt.Errorf("parse release artifact manifest: %w", err)
	}
	if _, err := releaseManifest.CanonicalBytes(); err != nil {
		return nil, nil, fmt.Errorf("release artifact manifest: %w", err)
	}
	releaseArtifacts := make(map[string]resourcedeployment.ReleaseArtifact, len(releaseManifest.Artifacts))
	for _, artifact := range releaseManifest.Artifacts {
		digest, ok := signed[artifact.Name]
		if !ok {
			return nil, nil, fmt.Errorf("release artifact manifest lists unsigned asset %s", artifact.Name)
		}
		if !strings.EqualFold(digest, artifact.SHA256) {
			return nil, nil, fmt.Errorf("release artifact manifest checksum mismatch for %s", artifact.Name)
		}
		releaseArtifacts[artifact.Name] = artifact
	}

	metadata, err := readDistributionArtifactMetadata(stageDir, signed)
	if err != nil {
		return nil, nil, err
	}
	for name, entry := range metadata {
		artifact, ok := releaseArtifacts[name]
		if !ok {
			return nil, nil, fmt.Errorf("release artifact metadata names undeclared artifact %s", name)
		}
		if entry.Role != artifact.Role || entry.Provenance != artifact.UpstreamProvenance {
			return nil, nil, fmt.Errorf("release artifact metadata for %s disagrees with release manifest", name)
		}
	}

	indexRaw, err := readRegular(filepath.Join(stageDir, ResourceIndexAsset), manifestLimit)
	if err != nil {
		return nil, nil, fmt.Errorf("read resource artifact index: %w", err)
	}
	indexRows, err := parseDistributionResourceIndex(indexRaw, signed)
	if err != nil {
		return nil, nil, err
	}

	deferredRaw, err := readRegular(filepath.Join(stageDir, distributionDeferredTargetsAsset), manifestLimit)
	if err != nil {
		return nil, nil, fmt.Errorf("read deferred resource targets: %w", err)
	}
	deferredTargets, err := parseDistributionDeferredTargets(deferredRaw)
	if err != nil {
		return nil, nil, err
	}

	controllerBases := map[string]bool{}
	for name := range signed {
		if strings.HasSuffix(name, ".manifest.json") || strings.HasSuffix(name, ".build.json") {
			base := strings.TrimSuffix(strings.TrimSuffix(name, ".manifest.json"), ".build.json")
			if _, ok := signed[base]; !ok {
				return nil, nil, fmt.Errorf("release distribution sidecar %s has no matching resource artifact %s", name, base)
			}
			controllerBases[base] = true
		}
	}
	for name, artifact := range releaseArtifacts {
		if strings.HasSuffix(name, ".manifest.json") || strings.HasSuffix(name, ".build.json") {
			continue
		}
		if artifact.Role == distributionResourceControllerRole {
			if _, ok := parseDistributionTarget(name); ok {
				controllerBases[name] = true
			}
		}
	}

	controllers := map[string]distributionControllerAsset{}
	definitions := map[string]distributionResourceDefinition{}
	definitionRaw := map[string][]byte{}
	for base := range controllerBases {
		if _, ok := releaseArtifacts[base]; !ok {
			return nil, nil, fmt.Errorf("release manifest is missing resource artifact %s", base)
		}
		manifestSidecar := base + ".manifest.json"
		buildSidecar := base + ".build.json"
		if _, ok := signed[manifestSidecar]; !ok {
			return nil, nil, fmt.Errorf("release distribution resource artifact %s is missing sidecar %s", base, manifestSidecar)
		}
		if _, ok := signed[buildSidecar]; !ok {
			return nil, nil, fmt.Errorf("release distribution resource artifact %s is missing sidecar %s", base, buildSidecar)
		}
		target, ok := parseDistributionTarget(base)
		if !ok {
			return nil, nil, fmt.Errorf("release distribution resource artifact %s does not identify a supported target", base)
		}
		definitionBytes, err := readRegular(filepath.Join(stageDir, manifestSidecar), 16<<20)
		if err != nil {
			return nil, nil, fmt.Errorf("read resource definition sidecar %s: %w", manifestSidecar, err)
		}
		var definition distributionResourceDefinition
		if err := json.Unmarshal(definitionBytes, &definition); err != nil {
			return nil, nil, fmt.Errorf("parse resource definition sidecar %s: %w", manifestSidecar, err)
		}
		if !SafeAssetName(definition.Name) {
			return nil, nil, fmt.Errorf("resource definition sidecar %s has an unsafe resource name", manifestSidecar)
		}
		approvedTargets, err := distributionResourceTargets(definition)
		if err != nil {
			return nil, nil, fmt.Errorf("resource definition sidecar %s: %w", manifestSidecar, err)
		}
		approved := false
		for _, candidate := range approvedTargets {
			if candidate.platform == target.platform {
				approved = true
				break
			}
		}
		if !approved {
			return nil, nil, fmt.Errorf("release distribution resource artifact %s targets a platform not approved by its resource definition", base)
		}
		expectedBase, err := resourcedeployment.ArtifactName(definition.CLI.Distribution.ArtifactName, target.platform.OS, target.arch)
		if err != nil || expectedBase != base {
			return nil, nil, fmt.Errorf("release distribution resource artifact %s does not match its declared artifact name", base)
		}
		buildBytes, err := readRegular(filepath.Join(stageDir, buildSidecar), 1<<20)
		if err != nil {
			return nil, nil, fmt.Errorf("read resource build metadata %s: %w", buildSidecar, err)
		}
		var build distributionBuildMetadata
		if err := json.Unmarshal(buildBytes, &build); err != nil {
			return nil, nil, fmt.Errorf("parse resource build metadata %s: %w", buildSidecar, err)
		}
		if build.SchemaVersion != "v1" || build.Resource != definition.Name || build.Artifact != base ||
			build.OS != target.fileOS || build.Arch != target.arch {
			return nil, nil, fmt.Errorf("resource build metadata %s does not match its artifact and target", buildSidecar)
		}
		if existing, ok := definitionRaw[definition.Name]; ok && !bytes.Equal(existing, definitionBytes) {
			return nil, nil, fmt.Errorf("resource definition sidecars for %s have different content", definition.Name)
		}
		definitionRaw[definition.Name] = definitionBytes
		definitions[definition.Name] = definition
		controllers[base] = distributionControllerAsset{base: base, target: target, definition: definition}
		resourceAssets[base] = true
		resourceAssets[manifestSidecar] = true
		resourceAssets[buildSidecar] = true
	}

	expectedReleaseAssets := map[string]bool{}
	for base := range controllers {
		expectedReleaseAssets[base] = true
		expectedReleaseAssets[base+".manifest.json"] = true
		expectedReleaseAssets[base+".build.json"] = true
	}

	validateController := func(name, base string, artifact resourcedeployment.ReleaseArtifact) error {
		controller := controllers[base]
		if artifact.OS != controller.target.fileOS || artifact.Arch != controller.target.arch {
			return fmt.Errorf("release manifest artifact %s has target %s/%s, want %s/%s", name, artifact.OS, artifact.Arch, controller.target.fileOS, controller.target.arch)
		}
		expectedRole, expectedProvenance := distributionResourceControllerRole, distributionDefaultProvenance
		if name == base {
			if metadataEntry, ok := metadata[name]; ok {
				expectedRole, expectedProvenance = metadataEntry.Role, metadataEntry.Provenance
			}
		}
		if artifact.Role != expectedRole || artifact.UpstreamProvenance != expectedProvenance {
			return fmt.Errorf("release manifest artifact %s does not publish its declared role and provenance", name)
		}
		return nil
	}

	for base := range controllers {
		for _, name := range []string{base, base + ".manifest.json", base + ".build.json"} {
			artifact, ok := releaseArtifacts[name]
			if !ok {
				return nil, nil, fmt.Errorf("release manifest is missing resource artifact %s", name)
			}
			if err := validateController(name, base, artifact); err != nil {
				return nil, nil, err
			}
		}
	}

	expectedIndexRows := map[string]distributionResourceIndexRow{}
	for name, definition := range definitions {
		targets, err := distributionResourceTargets(definition)
		if err != nil {
			return nil, nil, fmt.Errorf("resource %s: %w", name, err)
		}
		for _, target := range targets {
			base, err := resourcedeployment.ArtifactName(definition.CLI.Distribution.ArtifactName, target.platform.OS, target.arch)
			if err != nil {
				return nil, nil, fmt.Errorf("resource %s: %w", name, err)
			}
			if _, ok := controllers[base]; !ok {
				return nil, nil, fmt.Errorf("release distribution resource %s is missing approved controller target %s", name, base)
			}
		}
		if definition.Driver != distributionManagedServiceRole {
			continue
		}
		for _, target := range targets {
			if definition.ManagedService == nil || strings.TrimSpace(definition.ManagedService.Artifact.BundleArtifact) == "" {
				return nil, nil, fmt.Errorf("release distribution resource %s is missing a managed-service bundle artifact for %s/%s", name, target.fileOS, target.arch)
			}
			serviceName, err := resourcedeployment.ArtifactName(definition.ManagedService.Artifact.BundleArtifact, target.platform.OS, target.arch)
			if err != nil {
				return nil, nil, fmt.Errorf("resource %s: %w", name, err)
			}
			if _, ok := signed[serviceName]; !ok {
				return nil, nil, fmt.Errorf("release distribution resource %s is missing approved managed-service artifact %s", name, serviceName)
			}
			artifact, ok := releaseArtifacts[serviceName]
			if !ok {
				return nil, nil, fmt.Errorf("release manifest is missing resource artifact %s", serviceName)
			}
			if artifact.OS != target.fileOS || artifact.Arch != target.arch {
				return nil, nil, fmt.Errorf("release manifest artifact %s has wrong target %s/%s, want %s/%s", serviceName, artifact.OS, artifact.Arch, target.fileOS, target.arch)
			}
			expectedRole, expectedProvenance := distributionManagedServiceRole, distributionDefaultProvenance
			if strings.TrimSpace(definition.ManagedService.ArtifactRole) != "" {
				expectedRole = definition.ManagedService.ArtifactRole
			}
			if strings.TrimSpace(definition.ManagedService.ProvenanceClass) != "" {
				expectedProvenance = definition.ManagedService.ProvenanceClass
			}
			if artifact.Role != expectedRole || artifact.UpstreamProvenance != expectedProvenance {
				return nil, nil, fmt.Errorf("release manifest artifact %s does not publish its declared role and provenance", serviceName)
			}
			metadataEntry, ok := metadata[serviceName]
			if !ok || metadataEntry.Role != expectedRole || metadataEntry.Provenance != expectedProvenance {
				return nil, nil, fmt.Errorf("release artifact metadata for %s does not match its resource definition", serviceName)
			}
			version := strings.TrimSpace(definition.ManagedService.Artifact.Version)
			if version == "" {
				return nil, nil, fmt.Errorf("release distribution resource %s has no managed-service artifact version", name)
			}
			expectedIndexRows[serviceName] = distributionResourceIndexRow{
				Resource: name, Version: version, OS: target.fileOS, Arch: target.arch, Asset: serviceName,
			}
			resourceAssets[serviceName] = true
			treeAssets[serviceName] = true
			expectedReleaseAssets[serviceName] = true
		}
	}

	docParseReferenced := false
	if _, ok := definitions["doc-parse"]; ok {
		docParseReferenced = true
	}
	if _, ok := signed[distributionDocParseAsset]; ok {
		docParseReferenced = true
	}
	if _, ok := signed[distributionDocParseChecksumAsset]; ok {
		docParseReferenced = true
	}
	if _, ok := releaseArtifacts[distributionDocParseAsset]; ok {
		docParseReferenced = true
	}
	if _, ok := indexRows[distributionDocParseAsset]; ok {
		docParseReferenced = true
	}
	if docParseReferenced {
		for _, name := range []string{distributionDocParseAsset, distributionDocParseChecksumAsset} {
			if _, ok := signed[name]; !ok {
				return nil, nil, fmt.Errorf("release distribution is missing required asset %s", name)
			}
			artifact, ok := releaseArtifacts[name]
			if !ok {
				return nil, nil, fmt.Errorf("release manifest is missing resource artifact %s", name)
			}
			if artifact.OS != "" || artifact.Arch != "" {
				return nil, nil, fmt.Errorf("release manifest artifact %s must not claim a platform target", name)
			}
			resourceAssets[name] = true
			expectedReleaseAssets[name] = true
		}
		wasmArtifact := releaseArtifacts[distributionDocParseAsset]
		if wasmArtifact.Role != distributionResourceDataRole || wasmArtifact.UpstreamProvenance != "vrooli-rust-build" {
			return nil, nil, fmt.Errorf("release manifest artifact %s does not publish its declared role and provenance", distributionDocParseAsset)
		}
		if entry, ok := metadata[distributionDocParseAsset]; !ok || entry.Role != distributionResourceDataRole || entry.Provenance != "vrooli-rust-build" {
			return nil, nil, fmt.Errorf("release artifact metadata for %s does not match its resource data contract", distributionDocParseAsset)
		}
		checksumRaw, err := readRegular(filepath.Join(stageDir, distributionDocParseChecksumAsset), 1<<20)
		if err != nil {
			return nil, nil, fmt.Errorf("read %s: %w", distributionDocParseChecksumAsset, err)
		}
		fields := strings.Fields(string(checksumRaw))
		if len(fields) != 2 || strings.TrimPrefix(fields[1], "*") != distributionDocParseAsset ||
			!strings.EqualFold(fields[0], signed[distributionDocParseAsset]) {
			return nil, nil, fmt.Errorf("resource data checksum %s does not match %s", distributionDocParseChecksumAsset, distributionDocParseAsset)
		}
		expectedIndexRows[distributionDocParseAsset] = distributionResourceIndexRow{
			Resource: "doc-parse", Version: "declared", OS: "all", Arch: "all", Asset: distributionDocParseAsset,
		}
	}

	for name := range expectedReleaseAssets {
		if _, ok := releaseArtifacts[name]; !ok {
			return nil, nil, fmt.Errorf("release manifest is missing resource artifact %s", name)
		}
	}
	for name, expected := range expectedIndexRows {
		actual, ok := indexRows[name]
		if !ok {
			return nil, nil, fmt.Errorf("resource artifact index is missing %s", name)
		}
		if actual != expected {
			return nil, nil, fmt.Errorf("resource artifact index entry for %s disagrees with its resource definition", name)
		}
	}
	for name := range indexRows {
		if _, ok := expectedIndexRows[name]; !ok {
			return nil, nil, fmt.Errorf("resource artifact index contains unexpected asset %s", name)
		}
	}
	for _, record := range deferredTargets {
		if _, ok := definitions[record.Resource]; !ok {
			return nil, nil, fmt.Errorf("deferred resource targets reference unknown resource %s", record.Resource)
		}
	}
	return resourceAssets, treeAssets, nil
}

func readDistributionArtifactMetadata(stageDir string, signed Manifest) (map[string]distributionArtifactMetadata, error) {
	metadata := map[string]distributionArtifactMetadata{}
	if _, ok := signed[distributionArtifactMetadataAsset]; !ok {
		return metadata, nil
	}
	raw, err := readRegular(filepath.Join(stageDir, distributionArtifactMetadataAsset), manifestLimit)
	if err != nil {
		return nil, fmt.Errorf("read release artifact metadata: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&metadata); err != nil || decoder.Decode(new(any)) != io.EOF {
		return nil, errors.New("release artifact metadata is malformed")
	}
	for name, entry := range metadata {
		if !SafeAssetName(name) || strings.TrimSpace(entry.Role) == "" || strings.TrimSpace(entry.Provenance) == "" {
			return nil, fmt.Errorf("release artifact metadata entry %s is malformed", name)
		}
	}
	return metadata, nil
}

func parseDistributionResourceIndex(raw []byte, signed Manifest) (map[string]distributionResourceIndexRow, error) {
	rows := map[string]distributionResourceIndexRow{}
	for lineNumber, rawLine := range strings.Split(string(raw), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		fields := strings.Split(line, "\t")
		if len(fields) != 5 {
			return nil, fmt.Errorf("resource artifact index line %d is malformed", lineNumber+1)
		}
		for _, field := range fields {
			if !SafeAssetName(field) {
				return nil, fmt.Errorf("resource artifact index line %d is malformed", lineNumber+1)
			}
		}
		row := distributionResourceIndexRow{Resource: fields[0], Version: fields[1], OS: fields[2], Arch: fields[3], Asset: fields[4]}
		if _, ok := signed[row.Asset]; !ok {
			return nil, fmt.Errorf("resource artifact index references unsigned asset %s", row.Asset)
		}
		if _, exists := rows[row.Asset]; exists {
			return nil, fmt.Errorf("resource artifact index repeats asset %s", row.Asset)
		}
		rows[row.Asset] = row
	}
	return rows, nil
}

func parseDistributionDeferredTargets(raw []byte) ([]distributionDeferredTarget, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '[' {
		return nil, errors.New("deferred resource targets are malformed")
	}
	var records []distributionDeferredTarget
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&records); err != nil || decoder.Decode(new(any)) != io.EOF {
		return nil, errors.New("deferred resource targets are malformed")
	}
	for index, record := range records {
		if !SafeAssetName(record.Resource) || record.TargetIndex < 0 || len(record.When) == 0 {
			return nil, fmt.Errorf("deferred resource target %d is malformed", index)
		}
		if _, err := resourcedeployment.ParsePlatform(record.OS + "-" + record.Architecture); err != nil {
			return nil, fmt.Errorf("deferred resource target %d has an unsupported platform", index)
		}
		for _, fact := range record.AbsentFacts {
			if strings.TrimSpace(fact) == "" {
				return nil, fmt.Errorf("deferred resource target %d has an empty absent fact", index)
			}
		}
	}
	return records, nil
}

func allowedDistributionAsset(name string, mode DistributionTrustMode, resourceAssets map[string]bool) bool {
	if name == "DRY-RUN-NOT-RELEASABLE" {
		return mode == DistributionTrustDevelopmentLocal
	}
	switch name {
	case InfoAsset, SourceAsset, PublicKeyAsset,
		"install.sh", "install.ps1",
		"vrooli-install-lib.sh", "vrooli-install-lib.ps1",
		"bridge-node.sh", "bridge-node.ps1",
		ResourceIndexAsset, distributionDeferredTargetsAsset,
		distributionReleaseManifestAsset, distributionArtifactMetadataAsset,
		distributionToolIndexAsset, distributionDocParseAsset, distributionDocParseChecksumAsset:
		return true
	}
	if resourceAssets[name] {
		return true
	}
	for _, target := range publicbundle.Targets() {
		for _, file := range publicbundle.RuntimeFiles(target) {
			if name == file.Asset {
				return true
			}
		}
		if publicbundle.RuntimeTarget(target) && name == publicbundle.RuntimeAssetName(target) {
			return true
		}
	}
	return false
}

func verifyReleaseSourceArchive(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open release source archive: %w", err)
	}
	defer file.Close()
	gz, err := gzip.NewReader(file)
	if err != nil {
		return fmt.Errorf("read release source archive: %w", err)
	}
	defer gz.Close()
	reader := tar.NewReader(gz)
	for {
		header, nextErr := reader.Next()
		if errors.Is(nextErr, io.EOF) {
			break
		}
		if nextErr != nil {
			return fmt.Errorf("read release source archive: %w", nextErr)
		}
		if header.Name == "Vrooli/go.mod" && header.Typeflag == tar.TypeReg {
			return nil
		}
	}
	return errors.New("release source archive is missing Vrooli/go.mod")
}
