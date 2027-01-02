package execution

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/repo-contract-go/uibuild"
)

// OfflinePNPMInstaller installs only from the service owner's existing pnpm
// content store. The source bundle supplies the lockfile; network access is
// disabled and the populated tree is mounted read-only for qualification.
type OfflinePNPMInstaller struct{}

func (OfflinePNPMInstaller) Install(ctx context.Context, sourceTree, scenario string) error {
	root, err := filepath.EvalSymlinks(sourceTree)
	if err != nil || root != sourceTree {
		return errors.New("verified source tree changed before offline UI dependency install")
	}
	if !validScenarioName(scenario) {
		return errors.New("offline UI dependency install requires a valid scenario")
	}
	uiDir := filepath.Join(root, "scenarios", scenario, "ui")
	manifestBytes, err := os.ReadFile(filepath.Join(uiDir, "package.json"))
	if err != nil {
		return fmt.Errorf("read bundled provider UI package manifest: %w", err)
	}
	var manifest struct {
		PackageManager  string            `json:"packageManager"`
		Dependencies    map[string]string `json:"dependencies"`
		DevDependencies map[string]string `json:"devDependencies"`
	}
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		return fmt.Errorf("parse bundled provider package manager pin: %w", err)
	}
	if !strings.HasPrefix(manifest.PackageManager, "pnpm@") {
		return errors.New("bundled provider UI has no pinned pnpm package manager")
	}
	wantVersion := strings.SplitN(strings.TrimPrefix(manifest.PackageManager, "pnpm@"), "+", 2)[0]
	pnpm, err := exec.LookPath("pnpm")
	if err != nil {
		return fmt.Errorf("resolve installed pnpm: %w", err)
	}
	pnpm, err = filepath.EvalSymlinks(pnpm)
	if err != nil {
		return fmt.Errorf("resolve installed pnpm path: %w", err)
	}
	versionCommand := exec.CommandContext(ctx, pnpm, "--version")
	versionCommand.Env = append(os.Environ(), "COREPACK_ENABLE_NETWORK=0")
	versionOutput, err := versionCommand.Output()
	if err != nil {
		return fmt.Errorf("read installed pnpm version: %w", err)
	}
	if strings.TrimSpace(string(versionOutput)) != wantVersion {
		return fmt.Errorf("installed pnpm version %q differs from source-pinned %q", strings.TrimSpace(string(versionOutput)), wantVersion)
	}
	storeCommand := exec.CommandContext(ctx, pnpm, "store", "path")
	storeCommand.Env = versionCommand.Env
	storeOutput, err := storeCommand.Output()
	if err != nil {
		return fmt.Errorf("resolve installed pnpm offline store: %w", err)
	}
	store, err := filepath.EvalSymlinks(strings.TrimSpace(string(storeOutput)))
	if err != nil {
		return fmt.Errorf("resolve installed pnpm offline store path: %w", err)
	}
	if info, err := os.Stat(store); err != nil || !info.IsDir() {
		return errors.New("installed pnpm offline store is unavailable")
	}
	if _, err := os.Stat(filepath.Join(uiDir, "pnpm-lock.yaml")); err != nil {
		return fmt.Errorf("bundled provider UI lockfile is unavailable: %w", err)
	}
	if _, err := os.Lstat(filepath.Join(uiDir, "node_modules")); err == nil {
		return errors.New("verified provider source bundle unexpectedly contains node_modules")
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect bundled provider node_modules path: %w", err)
	}
	requirements, err := uibuild.Requirements(root, manifest.Dependencies, manifest.DevDependencies)
	if err != nil {
		return fmt.Errorf("resolve shared UI package builds: %w", err)
	}
	if len(requirements) > 0 {
		if resolved, err := repocontract.FindRepoRoot(uiDir); err != nil || resolved != root {
			return errors.New("verified source lacks repository markers required for package builds")
		}
		for _, pkg := range requirements {
			for _, run := range pkg.Build {
				if err := runOfflineBuild(ctx, offlinePackageBuildArgs(root, store, pkg.Name, run)); err != nil {
					return fmt.Errorf("build pinned UI package %s: %w", pkg.Name, err)
				}
			}
		}
	}
	if err := runOfflineBuild(ctx, offlinePNPMInstallArgs(root, scenario, store, pnpm)); err != nil {
		return fmt.Errorf("install offline UI dependencies from frozen lockfile: %w", err)
	}
	return nil
}

func runOfflineBuild(ctx context.Context, args []string) error {
	cmd := exec.CommandContext(ctx, "bwrap", args...)
	var output strings.Builder
	bounded := &boundedLog{w: &limitedStringBuilder{builder: &output, limit: 1 << 20}, limit: 1 << 20}
	cmd.Stdout, cmd.Stderr = bounded, bounded
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return offlineBuildFailure(err, output.String())
	}
	return nil
}

