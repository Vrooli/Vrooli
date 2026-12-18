package releaseinstall

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	platformgo "github.com/vrooli/platform-go"
	nodestate "github.com/vrooli/platform-go/nodestate"
	"github.com/vrooli/vrooli/internal/cliinstall"
	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
)

// validateNodeBundleManifest enforces the complete signed node-bundle contract
// before the release installer creates any destination artifacts. A partial
// bundle must fail as an authentication/contract error, not leave half an
// installation behind.
func validateNodeBundleManifest(manifest Manifest, target publicbundle.Target) error {
	_, bridge, agent := publicbundle.Paths(target, true)
	watchdog, loop, loopManifest := publicbundle.SupportPaths(target, true)
	required := []string{
		bridge, bridge + publicbundle.SidecarSuffix,
		agent, agent + publicbundle.SidecarSuffix,
		watchdog, loop, loopManifest,
	}
	for _, asset := range required {
		if _, ok := manifest[asset]; !ok {
			return fmt.Errorf("release manifest is missing required node bundle asset %s", asset)
		}
	}
	return nil
}

func (o Options) installNodeBundle(manifest Manifest, target publicbundle.Target) error {
	_, bridgeDest, agentDest := publicbundle.Paths(target, false)
	specs := []struct {
		asset string
		dest  string
	}{
		{publicbundle.BridgeCLIAssetName(target), bridgeDest},
		{publicbundle.AgentAssetName(target), agentDest},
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
		installErr := installFile(work, filepath.Join(o.InstallDir, spec.dest), 0o755)
		if installErr == nil {
			installErr = installFile(sidecarPath, filepath.Join(o.InstallDir, spec.dest+publicbundle.SidecarSuffix), 0o644)
		}
		sidecarCleanup()
		cleanup()
		if installErr != nil {
			return fmt.Errorf("install %s: %w", spec.dest, installErr)
		}
		destination := filepath.Join(o.InstallDir, spec.dest)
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
	for lineNumber, raw := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		fields := strings.Split(raw, "\t")
		if len(fields) != 5 {
			return fmt.Errorf("resource artifact index line %d is malformed", lineNumber+1)
		}
		for _, field := range fields {
			if !SafeAssetName(field) {
				return fmt.Errorf("resource artifact index contains unsafe field %q", field)
			}
		}
		resourceName, resourceVersion, resourceOS, resourceArch, resourceAsset := fields[0], fields[1], fields[2], fields[3], fields[4]
		if resourceOS != targetOS || resourceArch != targetArch {
			continue
		}
		if _, ok := manifest[resourceAsset]; !ok {
			return fmt.Errorf("release manifest does not contain resource artifact %s", resourceAsset)
		}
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
