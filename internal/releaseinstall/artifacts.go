package releaseinstall

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	platformgo "github.com/vrooli/platform-go"
	nodestate "github.com/vrooli/platform-go/nodestate"
	"github.com/vrooli/vrooli/internal/cliinstall"
	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
)

// companionPublished reports whether the signed manifest publishes the closed
// Windows x64 Desktop Companion selection. Both the binary and its freshness
// sidecar must be present together; legacy releases omit both.
func companionPublished(manifest Manifest, target publicbundle.Target) (bool, error) {
	if !publicbundle.RuntimeTarget(target) {
		return false, nil
	}
	asset := publicbundle.CompanionAssetName(target)
	_, binary := manifest[asset]
	_, sidecar := manifest[asset+publicbundle.SidecarSuffix]
	if binary != sidecar {
		return false, fmt.Errorf("release manifest has an incomplete companion selection for %s", asset)
	}
	return binary, nil
}

// validateNodeBundleManifest enforces the base signed node-bundle contract
// before the release installer creates any destination artifacts. A partial
// bundle must fail as an authentication/contract error, not leave half an
// installation behind. Versioned runtime metadata or a published full-setup
// release may add the Windows x64 Desktop Companion; its signed sidecar must
// match the shared executable fingerprint.
func validateNodeBundleManifest(manifest Manifest, target publicbundle.Target) error {
	for _, f := range publicbundle.RuntimeFilesForSchema(publicbundle.RuntimeSchemaV1, target) {
		if _, ok := manifest[f.Asset]; !ok {
			return fmt.Errorf("release manifest is missing required node bundle asset %s", f.Asset)
		}
	}
	published, err := companionPublished(manifest, target)
	if err != nil {
		return err
	}
	if published {
		fingerprint := manifest[publicbundle.CLIAssetName(target)+publicbundle.SidecarSuffix]
		for _, f := range publicbundle.RuntimeFilesForSchema(publicbundle.RuntimeSchema, target) {
			if strings.HasSuffix(f.Asset, publicbundle.SidecarSuffix) && manifest[f.Asset] != fingerprint {
				return fmt.Errorf("the selected commands, agent and companion have different build fingerprints")
			}
		}
	}
	return nil
}

// nodeBundleSelectionForManifest returns the closed node-bundle asset selection
// authenticated by one signed release manifest.
func nodeBundleSelectionForManifest(manifest Manifest, target publicbundle.Target) ([]publicbundle.RuntimeFile, bool, error) {
	if err := validateNodeBundleManifest(manifest, target); err != nil {
		return nil, false, err
	}
	published, err := companionPublished(manifest, target)
	if err != nil {
		return nil, false, err
	}
	schema := publicbundle.RuntimeSchemaV1
	if published {
		schema = publicbundle.RuntimeSchema
	}
	return publicbundle.RuntimeFilesForSchema(schema, target), published, nil
}

func (o Options) installNodeBundle(manifest Manifest, target publicbundle.Target) error {
	_, bridgeDest, agentDest := publicbundle.Paths(target, false)
	published, err := companionPublished(manifest, target)
	if err != nil {
		return err
	}
	specs := []struct {
		asset string
		dest  string
	}{
		{publicbundle.BridgeCLIAssetName(target), bridgeDest},
		{publicbundle.AgentAssetName(target), agentDest},
	}
	if published {
		specs = append(specs, struct {
			asset string
			dest  string
		}{publicbundle.CompanionAssetName(target), publicbundle.WindowsCompanion})
	}
	for _, spec := range specs {
		sidecarAsset := spec.asset + publicbundle.SidecarSuffix
		work, cleanup, err := o.downloadVerified(manifest, spec.asset)
		if err != nil {
			return err
		}
		sidecarPath, sidecarCleanup, err := o.downloadVerified(manifest, sidecarAsset)
		if err != nil {
			cleanup()
			return err
		}
		destination := filepath.Join(o.InstallDir, spec.dest)
		installErr := installVerifiedFile(manifest, spec.asset, work, destination, 0o755)
		if installErr == nil {
			installErr = installVerifiedFile(manifest, sidecarAsset, sidecarPath, destination+publicbundle.SidecarSuffix, 0o644)
		}
		sidecarCleanup()
		cleanup()
		if installErr != nil {
			return fmt.Errorf("install %s: %w", spec.dest, installErr)
		}
		// Confirm the published on-disk bytes still match the signed asset.
		if err := manifest.VerifyFile(spec.asset, destination); err != nil {
			return fmt.Errorf("verify installed %s: %w", spec.dest, err)
		}
		if err := manifest.VerifyFile(sidecarAsset, destination+publicbundle.SidecarSuffix); err != nil {
			return fmt.Errorf("verify installed %s sidecar: %w", spec.dest, err)
		}
		if err := o.recordInstall(
			cliinstall.InstallEntry{Scope: cliinstall.ScopeAgent, Kind: cliinstall.EntryBinary, Path: destination, Prefix: o.InstallDir},
			cliinstall.InstallEntry{Scope: cliinstall.ScopeAgent, Kind: cliinstall.EntryFile, Path: destination + publicbundle.SidecarSuffix, Prefix: o.InstallDir},
		); err != nil {
			return err
		}
		fmt.Fprintf(o.Stdout, "Installed authenticated %s to %s\n", spec.dest, destination)
	}
	return o.installSupportArtifacts(manifest, target)
}

