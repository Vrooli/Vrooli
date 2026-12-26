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
		PackageManager string `json:"packageManager"`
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
	versionOutput, err := versionCommand.Output()
	if err != nil {
		return fmt.Errorf("read installed pnpm version: %w", err)
	}
	if strings.TrimSpace(string(versionOutput)) != wantVersion {
		return fmt.Errorf("installed pnpm version %q differs from source-pinned %q", strings.TrimSpace(string(versionOutput)), wantVersion)
	}
	storeCommand := exec.CommandContext(ctx, pnpm, "store", "path")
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
	cmd := exec.CommandContext(ctx, "bwrap", offlinePNPMInstallArgs(root, scenario, store, pnpm)...)
	var output strings.Builder
	bounded := &boundedLog{w: &limitedStringBuilder{builder: &output, limit: 1 << 20}, limit: 1 << 20}
	cmd.Stdout, cmd.Stderr = bounded, bounded
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("offline pnpm install from frozen provider lockfile: %w: %s", err, strings.TrimSpace(output.String()))
	}
	return nil
}

func offlinePNPMInstallArgs(sourceRoot, scenario, store, pnpm string) []string {
	return []string{"--die-with-parent", "--unshare-pid", "--unshare-net", "--ro-bind", "/", "/", "--dev", "/dev", "--proc", "/proc", "--dir", "/dev/shm/tg-install-tmp", "--size", "536870912", "--tmpfs", "/dev/shm/tg-install-tmp", "--dir", "/dev/shm/tg-source", "--bind", sourceRoot, "/dev/shm/tg-source", "--dir", "/dev/shm/tg-pnpm-store", "--ro-bind", store, "/dev/shm/tg-pnpm-store", "--clearenv", "--setenv", "PATH", trustedProducerPath(), "--setenv", "HOME", "/dev/shm/tg-install-tmp", "--setenv", "TMPDIR", "/dev/shm/tg-install-tmp", "--setenv", "CI", "true", "--chdir", filepath.ToSlash(filepath.Join("/dev/shm/tg-source/scenarios", scenario, "ui")), "--", pnpm, "install", "--offline", "--frozen-lockfile", "--store-dir", "/dev/shm/tg-pnpm-store", "--package-import-method=copy"}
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