func offlineBuildFailure(err error, diagnostic string) error {
	// Keep package output (including private paths and registry URLs) out
	// of the durable, operator-visible validation receipt.
	switch {
	case strings.Contains(diagnostic, "ERR_PNPM_NO_OFFLINE_TARBALL"), strings.Contains(diagnostic, "ERR_PNPM_NO_OFFLINE_META"):
		return fmt.Errorf("a locked package is missing from the local cache. Refresh scenario setup on the qualification host, then retry: %w", err)
	case strings.Contains(diagnostic, "ERR_PNPM_OUTDATED_LOCKFILE"), strings.Contains(diagnostic, "ERR_PNPM_FROZEN_LOCKFILE_WITH_OUTDATED_LOCKFILE"):
		return fmt.Errorf("the pinned source and its lockfile disagree. Select a release with a matching lockfile: %w", err)
	case strings.Contains(diagnostic, "EROFS"):
		return fmt.Errorf("the build tried to write outside its private workspace. Check the package build configuration: %w", err)
	default:
		return fmt.Errorf("the package could not be built from the frozen source. Check the scenario setup and package build inputs: %w", err)
	}
}

const (
	sourceMount = "/dev/shm/tg-source"
	storeMount  = "/dev/shm/tg-pnpm-store"
)

func offlineBuildArgs(sourceRoot, store string) []string {
	// pnpm store path returns the versioned leaf (for example v10), while
	// --store-dir takes its parent. Keep package files and indexes immutable.
	// Only project bookkeeping belongs in this invocation's private scratch.
	versioned := filepath.Join(storeMount, filepath.Base(store))
	args := []string{
		"--die-with-parent", "--unshare-pid", "--unshare-net", "--ro-bind", "/", "/", "--dev", "/dev", "--proc", "/proc",
		"--dir", "/dev/shm/tg-install-tmp", "--size", "536870912", "--tmpfs", "/dev/shm/tg-install-tmp",
		"--dir", sourceMount, "--bind", sourceRoot, sourceMount,
		"--dir", storeMount, "--ro-bind", store, versioned, "--size", "16777216", "--tmpfs", filepath.Join(versioned, "projects"),
		"--clearenv", "--setenv", "PATH", trustedProducerPath(), "--setenv", "HOME", "/dev/shm/tg-install-tmp",
		"--setenv", "TMPDIR", "/dev/shm/tg-install-tmp", "--setenv", "CI", "true",
		"--setenv", "COREPACK_ENABLE_NETWORK", "0",
		"--setenv", "npm_config_store_dir", storeMount,
		"--setenv", "npm_config_package_import_method", "copy",
		"--setenv", "npm_config_offline", "true",
		"--setenv", "VROOLI_ROOT", sourceMount,
		"--setenv", "VROOLI_SOURCE_ROOT", sourceMount,
		"--setenv", "VROOLI_RCL_ARTIFACT_ROOT", sourceMount + "/.vrooli/artifacts/react-component-library",
	}
	corepack := os.Getenv("COREPACK_HOME")
	if corepack == "" {
		if cache, err := os.UserCacheDir(); err == nil {
			corepack = filepath.Join(cache, "node", "corepack")
		}
	}
	if filepath.IsAbs(corepack) {
		args = append(args, "--setenv", "COREPACK_HOME", corepack)
	}
	return args
}

func offlinePackageBuildArgs(root, store, name string, run []string) []string {
	args := append(offlineBuildArgs(root, store), "--chdir", filepath.Join(sourceMount, "packages", name), "--")
	return append(args, run...)
}

func offlinePNPMInstallArgs(sourceRoot, scenario, store, pnpm string) []string {
	return append(offlineBuildArgs(sourceRoot, store), "--chdir", filepath.Join(sourceMount, "scenarios", scenario, "ui"), "--",
		pnpm, "install", "--offline", "--frozen-lockfile", "--ignore-workspace", "--store-dir", storeMount, "--package-import-method=copy")
}

// The candidate and installed dependencies remain read-only. Only these
// transient tool directories get private, size-limited scratch mounts.
func producerCacheTargets(providerDir string) []string {
	modules := filepath.Join(providerDir, "ui", "node_modules")
	return []string{filepath.Join(modules, ".cache"), filepath.Join(modules, ".vite-temp")}
}

func prepareProducerCaches(providerDir string) error {
	for _, target := range producerCacheTargets(providerDir) {
		parent := filepath.Dir(target)
		if dir, err := filepath.EvalSymlinks(parent); err != nil || dir != parent {
			return errors.New("candidate dependencies must be a private directory")
		}
		if err := os.Mkdir(target, 0700); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
		if info, err := os.Lstat(target); err != nil || !info.IsDir() {
			return errors.New("candidate cache mount must be a directory")
		}
	}
	return nil
}

func validScenarioName(value string) bool {
	return value != "" && value != "." && value != ".." && filepath.Base(value) == value && !strings.ContainsAny(value, `/\\`)
}

type limitedStringBuilder struct {
	builder *strings.Builder
	limit   int64
	written int64
}

func (w *limitedStringBuilder) Write(p []byte) (int, error) {
	n := len(p)
	remaining := w.limit - w.written
	if remaining > 0 {
		part := p
		if int64(len(part)) > remaining {
			part = part[:remaining]
		}
		written, err := w.builder.Write(part)
		w.written += int64(written)
		if err != nil {
			return written, err
		}
	}
	return n, nil
}