// installSupportArtifacts installs the prebuilt host support binaries that let
// a node with no Go toolchain satisfy required safeguards (emergency watchdog
// and autoheal loop). validateNodeBundleManifest already proved all three
// assets are present in the signed manifest.
func (o Options) installSupportArtifacts(manifest Manifest, target publicbundle.Target) error {
	watchdogDest, loopDest, loopManifestDest := publicbundle.SupportPaths(target, false)
	specs := []struct {
		asset      string
		dest       string
		executable bool
	}{
		{publicbundle.WatchdogAssetName(target), watchdogDest, true},
		{publicbundle.AutohealLoopAssetName(target), loopDest, true},
		{publicbundle.AutohealLoopManifestAssetName(target), loopManifestDest, false},
	}
	for _, spec := range specs {
		downloadPath, cleanup, err := o.downloadVerified(manifest, spec.asset)
		if err != nil {
			return err
		}
		destination := filepath.Join(o.InstallDir, spec.dest)
		mode := os.FileMode(0o644)
		if spec.executable {
			mode = 0o755
		}
		installErr := installFile(downloadPath, destination, mode)
		cleanup()
		if installErr != nil {
			return fmt.Errorf("install %s: %w", spec.dest, installErr)
		}
		kind := cliinstall.EntryFile
		if spec.executable {
			kind = cliinstall.EntryBinary
		}
		if err := o.recordInstall(cliinstall.InstallEntry{
			Scope: cliinstall.ScopeRuntime, Kind: kind, Path: destination, Prefix: o.InstallDir,
		}); err != nil {
			return err
		}
		fmt.Fprintf(o.Stdout, "Installed authenticated %s to %s\n", spec.dest, destination)
	}
	return nil
}

func (o Options) installResourceArtifacts(manifest Manifest, targetOS, targetArch string) error {
	if _, ok := manifest[ResourceIndexAsset]; !ok {
		return nil
	}
	indexPath, cleanup, err := o.downloadVerified(manifest, ResourceIndexAsset)
	if err != nil {
		return err
	}
	defer cleanup()
	data, err := os.ReadFile(indexPath)
	if err != nil {
		return fmt.Errorf("read resource artifact index: %w", err)
	}
	artifactRoot := o.ResourceArtifactDir
	if artifactRoot == "" {
		artifactRoot = nodestate.RuntimeArtifactsDir(o.Home)
	}
	selected, err := parseResourceArtifacts(data, manifest, targetOS, targetArch)
	if err != nil {
		return err
	}
	for _, artifact := range selected {
		resourceName, resourceVersion, resourceAsset := artifact.Name, artifact.Version, artifact.Asset
		downloadPath, downloadCleanup, err := o.downloadVerified(manifest, resourceAsset)
		if err != nil {
			return err
		}
		destination := filepath.Join(artifactRoot, resourceName, resourceVersion, resourceAsset)
		if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
			downloadCleanup()
			return fmt.Errorf("create resource artifact directory: %w", err)
		}
		installErr := installFile(downloadPath, destination, 0o755)
		downloadCleanup()
		if installErr != nil {
			return fmt.Errorf("install resource artifact %s: %w", resourceAsset, installErr)
		}
		if err := o.recordInstall(cliinstall.InstallEntry{
			Scope: cliinstall.ScopeRuntime, Kind: cliinstall.EntryBinary, Path: destination, Prefix: filepath.Dir(destination),
		}); err != nil {
			return err
		}
		fmt.Fprintf(o.Stdout, "Installed authenticated %s service artifact to %s\n", resourceName, destination)
	}
	return nil
}

