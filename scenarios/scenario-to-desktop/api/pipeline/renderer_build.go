package pipeline

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/vrooli/envkit-go"
	bundlemanifest "github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/manifest"
	"scenario-to-desktop-api/artifactcustody"
)

// A generated UI asset manifest is only as current as its input directory.
// Run the scenario's opt-in release script before deployment-manager pins
// filenames and checksums. Explicit manifests never invoke this hook.
func prepareDesktopRenderer(ctx context.Context, scenarioPath string) (string, error) {
	dir := filepath.Join(scenarioPath, "ui")
	pkg := filepath.Join(dir, "package.json")
	for _, path := range []string{dir, pkg} {
		file, err := os.Lstat(path)
		if os.IsNotExist(err) {
			return "", nil
		}
		if err != nil || file.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("expected a local UI package in the selected scenario")
		}
	}
	data, err := os.ReadFile(pkg)
	if err != nil {
		return "", fmt.Errorf("read UI package: %w", err)
	}
	var metadata struct {
		PackageManager string
		Scripts        map[string]string
	}
	if err := json.Unmarshal(data, &metadata); err != nil {
		return "", fmt.Errorf("parse UI package: %w", err)
	}
	if strings.TrimSpace(metadata.Scripts["build:desktop"]) == "" {
		return "", nil
	}
	if !strings.HasPrefix(metadata.PackageManager, "pnpm@") {
		return "", fmt.Errorf("build:desktop requires a declared pnpm package manager")
	}
	if file, err := os.Lstat(filepath.Join(dir, "dist")); err == nil && !file.IsDir() || err != nil && !os.IsNotExist(err) {
		return "", fmt.Errorf("expected a local UI distribution directory")
	}
	cmd := exec.CommandContext(ctx, "pnpm", "run", "build:desktop")
	cmd.Dir = dir
	// Never inject service addresses, VITE_* overrides, or account secrets
	// into public JavaScript. Setup already owns dependency installation.
	env := envkit.Env{"CI=1", "COREPACK_ENABLE_NETWORK=0", "npm_config_offline=true"}
	for _, key := range []string{"PATH", "HOME", "TMPDIR", "PNPM_HOME", "COREPACK_HOME", "XDG_CACHE_HOME", "USERPROFILE", "LOCALAPPDATA", "SystemRoot", "TEMP", "TMP"} {
		if value, ok := os.LookupEnv(key); ok {
			env = append(env, key+"="+value)
		}
	}
	cmd.Env = envkit.Toolchain(env, envkit.ToolchainOptions{})
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("build desktop renderer: %w. Check dependencies and run pnpm run build:desktop in the scenario UI", err)
	}
	entry := filepath.Join(dir, "dist", "index.html")
	digest, err := artifactcustody.FileDigest(entry)
	if err != nil {
		return "", fmt.Errorf("read built UI entry point: %w", err)
	}
	return digest, nil
}

// The exporter can run in a separate workspace. Refuse an older index even
// if the old files would still satisfy the exporter's own checksums.
func verifyDesktopRendererEntry(path, digest string) error {
	manifest, err := bundlemanifest.LoadManifest(path)
	if err != nil {
		return err
	}
	for _, service := range manifest.Services {
		if service.Type != "ui-bundle" {
			continue
		}
		for _, asset := range service.Assets {
			if asset.Path == "ui/dist/index.html" && strings.EqualFold(asset.SHA256, strings.TrimPrefix(digest, "sha256:")) {
				return nil
			}
		}
	}
	return fmt.Errorf("exported UI does not match the current desktop build %s. Check the deployment-manager source workspace", digest)
}
