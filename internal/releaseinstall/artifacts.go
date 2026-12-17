package releaseinstall

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	platformgo "github.com/vrooli/platform-go"
)

func (o Options) installNodeBundle(manifest Manifest, extension, targetOS, targetArch string) error {
	specs := []struct {
		asset string
		dest  string
	}{
		{fmt.Sprintf("vrooli-bridge-cli_%s_%s%s", targetOS, targetArch, extension), "vrooli-bridge" + extension},
		{fmt.Sprintf("vrooli-bridge-agent_%s_%s%s", targetOS, targetArch, extension), "vrooli-bridge-agent" + extension},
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
		fmt.Fprintf(o.Stdout, "Installed authenticated %s to %s\n", spec.dest, filepath.Join(o.InstallDir, spec.dest))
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
