package releaseinstall

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	platformgo "github.com/vrooli/platform-go"
	"github.com/vrooli/vrooli/internal/cliinstall"
	"github.com/vrooli/vrooli/internal/nodebundle"
)

func (o Options) installNodeBundle(manifest Manifest, extension, targetOS, targetArch string) error {
	target := nodebundle.Target{OS: targetOS, Arch: targetArch}
	specs := []struct {
		asset string
		dest  string
	}{
		{nodebundle.BridgeCLIAssetName(target), "vrooli-bridge" + extension},
		{nodebundle.AgentAssetName(target), "vrooli-bridge-agent" + extension},
	}
	for _, spec := range specs {
		if _, ok := manifest[spec.asset]; !ok {
			continue
		}
		sidecarAsset := spec.asset + ".fp"
		if _, ok := manifest[sidecarAsset]; !ok {
			return fmt.Errorf("release manifest lists %s without its required freshness sidecar %s", spec.asset, sidecarAsset)
		}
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
			installErr = installFile(sidecarPath, filepath.Join(o.InstallDir, spec.dest+".fp"), 0o644)
		}
		sidecarCleanup()
		cleanup()
		if installErr != nil {
			return fmt.Errorf("install %s: %w", spec.dest, installErr)
		}
		destination := filepath.Join(o.InstallDir, spec.dest)
		if err := o.recordInstall(
			cliinstall.InstallEntry{Scope: cliinstall.ScopeAgent, Kind: cliinstall.EntryBinary, Path: destination, Prefix: o.InstallDir},
			cliinstall.InstallEntry{Scope: cliinstall.ScopeAgent, Kind: cliinstall.EntryFile, Path: destination + ".fp", Prefix: o.InstallDir},
		); err != nil {
			return err
		}
		fmt.Fprintf(o.Stdout, "Installed authenticated %s to %s\n", spec.dest, destination)
	}
	return o.installSupportArtifacts(manifest, extension, target)
}

// installSupportArtifacts installs the prebuilt host support binaries that let
// a node with no Go toolchain satisfy required safeguards (emergency watchdog
// and autoheal loop). Older release manifests that predate these assets are
// still accepted; a partial pair (loop without its freshness manifest) fails.
func (o Options) installSupportArtifacts(manifest Manifest, extension string, target nodebundle.Target) error {
	loopAsset := nodebundle.AutohealLoopAssetName(target)
	loopManifestAsset := nodebundle.AutohealLoopManifestAssetName(target)
	if _, hasLoop := manifest[loopAsset]; hasLoop {
		if _, hasManifest := manifest[loopManifestAsset]; !hasManifest {
			return fmt.Errorf("release manifest lists %s without its required freshness manifest %s", loopAsset, loopManifestAsset)
		}
	}
	specs := []struct {
		asset      string
		dest       string
		executable bool
	}{
		{nodebundle.WatchdogAssetName(target), "vrooli-watchdog" + extension, true},
		{loopAsset, "vrooli-autoheal-loop" + extension, true},
		{loopManifestAsset, "vrooli-autoheal-loop" + extension + ".freshness.json", false},
	}
	for _, spec := range specs {
		if _, ok := manifest[spec.asset]; !ok {
			continue
		}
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
		artifactRoot = filepath.Join(o.Home, ".vrooli", "artifacts")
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
	dir := filepath.Dir(destination)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	staged, err := os.CreateTemp(dir, "."+filepath.Base(destination)+".tmp-*")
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
	input, err := os.Open(source)
	if err != nil {
		staged.Close()
		return err
	}
	if _, err := io.Copy(staged, input); err != nil {
		input.Close()
		staged.Close()
		return err
	}
	input.Close()
	if err := staged.Chmod(mode); err != nil {
		staged.Close()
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

func writeFileAtomic(destination string, contents []byte, mode os.FileMode) error {
	dir := filepath.Dir(destination)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	staged, err := os.CreateTemp(dir, "."+filepath.Base(destination)+".tmp-*")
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
	if _, err := staged.Write(contents); err != nil {
		staged.Close()
		return err
	}
	if err := staged.Chmod(mode); err != nil {
		staged.Close()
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