type resourceArtifact struct {
	Name    string
	Version string
	Asset   string
}

// parseResourceArtifacts validates the signed resource index once and selects
// only rows for targetOS/targetArch. Both the installer and the full setup
// reviewer consume this owner instead of restating the index format.
func parseResourceArtifacts(data []byte, manifest Manifest, targetOS, targetArch string) ([]resourceArtifact, error) {
	var selected []resourceArtifact
	for lineNumber, raw := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		fields := strings.Split(raw, "\t")
		if len(fields) != 5 {
			return nil, fmt.Errorf("resource artifact index line %d is malformed", lineNumber+1)
		}
		for _, field := range fields {
			if !SafeAssetName(field) {
				return nil, fmt.Errorf("resource artifact index contains unsafe field %q", field)
			}
		}
		resourceName, resourceVersion, resourceOS, resourceArch, resourceAsset := fields[0], fields[1], fields[2], fields[3], fields[4]
		if resourceOS != targetOS || resourceArch != targetArch {
			continue
		}
		if _, ok := manifest[resourceAsset]; !ok {
			return nil, fmt.Errorf("release manifest does not contain resource artifact %s", resourceAsset)
		}
		selected = append(selected, resourceArtifact{Name: resourceName, Version: resourceVersion, Asset: resourceAsset})
	}
	return selected, nil
}

func (o Options) downloadVerified(manifest Manifest, asset string) (string, func(), error) {
	work, err := os.MkdirTemp("", "vrooli-release-download-*")
	if err != nil {
		return "", nil, fmt.Errorf("create download directory: %w", err)
	}
	cleanup := func() { _ = os.RemoveAll(work) }
	destination := filepath.Join(work, asset)
	if err := o.Download(joinReleaseURL(o.ReleaseBaseURL, asset), destination); err != nil {
		cleanup()
		return "", nil, err
	}
	if err := manifest.VerifyFile(asset, destination); err != nil {
		cleanup()
		return "", nil, err
	}
	return destination, cleanup, nil
}

func installFile(source, destination string, mode os.FileMode) error {
	return platformgo.InstallFileAtomic(source, destination, mode)
}

// installVerifiedFile stages a copy beside the destination, verifies the
// staged bytes against the trusted signed manifest digest, and only then
// atomically replaces the destination. A mismatch leaves any previous
// installation untouched.
func installVerifiedFile(manifest Manifest, asset, source, destination string, mode os.FileMode) error {
	expected, ok := manifest[asset]
	if !ok || !isHexSHA256(expected) {
		return fmt.Errorf("signed release manifest has no valid digest for %s", asset)
	}
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()
	directory := filepath.Dir(destination)
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return err
	}
	staged, err := os.CreateTemp(directory, "."+filepath.Base(destination)+".tmp-*")
	if err != nil {
		return err
	}
	stagedPath := staged.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(stagedPath)
		}
	}()
	hasher := sha256.New()
	if _, err := io.Copy(io.MultiWriter(staged, hasher), input); err != nil {
		_ = staged.Close()
		return err
	}
	if actual := hex.EncodeToString(hasher.Sum(nil)); actual != expected {
		_ = staged.Close()
		return fmt.Errorf("checksum mismatch for %s\nexpected: %s\nactual:   %s", asset, expected, actual)
	}
	if err := staged.Chmod(mode); err != nil {
		_ = staged.Close()
		return err
	}
	if err := staged.Close(); err != nil {
		return err
	}
	if err := platformgo.AtomicReplace(stagedPath, destination); err != nil {
		return err
	}
	cleanup = false
	return nil
}
